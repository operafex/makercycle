package projectsetup

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/runlog"
)

func RunDeterministicChecks(stack core.StackConfig) bool {
	var report strings.Builder
	allPassed := true

	commands := []struct {
		label string
		cmd   string
	}{
		{"Suíte de Testes", stack.TestCmd},
		{"Verificação de Tipos / Vet", stack.TypeCmd},
		{"Linter", stack.LintCmd},
	}

	for _, c := range commands {
		if strings.TrimSpace(c.cmd) == "" {
			continue
		}
		fmt.Printf("\n> Executando %s: %s\n", c.label, c.cmd)
		runlog.LogEvent("ETAPA 4A: executando %s: %s", c.label, c.cmd)
		var output string
		var err error
		runlog.HoldIfInterrupted()
		t0 := time.Now()
		core.WithSpinner(fmt.Sprintf("ETAPA 4A: VERIFY: CHECK | %s", c.cmd), func() {
			output, err = RunShellCommand(c.cmd)
		})
		fmt.Print(output)
		status := "PASSED"
		if err != nil {
			status = "FAILED"
			allPassed = false
		}
		runlog.LogBlock(fmt.Sprintf("ETAPA 4A — %s (%s) — %s [%s]", c.label, c.cmd, status, core.FormatElapsed(time.Since(t0))), output)
		report.WriteString(fmt.Sprintf("## %s (`%s`) — %s\n\n```text\n%s\n```\n\n", c.label, c.cmd, status, output))
	}

	header := fmt.Sprintf("# Relatório de Verificação Determinística (Etapa 4A)\n\nALL_CHECKS_PASSED: %v\nStack: %s\nTimestamp: %s\n\n",
		allPassed, stack.Name, time.Now().Format(time.RFC3339))

	_ = os.WriteFile(".makercycle/state/VERIFY_REPORT.md", []byte(header+report.String()), 0644)
	runlog.LogEvent("ETAPA 4A: ALL_CHECKS_PASSED=%v", allPassed)
	return allPassed
}
