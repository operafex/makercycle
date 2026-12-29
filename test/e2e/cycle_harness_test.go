package e2e

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/cycle"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Harness de ciclo completo: o binário real, um projeto git temporário e agentes
// falsos (um script por papel). Os testes observam comportamento — prompts
// enviados a cada agente, ordem das etapas, código de saída, arquivos gerados —
// em vez de procurar texto no código-fonte.
//
// Uso típico:
//
//	h := newCycleHarness(t)
//	h.ProjectEnv("MC_FORBIDDEN_PATHS", "secret/")
//	h.Hook("planner", `echo "UI_SKILL: REQUIRED" > .makercycle/state/PLAN.md`)
//	r := h.Run("-task", "demo")
//	h.CallsOf("maker")[0].Prompt // prompt recebido pelo MAKER
// ---------------------------------------------------------------------------

// fakeAgentScript é o único binário falso: os papéis são symlinks para ele (o papel vem de $0).
// Cada chamada grava $FAKE_STATE/calls/NNN-<papel>/argN e executa, nesta ordem:
//  1. $FAKE_STATE/hooks/<papel>.sh, se existir (tem a função default_behavior e as variáveis $role, $n e $k);
//  2. senão, default_behavior: produz o artefato "feliz" do papel.
const fakeAgentScript = `#!/bin/sh
role=$(basename "$0")
mkdir -p "$FAKE_STATE/calls" "$FAKE_STATE/count"
n=$(ls "$FAKE_STATE/calls" | wc -l | tr -d ' ')
n=$((n + 1))
k=$(ls "$FAKE_STATE/count" | grep -c "^$role\." || true)
k=$((k + 1))
: > "$FAKE_STATE/count/$role.$k"
dir="$FAKE_STATE/calls/$(printf '%03d' "$n")-$role"
mkdir -p "$dir"
i=0
for a in "$@"; do
  i=$((i + 1))
  printf '%s' "$a" > "$dir/arg$i"
done
mkdir -p .makercycle/state
all_args="$*"
default_behavior() {
  case "$role" in
    planner)
      printf 'UI_SKILL: NONE\nHUMANIZER: NONE\n\n# plano\n' > .makercycle/state/PLAN.md
      printf '# casos\n' > .makercycle/state/TEST_CASES.md ;;
    critic)
      printf 'SPEC_STATUS: APPROVED\n' > .makercycle/state/SPEC_REVIEW.md ;;
    auditor)
      printf 'SEC_STATUS: PASS\n' > .makercycle/state/SECURITY_REPORT.md ;;
    gatekeeper)
      printf 'ATTEMPT: %s\nDECISION: APPROVE_MERGE\n' "$k" > .makercycle/state/DECISION.md ;;
    comparator)
      case "$all_args" in
        *"MODO: pesos"*)
          printf 'OBJETIVO: objetivo falso\nPESO | correcao | 25 | j1\nPESO | seguranca | 30 | dados sensiveis\nPESO | escopo | 10 | j3\nPESO | custo | 5 | j4\nPESO | manutenibilidade | 15 | j5\nPESO | risco | 15 | j6\n' > .makercycle/state/COMPARE_WEIGHTS.md ;;
        *)
          { for l in A C; do printf 'manutenibilidade | %s | 3 | PLAN.md: "x"\nrisco | %s | 3 | PLAN.md: "x"\n' $l $l; done
            printf 'manutenibilidade | B | 5 | PLAN.md: "x"\nrisco | B | 5 | PLAN.md: "x"\nMOTIVO: B simples.\nVEREDITO: vencedor B\n'; } > .makercycle/state/COMPARISON.md ;;
      esac ;;
  esac
}
if [ -f "$FAKE_STATE/hooks/$role.sh" ]; then
  . "$FAKE_STATE/hooks/$role.sh"
else
  default_behavior
fi
echo ok
`

var cycleRoles = []string{"scout", "planner", "critic", "maker", "auditor", "gatekeeper", "comparator"}

// agentCall é uma invocação registrada de um agente falso.
type agentCall struct {
	Seq    int      // ordem global (1, 2, 3...)
	Role   string   // scout, planner, critic, maker, auditor, gatekeeper ou comparator
	Args   []string // argumentos exatos recebidos pelo binário
	Prompt string   // valor do argumento que segue -p
}

type cycleHarness struct {
	t     *testing.T
	Bin   string // binário makercycle compilado (compartilhado entre testes)
	Proj  string // diretório do projeto (repositório git)
	Home  string // HOME isolado
	Fake  string // diretório de estado dos agentes falsos
	env   []string
	pEnv  []string
	mEnv  []string
	setup bool
}

type cycleResult struct {
	Out  string
	Code int
}

// newCycleHarness monta o projeto, os agentes falsos e um ciclo "feliz" (tudo aprovado na 1ª tentativa).
func newCycleHarness(t *testing.T) *cycleHarness {
	t.Helper()
	// Cada harness tem projeto, HOME e ambiente próprios e roda o binário em subprocesso (sem os.Chdir nem
	// t.Setenv no processo de teste), então os testes que o usam podem rodar em paralelo.
	t.Parallel()
	bin := buildE2EBinary(t) // compila uma vez; pula em -short e no Windows
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git indisponível")
	}
	root := t.TempDir()
	h := &cycleHarness{
		t:    t,
		Bin:  bin,
		Proj: filepath.Join(root, "proj"),
		Home: filepath.Join(root, "home"),
		Fake: filepath.Join(root, "fake"),
	}
	binDir := filepath.Join(root, "bin")
	for _, d := range []string{h.Proj, h.Home, h.Fake, binDir, filepath.Join(h.Fake, "hooks")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fake := filepath.Join(binDir, "fake-agent")
	if err := os.WriteFile(fake, []byte(fakeAgentScript), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, role := range cycleRoles {
		if err := os.Symlink(fake, filepath.Join(binDir, role)); err != nil {
			t.Fatal(err)
		}
		h.mEnv = append(h.mEnv, "MC_"+strings.ToUpper(role)+"_BIN="+filepath.Join(binDir, role))
	}
	// Sem skills externas e sem notificações: o ciclo não deve tocar a rede nem o sistema do dev.
	h.mEnv = append(h.mEnv,
		`MC_AUTH_MODE="api_key"`, `MC_PLANNER_SKILL=""`, `MC_CRITIC_SKILL=""`, `MC_AUDITOR_SKILL=""`, `MC_NOTIFY="false"`)
	h.pEnv = []string{`MC_DOCS_DIR="docs"`, `MC_STACK_NAME="Go"`, `MC_TEST_CMD="true"`, `MC_TYPE_CMD="true"`, `MC_LINT_CMD=""`}

	for _, c := range [][]string{
		{"init", "-q"},
		{"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", h.Proj}, c...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", c, err, out)
		}
	}
	for _, n := range []string{"00_SCOUT.md", "01_PLANNER.md", "02_CRITIC.md", "03_MAKER.md", "04_AUDITOR.md", "05_GATEKEEPER.md"} {
		h.WriteFile(".makercycle/agents/"+n, testutil.ReadRepoFile(t, "internal/assets/agents/"+n))
	}
	h.WriteFile("docs/demands/.gitkeep", "")
	h.env = []string{
		"HOME=" + h.Home, "USERPROFILE=" + h.Home, "TERM=dumb",
		"PATH=" + binDir + ":/usr/bin:/bin:/usr/local/bin",
		"FAKE_STATE=" + h.Fake,
		"ANTHROPIC_API_KEY=fake-key-for-tests",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
	}
	return h
}

// WriteFile grava um arquivo relativo ao projeto.
func (h *cycleHarness) WriteFile(rel, content string) {
	h.t.Helper()
	p := filepath.Join(h.Proj, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

// ReadFile lê um arquivo relativo ao projeto ("" se não existir).
func (h *cycleHarness) ReadFile(rel string) string {
	b, err := os.ReadFile(filepath.Join(h.Proj, rel))
	if err != nil {
		return ""
	}
	return string(b)
}

// ProjectEnv acrescenta uma chave ao .makercycle/config/project.env do projeto.
func (h *cycleHarness) ProjectEnv(key, value string) {
	h.pEnv = append(h.pEnv, key+"="+strconv.Quote(value))
}

// ModelsEnv acrescenta uma chave ao .makercycle/config/models.env do projeto.
func (h *cycleHarness) ModelsEnv(key, value string) {
	h.mEnv = append(h.mEnv, key+"="+strconv.Quote(value))
}

// Setenv define uma variável de ambiente do processo makercycle.
func (h *cycleHarness) Setenv(key, value string) { h.env = append(h.env, key+"="+value) }

// Hook substitui o comportamento padrão de um papel por um trecho de shell (roda no diretório do projeto;
// disponíveis: $role, $n (chamada global), $k (chamada deste papel) e default_behavior).
func (h *cycleHarness) Hook(role, script string) {
	h.t.Helper()
	p := filepath.Join(h.Fake, "hooks", role+".sh")
	if err := os.WriteFile(p, []byte(script+"\n"), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

// Run executa o makercycle no projeto (stdin vazio) e devolve saída combinada e código de saída.
func (h *cycleHarness) Run(args ...string) cycleResult { return h.RunWithStdin("", args...) }

// RunWithStdin é Run com entrada padrão definida (respostas a prompts interativos).
func (h *cycleHarness) RunWithStdin(stdin string, args ...string) cycleResult {
	h.t.Helper()
	return h.RunFrom(strings.NewReader(stdin), args...)
}

// RunFrom é Run com um stdin qualquer; um *os.File (ex.: um terminal) chega direto ao processo.
func (h *cycleHarness) RunFrom(stdin io.Reader, args ...string) cycleResult {
	h.t.Helper()
	if !h.setup {
		h.WriteFile(".makercycle/config/models.env", strings.Join(h.mEnv, "\n")+"\n")
		h.WriteFile(".makercycle/config/project.env", strings.Join(h.pEnv, "\n")+"\n")
		h.setup = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.Bin, args...)
	cmd.Dir = h.Proj
	cmd.Env = h.env
	cmd.Stdin = stdin
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	if ctx.Err() != nil {
		h.t.Fatalf("timeout executando %v:\n%s", args, buf.String())
	}
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		h.t.Fatalf("executando %v: %v", args, err)
	}
	return cycleResult{Out: buf.String(), Code: code}
}

// Calls devolve todas as chamadas aos agentes, na ordem em que aconteceram.
func (h *cycleHarness) Calls() []agentCall {
	h.t.Helper()
	entries, err := os.ReadDir(filepath.Join(h.Fake, "calls"))
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	var calls []agentCall
	for _, name := range names {
		seq, role, _ := strings.Cut(name, "-")
		n, _ := strconv.Atoi(seq)
		c := agentCall{Seq: n, Role: role}
		for i := 1; ; i++ {
			b, err := os.ReadFile(filepath.Join(h.Fake, "calls", name, "arg"+strconv.Itoa(i)))
			if err != nil {
				break
			}
			c.Args = append(c.Args, string(b))
		}
		for i, a := range c.Args {
			if a == "-p" && i+1 < len(c.Args) {
				c.Prompt = c.Args[i+1]
			}
		}
		calls = append(calls, c)
	}
	return calls
}

// CallsOf filtra as chamadas de um papel.
func (h *cycleHarness) CallsOf(role string) []agentCall {
	var out []agentCall
	for _, c := range h.Calls() {
		if c.Role == role {
			out = append(out, c)
		}
	}
	return out
}

// Roles devolve só a sequência de papéis chamados (ex.: planner, critic, maker, auditor, gatekeeper).
func (h *cycleHarness) Roles() []string {
	var out []string
	for _, c := range h.Calls() {
		out = append(out, c.Role)
	}
	return out
}

// ---------------------------------------------------------------------------
// Teste de referência do harness
// ---------------------------------------------------------------------------

// HARNESS-H1: ciclo feliz percorre PLANNER → CRITIC → MAKER → AUDITOR → GATEKEEPER e aprova (código 0).
func TestCycleHarnessHappyPath(t *testing.T) {
	h := newCycleHarness(t)
	r := h.Run("-task", "demo do harness")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	want := []string{"planner", "critic", "maker", "auditor", "gatekeeper"}
	if got := h.Roles(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("sequência de agentes = %v; want %v", got, want)
	}
	for _, c := range h.Calls() {
		if c.Prompt == "" {
			t.Errorf("chamada %d (%s) sem prompt (-p): %v", c.Seq, c.Role, c.Args)
		}
	}
	if !strings.Contains(h.ReadFile(".makercycle/state/DECISION.md"), "DECISION: APPROVE_MERGE") {
		t.Errorf("DECISION.md sem APPROVE_MERGE:\n%s", h.ReadFile(".makercycle/state/DECISION.md"))
	}
}

// HARNESS-H2: um hook muda o comportamento do papel (aqui, o CRITIC reprova uma vez e depois aprova).
func TestCycleHarnessHookChangesBehavior(t *testing.T) {
	h := newCycleHarness(t)
	h.Hook("critic", `if [ "$k" = 1 ]; then printf 'SPEC_STATUS: REVISION_REQUIRED\n- ajuste X\n' > .makercycle/state/SPEC_REVIEW.md; else default_behavior; fi`)
	r := h.Run("-task", "demo do harness")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	want := []string{"planner", "critic", "planner", "critic", "maker", "auditor", "gatekeeper"}
	if got := h.Roles(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("sequência = %v; want %v", got, want)
	}
}

// sampleProgressState devolve um PROGRESS.json de exemplo com o status pedido (etapa E5 GATE aprovada).
func sampleProgressState(status string) cycle.ProgressState {
	return cycle.ProgressState{RunID: "20261212-180000", Demand: "docs/demands/2026-12-12-x.md", Stage: "S5", StageLabel: "E5 GATE",
		Attempt: 1, MaxAttempts: 3, Status: status, Outcome: "APPROVE_MERGE", StartedAt: "2026-12-12T18:00:00Z",
		Elapsed: "12m19s", TokensIn: 40000, TokensOut: 2100, LogFile: "docs/logs/x.log"}
}
