package cycle

import (
	"testing"
)

// WT-H6: código de saída do -watch.
func TestWatchExitCode(t *testing.T) {
	for status, want := range map[string]int{ProgressDone: 0, ProgressPaused: 0, ProgressError: 1, ProgressRunning: 0, "": 0} {
		if got := WatchExitCode(ProgressState{Status: status}); got != want {
			t.Errorf("watchExitCode(%q) = %d; want %d", status, got, want)
		}
	}
}
