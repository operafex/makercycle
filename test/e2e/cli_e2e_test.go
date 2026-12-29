package e2e

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 5: fiação em makercycle.go (-version, -save-global, -force, -init unificado)
// Testes ponta a ponta com o binário real compilado num diretório temporário.
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: E2E-*)
// ---------------------------------------------------------------------------

var (
	e2eBuildOnce sync.Once
	e2eBinPath   string
	e2eBuildErr  error
	e2eBuildOut  []byte
)

func skipE2E(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("teste ponta a ponta ignorado em -short")
	}
	if runtime.GOOS == "windows" {
		t.Skip("teste ponta a ponta usa HOME/PATH POSIX")
	}
}

// parallelE2E libera o teste para rodar em paralelo. Só vale para quem executa o binário em subprocesso
// com diretórios e ambiente próprios; quem usa t.Setenv, os.Chdir ou cycletest.IsolateGit não pode chamá-lo.
func parallelE2E(t *testing.T) {
	t.Helper()
	skipE2E(t)
	t.Parallel()
}

// buildE2EBinary compila ./cmd/makercycle uma vez (sem ldflags) e devolve o caminho do binário.
func buildE2EBinary(t *testing.T) string {
	t.Helper()
	skipE2E(t)
	e2eBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "makercycle-e2e-")
		if err != nil {
			e2eBuildErr = err
			return
		}
		e2eBinPath = filepath.Join(dir, "makercycle")
		build := exec.Command("go", "build", "-o", e2eBinPath, "./cmd/makercycle")
		build.Dir = testutil.RepoRoot(t)
		e2eBuildOut, e2eBuildErr = build.CombinedOutput()
	})
	if e2eBuildErr != nil {
		t.Fatalf("go build falhou: %v\n%s", e2eBuildErr, e2eBuildOut)
	}
	return e2eBinPath
}

type e2eResult struct {
	Out  string
	Code int
}

// runE2E executa o binário em dir com ambiente mínimo e controlado (HOME isolado, PATH sem CLIs de agente).
func runE2E(t *testing.T, bin, dir, home, stdin string, args ...string) e2eResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	emptyPath := t.TempDir()
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "PATH=" + emptyPath, "TERM=dumb"}
	cmd.Stdin = strings.NewReader(stdin)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("timeout executando %v:\n%s", args, buf.String())
	}
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("executando %v: %v", args, err)
	}
	return e2eResult{Out: buf.String(), Code: code}
}

// E2E-H1: -version imprime GetVersion() e sai com 0.
func TestE2EVersionFlag(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	r := runE2E(t, bin, t.TempDir(), t.TempDir(), "", "-version")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if got := strings.TrimSpace(r.Out); got != "makercycle v0.1.0" {
		t.Errorf("-version = %q; want %q", got, "makercycle v0.1.0")
	}
}

// E2E-H2: a versão é injetável pelas mesmas ldflags do release.yml (tag "v9.8.7" → sem "v" duplicado).
func TestE2EVersionInjectedByReleaseLdflags(t *testing.T) {
	parallelE2E(t)
	skipE2E(t)
	bin := filepath.Join(t.TempDir(), "makercycle")
	build := exec.Command("go", "build", "-ldflags=-s -w -X main.Version=v9.8.7", "-o", bin, "./cmd/makercycle")
	build.Dir = testutil.RepoRoot(t)
	out, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("go build com ldflags falhou: %v\n%s", err, out)
	}
	r := runE2E(t, bin, t.TempDir(), t.TempDir(), "", "-version")
	if got := strings.TrimSpace(r.Out); got != "makercycle v9.8.7" {
		t.Errorf("-version = %q; want %q", got, "makercycle v9.8.7")
	}
}

// E2E-H3: -save-global copia o models.env do projeto para ~/.makercycle/config/models.env e sai com 0.
func TestE2ESaveGlobal(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	proj, home := t.TempDir(), t.TempDir()
	testutil.WriteFiles(t, proj, map[string]string{".makercycle/config/models.env": "MC_MAX_ATTEMPTS=7\n"})
	r := runE2E(t, bin, proj, home, "", "-save-global")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if got := testutil.ReadString(t, filepath.Join(home, ".makercycle", "config", "models.env")); got != "MC_MAX_ATTEMPTS=7\n" {
		t.Errorf("global = %q; want cópia do projeto", got)
	}
	if !strings.Contains(r.Out, "[OK]") {
		t.Errorf("saída deveria confirmar com [OK]:\n%s", r.Out)
	}
}

// E2E-X1: -save-global sem models.env no projeto falha (código != 0) e não cria o global.
func TestE2ESaveGlobalWithoutProjectFileFails(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	proj, home := t.TempDir(), t.TempDir()
	r := runE2E(t, bin, proj, home, "", "-save-global")
	if r.Code == 0 {
		t.Fatalf("código = 0; want != 0\n%s", r.Out)
	}
	if projectsetup.IsFile(filepath.Join(home, ".makercycle", "config", "models.env")) {
		t.Error("global não deveria ser criado")
	}
}

// E2E-H4: -init num projeto novo herda o models.env global, extrai agentes, cria .gitkeep,
// atualiza .gitignore, confirma a stack e NÃO instala skills (global sem MC_*_SKILL) nem roda o SCOUT (sem código).
func TestE2EInitInheritsGlobalModelsEnv(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	proj, home := t.TempDir(), t.TempDir()
	testutil.WriteFiles(t, proj, map[string]string{"go.mod": "module exemplo\n\ngo 1.22\n"})
	testutil.WriteFiles(t, home, map[string]string{".makercycle/config/models.env": "MC_MAX_ATTEMPTS=4\n"})

	r := runE2E(t, bin, proj, home, "\n", "-init", "-docs-dir", "docs")

	// [REGRESSÃO JUSTIFICADA] PRD 7 (R3.1): o -init extrai também o contrato do COMPARATOR.
	for _, n := range []string{"00_SCOUT.md", "01_PLANNER.md", "02_CRITIC.md", "03_MAKER.md", "04_AUDITOR.md", "05_GATEKEEPER.md", "06_COMPARATOR.md"} {
		got := testutil.ReadString(t, filepath.Join(proj, ".makercycle", "agents", n))
		if want := testutil.ReadRepoFile(t, filepath.Join("internal", "assets", "agents", n)); got != want {
			t.Errorf("%s extraído difere do template do repositório", n)
		}
	}
	// [REGRESSÃO JUSTIFICADA] PRD 7 (R4.1): o -init cria também <docs>/comparisons/.
	for _, sub := range []string{"demands", "logs", "references", "comparisons"} {
		if !projectsetup.IsFile(filepath.Join(proj, "docs", sub, ".gitkeep")) {
			t.Errorf("docs/%s/.gitkeep ausente", sub)
		}
	}
	if got := testutil.ReadString(t, filepath.Join(proj, ".makercycle", "config", "models.env")); got != "MC_MAX_ATTEMPTS=4\n" {
		t.Errorf("models.env = %q; want herdado da home", got)
	}
	gi := testutil.ReadString(t, filepath.Join(proj, ".gitignore"))
	// [REGRESSÃO JUSTIFICADA] project.env deixou o .gitignore (versionado pela equipe); secrets.env entrou.
	for _, e := range []string{".makercycle/state/", ".makercycle/telemetry/", ".makercycle/config/secrets.env"} {
		if !strings.Contains(gi, e) {
			t.Errorf(".gitignore sem %q", e)
		}
	}
	if strings.Contains(gi, ".makercycle/config/project.env") {
		t.Errorf(".gitignore não deve mais ignorar project.env:\n%s", gi)
	}
	s, err := projectsetup.LoadProjectStack(filepath.Join(proj, ".makercycle", "config", "project.env"))
	if err != nil || s.Name != "Go" {
		t.Errorf("stack confirmada = %+v (err %v); want Go\n%s", s, err, r.Out)
	}
	if strings.Contains(r.Out, "npx skills add") {
		t.Errorf("não deveria instalar skills sem MC_*_SKILL declaradas:\n%s", r.Out)
	}
	if strings.Contains(r.Out, "ETAPA 0") {
		t.Errorf("não deveria rodar o SCOUT sem arquivos de código:\n%s", r.Out)
	}
}

// E2E-H5: sem global → template embutido idêntico ao models.env do repositório;
// -init repetido preserva agentes customizados; -force restaura o template.
func TestE2EInitTemplateAndForce(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	proj, home := t.TempDir(), t.TempDir()

	runE2E(t, bin, proj, home, "\n", "-init")
	if got, want := testutil.ReadString(t, filepath.Join(proj, ".makercycle", "config", "models.env")), testutil.ReadRepoFile(t, "internal/assets/config/models.env"); got != want {
		t.Error("models.env extraído difere do template embutido do repositório")
	}

	planner := filepath.Join(proj, ".makercycle", "agents", "01_PLANNER.md")
	if err := os.WriteFile(planner, []byte("customizado\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runE2E(t, bin, proj, home, "\n", "-init")
	if got := testutil.ReadString(t, planner); got != "customizado\n" {
		t.Errorf("-init sem -force sobrescreveu agente customizado: %q", got)
	}

	runE2E(t, bin, proj, home, "\n", "-init", "-force")
	if got, want := testutil.ReadString(t, planner), testutil.ReadRepoFile(t, "internal/assets/agents/01_PLANNER.md"); got != want {
		t.Error("-init -force não restaurou o template do agente")
	}
	if projectsetup.IsFile(filepath.Join(home, ".makercycle", "config", "models.env")) {
		t.Error("-init não deve gravar na home sem -save-global")
	}
}

// E2E-H8: -init herda ~/.makercycle/config/secrets.env (0600), a chave passa a valer na mesma execução
// (o SCAN deixa de ser pulado por falta de chave) e o valor nunca aparece na saída nem nos logs.
func TestE2EInitInheritsGlobalSecretsEnv(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	proj, home := t.TempDir(), t.TempDir()
	testutil.WriteFiles(t, proj, map[string]string{"go.mod": "module exemplo\n\ngo 1.22\n", "main.go": "package main\n\nfunc main() {}\n"})
	const secret = "sk-e2e-home-0123456789"
	testutil.WriteFiles(t, home, map[string]string{".makercycle/config/secrets.env": "ANTHROPIC_API_KEY=" + secret + "\n"})

	r := runE2E(t, bin, proj, home, "\n", "-init", "-docs-dir", "docs")

	p := filepath.Join(proj, ".makercycle", "config", "secrets.env")
	if got := testutil.ReadString(t, p); got != "ANTHROPIC_API_KEY="+secret+"\n" {
		t.Fatalf("secrets.env não herdado da home:\n%s", r.Out)
	}
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("secrets.env deve ter permissão 0600: %v %v", fi, err)
	}
	if strings.Contains(r.Out, "nenhuma API key encontrada") {
		t.Errorf("a chave herdada deveria satisfazer a auth na mesma execução:\n%s", r.Out)
	}
	if !strings.Contains(r.Out, "ETAPA 0: SCAN") {
		t.Errorf("com código e chave herdada, o -init deveria tentar o SCAN:\n%s", r.Out)
	}
	if strings.Contains(r.Out, secret) {
		t.Error("o valor da chave vazou na saída do -init")
	}
	logs, _ := os.ReadDir(filepath.Join(proj, "docs", "logs"))
	for _, e := range logs {
		if b, err := os.ReadFile(filepath.Join(proj, "docs", "logs", e.Name())); err == nil && strings.Contains(string(b), secret) {
			t.Errorf("o valor da chave vazou em docs/logs/%s", e.Name())
		}
	}
}

// E2E-E5: sem secrets.env na home, nada é criado e o comportamento anterior (SCAN pulado sem chave) se mantém.
func TestE2EInitWithoutGlobalSecretsEnv(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	proj, home := t.TempDir(), t.TempDir()
	testutil.WriteFiles(t, proj, map[string]string{"go.mod": "module exemplo\n\ngo 1.22\n", "main.go": "package main\n\nfunc main() {}\n"})

	r := runE2E(t, bin, proj, home, "\n", "-init", "-docs-dir", "docs")

	if projectsetup.IsFile(filepath.Join(proj, ".makercycle", "config", "secrets.env")) {
		t.Error("secrets.env não deve ser criado sem cópia global")
	}
	if !strings.Contains(r.Out, "nenhuma API key encontrada") {
		t.Errorf("sem chave, o SCAN deve ser pulado com aviso:\n%s", r.Out)
	}
}
