package core

import (
	"strings"
	"testing"
)

func TestResolveStageAcceptsOneToFive(t *testing.T) {
	for v := 1; v <= 5; v++ {
		got, err := ResolveStage(v)
		if err != nil || got != v {
			t.Fatalf("RS-H%d: resolveStage(%d) = %d, %v", v, v, got, err)
		}
	}
	for _, v := range []int{0, 6, -1} {
		if _, err := ResolveStage(v); err == nil {
			t.Fatalf("RS-X: etapa %d deveria ser rejeitada", v)
		} else if !strings.Contains(err.Error(), "1 a 5") {
			t.Fatalf("mensagem deve orientar \"1 a 5\": %v", err)
		}
	}
}
