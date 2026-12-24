package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Isolamento via Git worktree — fiação no main, E2E com agentes falsos, models.env e READMEs
// (ver .makercycle/state/TEST_CASES.md: WT5-*, WT6-*)
// ---------------------------------------------------------------------------

// WT5-H1: flags, ordem de criação e pontos de desfecho no main.
func TestMainWiresWorktreeIsolation(t *testing.T) {
	main := mainBody(t)
	for _, want := range []string{
		`worktreeFlag := flag.Bool("worktree", false,`,
		`worktreeDirFlag := flag.String("worktree-dir", "",`,
		`resolveWorktreeConfig(setFlags["worktree"], *worktreeFlag, *worktreeDirFlag, *resumeFlag, os.Getenv)`,
		"attachWorktree(",
		"SetOutcome(worktreePaused)",
		"SetOutcome(worktreeApproved)",
		".MainPath(progressPath)",
		".MainPath(resumeEnvPath)",
	} {
		if !strings.Contains(main, want) {
			t.Errorf("main deve conter %q", want)
		}
	}
	// Valida antes de registrar a demanda; só cria o worktree depois dos mapas, logo antes da Etapa 1.
	requireOrder(t, main, "planWorktree(", "startRunLog(docsDir, logSuffix)", "registerDemandInDocs(", "generateImpact(", ".Enter(demandFile, refs)", "runSpecLoop(")

	src := readRepoFile(t, "makercycle.go")
	fin := src[strings.Index(src, "func finish(code int) {"):]
	fin = fin[:strings.Index(fin, "\n}\n")]
	requireOrder(t, fin, "finishActiveProgress(code)", "activeWorktree.Close(", "runLog.Close()", "os.Exit(code)")
}

// wtE2E é um projeto git com agentes falsos (scripts sh) que registram onde rodaram.
type wtE2E struct {
	bin, repo, home, wts, probe string
}

func newWtE2E(t *testing.T, decision, maker string) wtE2E {
	t.Helper()
	bin := buildE2EBinary(t)
	repo := wtRepo(t)
	e := wtE2E{bin: bin, repo: repo, home: t.TempDir(), wts: filepath.Join(t.TempDir(), "wts"), probe: filepath.Join(t.TempDir(), "probe.txt")}
	if err := os.Remove(filepath.Join(repo, resumeEnvPath)); err != nil {
		t.Fatal(err)
	}
	stubs := t.TempDir()
	models := "MC_AUTH_MODE=\"another\"\nMC_NOTIFY=\"false\"\n"
	for name, body := range map[string]string{
		"planner":    "echo 'UI_SKILL: NONE' > .makercycle/state/PLAN.md\nfor f in docs/demands/2*.md; do echo 'resumo do plano' >> \"$f\"; done",
		"critic":     "echo 'SPEC_STATUS: APPROVED' > .makercycle/state/SPEC_REVIEW.md",
		"maker":      "pwd -P > '" + e.probe + "'\ncat '" + repo + "/app.txt' >> '" + e.probe + "'\n" + maker,
		"auditor":    "echo 'SEC_STATUS: SECURE' > .makercycle/state/SECURITY_REPORT.md",
		"gatekeeper": "echo 'DECISION: " + decision + "' > .makercycle/state/DECISION.md",
	} {
		p := filepath.Join(stubs, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		models += "MC_" + strings.ToUpper(name) + "_BIN=\"" + p + "\"\n"
	}
	writeFiles(t, repo, map[string]string{
		".makercycle/config/models.env":  models,
		".makercycle/config/project.env": "MC_STACK_NAME=\"Go\"\nMC_TEST_CMD=\"test -f app.txt\"\nMC_TYPE_CMD=\"\"\nMC_LINT_CMD=\"\"\nMC_DATABASE=\"Nenhum\"\n",
	})
	wtCommit(t, repo)
	return e
}

func (e wtE2E) cmd(env []string, args ...string) (*exec.Cmd, *bytes.Buffer) {
	cmd := exec.Command(e.bin, args...)
	cmd.Dir = e.repo
	cmd.Env = append([]string{"HOME=" + e.home, "PATH=" + os.Getenv("PATH"), "TERM=dumb", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}, env...)
	cmd.Stdin = strings.NewReader("\n\n\n")
	buf := &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = buf, buf
	return cmd, buf
}

func (e wtE2E) run(t *testing.T, env []string, args ...string) e2eResult {
	t.Helper()
	cmd, buf := e.cmd(env, args...)
	timer := time.AfterFunc(60*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	if err := cmd.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			t.Fatal(err)
		}
	}
	return e2eResult{Out: buf.String(), Code: cmd.ProcessState.ExitCode()}
}

// assertPreserved confere log, demanda, INDEX, telemetria e progresso no repositório principal.
func (e wtE2E) assertPreserved(t *testing.T, r e2eResult, status string) {
	t.Helper()
	demands, _ := filepath.Glob(filepath.Join(e.repo, "docs", "demands", "*-entrega-isolada.md"))
	if len(demands) != 1 {
		t.Fatalf("demandas na main = %v\n%s", demands, r.Out)
	}
	if d := readString(t, demands[0]); !strings.Contains(d, "- **Status:** `"+status+"`") || !strings.Contains(d, "resumo do plano") {
		t.Errorf("demanda na main sem status %s ou sem o resumo do PLANNER:\n%s", status, d)
	}
	if idx := readString(t, filepath.Join(e.repo, "docs", "demands", "INDEX.md")); !strings.Contains(idx, "("+filepath.Base(demands[0])+") | `"+status+"`") {
		t.Errorf("INDEX.md sem o status %s:\n%s", status, idx)
	}
	logs, _ := filepath.Glob(filepath.Join(e.repo, "docs", "logs", "*-entrega-isolada.log"))
	if len(logs) == 0 || !strings.Contains(readString(t, logs[0]), "Código de saída final:") {
		t.Errorf("log completo ausente na main: %v", logs)
	}
	runs := readCSV(t, filepath.Join(e.repo, ".makercycle", "telemetry", "runs.csv"))
	if last := runs[len(runs)-1]; last[9] != status {
		t.Errorf("runs.csv: status = %q; want %q", last[9], status)
	}
	if !isFile(filepath.Join(e.repo, ".makercycle", "telemetry", "events.csv")) || !isFile(filepath.Join(e.repo, progressPath)) {
		t.Error("events.csv ou PROGRESS.json ausentes na main")
	}
}

const wtMakerEdit = "echo v2 > app.txt\necho novo > novo.txt"

// WT5-H2: aprovado com aplicação: o MAKER roda fora da main, que só muda ao final.
func TestE2EWorktreeApprovedApplies(t *testing.T) {
	e := newWtE2E(t, "APPROVE_MERGE", wtMakerEdit)
	r := e.run(t, []string{"MC_WORKTREE_APPLY_ON_APPROVE=true"}, "-task", "entrega isolada", "-worktree", "-worktree-dir", e.wts)
	if r.Code != 0 {
		t.Fatalf("código %d\n%s", r.Code, r.Out)
	}
	probe := strings.SplitN(readString(t, e.probe), "\n", 2)
	if isPathInside(probe[0], e.repo) || probe[1] != "v1\n" {
		t.Errorf("o MAKER deveria rodar fora da main, ainda intacta: %q", probe)
	}
	if readString(t, filepath.Join(e.repo, "app.txt")) != "v2\n" || readString(t, filepath.Join(e.repo, "novo.txt")) != "novo\n" {
		t.Errorf("entrega não aplicada\n%s", r.Out)
	}
	if wtCount(t, e.repo) != 1 {
		t.Error("worktree não removido")
	}
	e.assertPreserved(t, r, "APPROVED")
}

// WT5-H3: reprovado, ligado só pelo ambiente e na pasta padrão da home.
func TestE2EWorktreeFailureCleansUp(t *testing.T) {
	e := newWtE2E(t, "ESCALATE_PLANNER", wtMakerEdit)
	r := e.run(t, []string{"MC_ISOLATE_WORKTREE=true"}, "-task", "entrega isolada")
	if r.Code != 4 {
		t.Fatalf("código %d; want 4\n%s", r.Code, r.Out)
	}
	if readString(t, filepath.Join(e.repo, "app.txt")) != "v1\n" || wtCount(t, e.repo) != 1 {
		t.Errorf("main alterada ou worktree não removido\n%s", r.Out)
	}
	if left, _ := filepath.Glob(filepath.Join(e.home, ".makercycle", "worktrees", "*")); len(left) != 0 {
		t.Errorf("sobras em ~/.makercycle/worktrees: %v", left)
	}
	if !isFile(filepath.Join(e.repo, worktreePatchPath)) {
		t.Error("o trabalho reprovado deve ficar salvo como patch")
	}
	e.assertPreserved(t, r, "ESCALATE_PLANNER")
}

// WT5-H4: a cota pausa mantendo o worktree; -resume volta para ele sem precisar de -worktree.
func TestE2EWorktreeQuotaPauseAndResume(t *testing.T) {
	e := newWtE2E(t, "APPROVE_MERGE", "if [ ! -f parcial.txt ]; then echo p > parcial.txt; echo '429 too many requests'; exit 1; fi\n"+wtMakerEdit)
	r := e.run(t, nil, "-task", "entrega isolada", "-worktree", "-worktree-dir", e.wts)
	if r.Code != exitQuota || wtCount(t, e.repo) != 2 {
		t.Fatalf("código %d (want %d), worktrees=%d\n%s", r.Code, exitQuota, wtCount(t, e.repo), r.Out)
	}
	e.assertPreserved(t, r, "QUOTA_PAUSED")
	first := strings.SplitN(readString(t, e.probe), "\n", 2)[0]
	st, err := loadResumeState(filepath.Join(e.repo, resumeEnvPath))
	if err != nil || !wtSameDir(t, st.Worktree, first) || st.Stage != 3 {
		t.Fatalf("RESUME.env na main: %+v, %v", st, err)
	}

	r = e.run(t, []string{"MC_WORKTREE_APPLY_ON_APPROVE=true"}, "-resume")
	if r.Code != 0 {
		t.Fatalf("-resume: código %d\n%s", r.Code, r.Out)
	}
	if second := strings.SplitN(readString(t, e.probe), "\n", 2)[0]; second != first {
		t.Errorf("-resume rodou em %q; want o mesmo worktree %q", second, first)
	}
	if !isFile(filepath.Join(e.repo, "parcial.txt")) || readString(t, filepath.Join(e.repo, "app.txt")) != "v2\n" {
		t.Error("a entrega retomada deve incluir o trabalho anterior à pausa")
	}
	if wtCount(t, e.repo) != 1 || isFile(filepath.Join(e.repo, resumeEnvPath)) {
		t.Error("worktree e RESUME.env devem ser limpos após a aprovação")
	}
}

// WT5-E1: Ctrl-C no meio da Etapa 3 encerra com 130, sem worktree órfão.
func TestE2EWorktreeInterruptCleansUp(t *testing.T) {
	e := newWtE2E(t, "APPROVE_MERGE", "echo parcial > app.txt\nexec sleep 20")
	cmd, buf := e.cmd(nil, "-task", "entrega isolada", "-worktree", "-worktree-dir", e.wts)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(40*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	for i := 0; i < 300; i++ {
		if m, _ := filepath.Glob(filepath.Join(e.wts, "*", "app.txt")); len(m) == 1 && readString(t, m[0]) == "parcial\n" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = cmd.Process.Signal(os.Interrupt)
	_ = cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != exitInterrupted || exitInterrupted != 130 {
		t.Fatalf("código %d; want 130\n%s", code, buf.String())
	}
	if wtCount(t, e.repo) != 1 || readString(t, filepath.Join(e.repo, "app.txt")) != "v1\n" {
		t.Errorf("interrupção deixou worktree órfão ou alterou a main\n%s", buf.String())
	}
	if !isFile(filepath.Join(e.repo, worktreePatchPath)) {
		t.Error("o trabalho interrompido deve ficar salvo como patch")
	}
}

// WT5-E2: sem isolamento, o MAKER continua trabalhando direto no workspace.
func TestE2EWithoutWorktreeKeepsCurrentBehavior(t *testing.T) {
	e := newWtE2E(t, "APPROVE_MERGE", wtMakerEdit)
	r := e.run(t, nil, "-task", "entrega isolada")
	if r.Code != 0 {
		t.Fatalf("código %d\n%s", r.Code, r.Out)
	}
	if got := strings.SplitN(readString(t, e.probe), "\n", 2)[0]; !wtSameDir(t, got, e.repo) {
		t.Errorf("MAKER rodou em %q; want %q", got, e.repo)
	}
	if strings.Contains(r.Out, "[WORKTREE]") || isDir(filepath.Join(e.home, ".makercycle", "worktrees")) {
		t.Errorf("sem a opção nada de worktree deve aparecer\n%s", r.Out)
	}
	e.assertPreserved(t, r, "APPROVED")
}

// WT5-X1: configuração inválida falha antes de registrar a demanda.
func TestE2EWorktreeInvalidDirFailsEarly(t *testing.T) {
	e := newWtE2E(t, "APPROVE_MERGE", wtMakerEdit)
	r := e.run(t, nil, "-task", "entrega isolada", "-worktree", "-worktree-dir", filepath.Join(e.repo, "wt"))
	if r.Code != 1 || !strings.Contains(r.Out, "fora do repositório") {
		t.Fatalf("código %d\n%s", r.Code, r.Out)
	}
	if m, _ := filepath.Glob(filepath.Join(e.repo, "docs", "demands", "*-entrega-isolada.md")); len(m) != 0 {
		t.Errorf("a demanda não deveria ser registrada: %v", m)
	}
}

// WT6-H1: models.env declara as três chaves, desligadas por padrão.
func TestModelsEnvDeclaresWorktreeKeys(t *testing.T) {
	env := parseEnvContent(readRepoFile(t, ".makercycle/config/models.env"))
	for _, k := range []string{"MC_ISOLATE_WORKTREE", "MC_WORKTREE_KEEP_ON_FAILURE", "MC_WORKTREE_APPLY_ON_APPROVE"} {
		if v, ok := env[k]; !ok || v != "false" {
			t.Errorf("models.env: %s = %q (presente=%v); want false", k, v, ok)
		}
	}
}

// WT6-H2: os dois READMEs documentam o modo na mesma posição, com o código 130 na tabela.
func TestReadmesDocumentWorktree(t *testing.T) {
	needles := []string{"makercycle -task", "-worktree", "-worktree-dir", "MC_ISOLATE_WORKTREE", "MC_WORKTREE_KEEP_ON_FAILURE", "MC_WORKTREE_APPLY_ON_APPROVE",
		"~/.makercycle/worktrees/", "WORKTREE.patch", "git worktree list", "git worktree remove", "-resume", "node_modules", "HEAD"}
	for file, heads := range map[string][3]string{
		"README.md":       {"## AI assistants & live progress", "## Isolated runs (Git worktree)", "## Output layout"},
		"README.pt-BR.md": {"## Assistentes de IA e progresso em tempo real", "## Execução isolada (Git worktree)", "## Estrutura gerada"},
	} {
		c := readRepoFile(t, file)
		i0, i1, i2 := strings.Index(c, heads[0]), strings.Index(c, heads[1]), strings.Index(c, heads[2])
		if i0 < 0 || i1 < i0 || i2 < i1 {
			t.Errorf("%s: %q deve ficar entre %q e %q", file, heads[1], heads[0], heads[2])
			continue
		}
		for _, want := range needles {
			if !strings.Contains(c[i1:i2], want) {
				t.Errorf("%s: a seção de worktree deve conter %q", file, want)
			}
		}
		if !strings.Contains(c, "| `130` |") {
			t.Errorf("%s: tabela de códigos de saída sem `130`", file)
		}
	}
}
