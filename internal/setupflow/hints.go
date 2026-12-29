package setupflow

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/projectsetup"
)

// HintsPath registra as dicas já mostradas (uma por situação).
const HintsPath = ".makercycle/state/HINTS"

// TaskHint devolve no máximo uma dica de crescimento para o início de um -task, só em terminal.
func TaskHint(tty bool, docsDir string) string {
	if !tty {
		return ""
	}
	shown, err := os.ReadFile(HintsPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	seen := func(name string) bool { return strings.Contains("\n"+string(shown), "\n"+name+"\n") }

	if !seen("growth") && noExecOptions() {
		if m := MeasureProject(".", DefaultMetricsLimits, time.Now); m.IsLarge() {
			return markHint(shown, "growth", fmt.Sprintf("[DICA] O projeto cresceu (%s). makercycle -setup propõe grafos e worktree.", m.Describe()))
		}
	}
	if !seen("context") && HasInitialContext(docsDir) && projectsetup.HasCodeFiles(".") {
		return markHint(shown, "context", "[DICA] O contexto do projeto ainda é o inicial. makercycle -setup faz o SCOUT atualizá-lo.")
	}
	return ""
}

func noExecOptions() bool {
	env, err := readEnvFile(projectsetup.ProjectEnvPath)
	if err != nil {
		return false
	}
	for _, k := range execKeys {
		if _, ok := env[k]; ok {
			return false
		}
	}
	return true
}

// markHint grava o marcador; sem marcador a dica não aparece, senão se repetiria para sempre.
func markHint(shown []byte, name, hint string) string {
	if err := os.MkdirAll(filepath.Dir(HintsPath), 0o755); err != nil {
		return ""
	}
	if err := os.WriteFile(HintsPath, append(shown, name+"\n"...), 0o644); err != nil {
		return ""
	}
	return hint
}
