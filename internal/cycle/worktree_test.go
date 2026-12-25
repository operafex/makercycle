package cycle

import (
	"bytes"
	"testing"
)

// WT2-H3: sem isolamento, os métodos em ponteiro nil preservam o comportamento atual.
func TestNilWorktreeSessionIsNoOp(t *testing.T) {
	var s *WorktreeSession
	if got := s.MainPath(ResumeEnvPath); got != ResumeEnvPath {
		t.Errorf("MainPath = %q", got)
	}
	st := ResumeState{Stage: 3, Stack: "Go", Attempt: 1}
	if got := s.WithResume(st); got != st {
		t.Errorf("WithResume = %+v", got)
	}
	s.SetOutcome(WorktreeApproved)
	var out bytes.Buffer
	s.Close(&out)
	if out.Len() != 0 {
		t.Errorf("Close em nil imprimiu %q", out.String())
	}
}
