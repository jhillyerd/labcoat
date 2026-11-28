package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhillyerd/labcoat/internal/config"
	"github.com/jhillyerd/labcoat/internal/nix"
	"github.com/jhillyerd/labcoat/internal/store"
	"github.com/jhillyerd/labcoat/internal/ui"
	bolt "go.etcd.io/bbolt"
)

func main() {
	var (
		help          = flag.Bool("help", false, "Print argument help message")
		configPathOpt = flag.String("config", "", "Path to TOML config file")
		defaults      = flag.Bool("defaults", false, "Prints default configuration to stdout and exits")
		logPath       = flag.String("log", "", "File to write debug logs to")
	)
	flag.Parse()

	if *help {
		fmt.Println("Usage: labcoat [options] [flake-dir]")
		flag.PrintDefaults()
		os.Exit(0)
	}

	if *defaults {
		config.PrintDefaults()
		os.Exit(0)
	}

	// Init logging.
	if *logPath != "" {
		lf, err := tea.LogToFile(*logPath, "")
		if err != nil {
			fmt.Fprintln(os.Stderr, "logging error: ", err)
			os.Exit(1)
		}
		defer lf.Close()

		slog.SetLogLoggerLevel(slog.LevelDebug)
		slog.Info("### STARTUP ###################################################################")
	} else {
		// Prevent log output corrupting UI.
		log.SetOutput(io.Discard)
	}

	// Load config file if present.
	var configPath string
	var configMustExist bool

	if *configPathOpt == "" {
		configPath = defaultConfigPath()
	} else {
		configPath = *configPathOpt
		configMustExist = true
	}

	conf, err := config.Load(configPath, configMustExist)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to read config: %v\n", err)
		os.Exit(1)
	}

	// Open database.
	dbPath := defaultDatabasePath()
	dbDir := filepath.Dir(dbPath)
	if _, err := os.Stat(dbPath); err != nil {
		if err := os.MkdirAll(dbDir, 0700); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
			os.Exit(1)
		}
	}
	db, err := openDatabase(dbPath, dbLockWarnAfter, dbLockTimeout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	defer db.Close()
	dbs, err := store.NewBoltDB(db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}

	// Load host list from flake.
	flakePath := flag.Arg(0)
	if flakePath == "" {
		flakePath, err = os.Getwd()
	} else {
		flakePath, err = filepath.Abs(flakePath)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	if fi, err := os.Stat(flakePath); err != nil || !fi.IsDir() {
		fmt.Fprintf(os.Stderr, "flake-path %q must be a directory\n", flakePath)
		os.Exit(1)
	}
	if _, err := os.Stat(filepath.Join(flakePath, "flake.nix")); err != nil {
		fmt.Fprintf(os.Stderr, "flake-path directory %q must contain flake.nix\n", flakePath)
		os.Exit(1)
	}
	isGit := nix.IsGitRepo(flakePath)
	if !isGit {
		slog.Warn("flake-dir is not a git repository; behind-count and dirty-deploy features are disabled",
			"path", flakePath)
	}

	hosts, nerr := nix.GetNames(nix.NamesRequest{FlakePath: flakePath})
	if nerr != nil {
		fmt.Fprintln(os.Stderr, nerr.Error())
		os.Exit(1)
	}
	if len(hosts) == 0 {
		fmt.Fprintln(os.Stderr, "No hosts (nixosConfigurations) found in flake")
		os.Exit(1)
	}

	// Launch UI.
	p := tea.NewProgram(ui.New(*conf, config.DefaultKeyMap, flakePath, hosts, dbs, isGit))
	go p.Send(p)
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}

func defaultConfigPath() string {
	configRoot := os.Getenv("XDG_CONFIG_HOME")
	if configRoot == "" {
		home := os.Getenv("HOME")
		if home == "" {
			fmt.Fprintln(os.Stderr, "Neither $XDG_CONFIG_HOME or $HOME available")
			os.Exit(1)
		}
		configRoot = filepath.Join(home, ".config")
	}

	return filepath.Join(configRoot, "labcoat", "config.toml")
}

// Database lock acquisition timings. bbolt waits forever for the file lock
// by default, so a labcoat instance left running elsewhere would hang startup.
const (
	dbLockWarnAfter = time.Second
	dbLockTimeout   = 10 * time.Second
)

// openDatabase opens the BoltDB file at path. If the lock is contended it
// warns on stderr, then gives up after timeout rather than blocking forever.
func openDatabase(path string, warnAfter, timeout time.Duration) (*bolt.DB, error) {
	db, err := bolt.Open(path, 0600, &bolt.Options{Timeout: warnAfter})
	if !errors.Is(err, bolt.ErrTimeout) {
		return db, err
	}

	fmt.Fprintf(os.Stderr, "database %q is locked by another process, giving up in %s (is labcoat already running?)\n", path, timeout-warnAfter)
	// bbolt treats a non-positive Timeout as "wait forever"; never hand it one.
	remaining := timeout - warnAfter
	if remaining <= 0 {
		return nil, fmt.Errorf("gave up waiting for database lock on %q after %s, is another labcoat instance still running?", path, timeout)
	}
	db, err = bolt.Open(path, 0600, &bolt.Options{Timeout: remaining})
	if errors.Is(err, bolt.ErrTimeout) {
		return nil, fmt.Errorf("gave up waiting for database lock on %q after %s, is another labcoat instance still running?", path, timeout)
	}

	return db, err
}

func defaultDatabasePath() string {
	configRoot := os.Getenv("XDG_STATE_HOME")
	if configRoot == "" {
		home := os.Getenv("HOME")
		if home == "" {
			fmt.Fprintln(os.Stderr, "Neither $XDG_STATE_HOME or $HOME available")
			os.Exit(1)
		}
		configRoot = filepath.Join(home, ".local", "state")
	}

	return filepath.Join(configRoot, "labcoat", "db_v1.bolt")
}
