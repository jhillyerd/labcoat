package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	bolt "go.etcd.io/bbolt"
)

func TestOpenDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")

	t.Run("unlocked", func(t *testing.T) {
		db, err := openDatabase(path, 10*time.Millisecond, 100*time.Millisecond)
		require.NoError(t, err)
		require.NoError(t, db.Close())
	})

	t.Run("locked", func(t *testing.T) {
		// Hold the lock the way another running labcoat instance would.
		held, err := bolt.Open(path, 0600, nil)
		require.NoError(t, err)
		defer held.Close()

		db, err := openDatabase(path, 10*time.Millisecond, 100*time.Millisecond)
		require.Error(t, err)
		assert.Nil(t, db)
		assert.Contains(t, err.Error(), "another labcoat instance")
	})

	t.Run("misconfigured-timeout", func(t *testing.T) {
		// A non-positive remaining Timeout would make bbolt wait forever.
		held, err := bolt.Open(path, 0600, nil)
		require.NoError(t, err)
		defer held.Close()

		db, err := openDatabase(path, 100*time.Millisecond, 50*time.Millisecond)
		require.Error(t, err)
		assert.Nil(t, db)
	})
}
