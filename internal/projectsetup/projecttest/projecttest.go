// Package projecttest oferece asserts e fixtures de teste para a configuração de stack.
package projecttest

import (
	"testing"

	"github.com/operafex/makercycle/internal/core"
)

func AssertStack(t *testing.T, got, want core.StackConfig) {
	t.Helper()
	if got != want {
		t.Fatalf("StackConfig divergente:\n got: %+v\nwant: %+v", got, want)
	}
}

var (
	WantGo = core.StackConfig{Name: "Go", TestCmd: "go test -v -race ./...", TypeCmd: "go vet ./..."}
	WantTS = core.StackConfig{Name: "TypeScript + Node.js", TestCmd: "npm test", TypeCmd: "npx tsc --noEmit"}
)
