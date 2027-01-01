package ui

import (
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFilteredHostUpdates(t *testing.T) {
	for _, state := range []list.FilterState{list.Filtering, list.FilterApplied} {
		t.Run(state.String(), func(t *testing.T) {
			hosts := newHostList([]string{"db", "web"})
			hosts.SetSize(36, 12)
			hosts.list.SetFilterText("web")
			hosts.list.SetFilterState(state)
			require.Len(t, hosts.list.VisibleItems(), 1)

			hosts, _ = hosts.Update(hostsBehindMsg{counts: map[string]behindInfo{
				"db":  {behind: 4219},
				"web": {behind: 17, dirty: true},
			}})
			assert.Contains(t, hosts.View(), "17*")
			assert.NotContains(t, hosts.View(), "4219")

			hosts, _ = hosts.Update(hostListIncrBusyMsg{hostName: "web"})
			assert.Contains(t, hosts.View(), hosts.spinner.View())
			hosts, _ = hosts.Update(hostListDecrBusyMsg{hostName: "web", status: hostItemStatusSuccess})
			assert.Contains(t, hosts.View(), "✓")
			hosts, _ = hosts.Update(hostsBehindMsg{counts: map[string]behindInfo{"web": {behind: 1234}}})
			assert.NotContains(t, hosts.View(), "17*")
			assert.Contains(t, hosts.View(), "1234")
			assert.Equal(t, state, hosts.FilterState())
			require.NotNil(t, hosts.list.SelectedItem())
			assert.Equal(t, "web", hosts.list.SelectedItem().FilterValue())

			hosts.list.ResetFilter()
			assert.Contains(t, hosts.View(), "4219")
		})
	}
}

func TestResizeDuringHostFilter(t *testing.T) {
	m := Model{hostList: newHostList([]string{"db", "web"})}
	m.hostList.list.SetFilterText("web")
	m.hostList.list.SetFilterState(list.Filtering)
	for _, window := range []tea.WindowSizeMsg{{Width: 160, Height: 40}, {Width: 100, Height: 20}} {
		updated, _ := m.Update(window)
		m = updated.(Model)
		size := calculateSizes(window).hostList
		assert.Equal(t, size.width, m.hostList.list.Width())
		assert.Equal(t, size.height, m.hostList.list.Height())
		assert.Equal(t, list.Filtering, m.hostList.FilterState())
		assert.Equal(t, "web", m.hostList.list.FilterValue())
	}
}
