// Package runlogtest oferece helpers de teste que ativam um log de execução temporário.
package runlogtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/operafex/makercycle/internal/runlog"
)

// WithTestRunLog ativa um log de execução temporário e devolve uma função que o fecha e retorna o conteúdo.
func WithTestRunLog(t *testing.T) func() string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "docs")
	l, err := runlog.InitRunLog(dir, "fallback")
	if err != nil {
		t.Fatal(err)
	}
	prev := runlog.Current
	runlog.Current = l
	return func() string {
		l.Close()
		runlog.Current = prev
		b, _ := os.ReadFile(filepath.Join(dir, "logs", l.Name))
		return string(b)
	}
}

// CloseGlobal fecha o log singleton aberto por startRunLog dentro do fluxo testado.
func CloseGlobal(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		if runlog.Current != nil {
			runlog.Current.Close()
			runlog.Current = nil
		}
	})
}
