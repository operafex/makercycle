package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Comparação de alternativas (PRD 7) com o binário real e agentes falsos. Aqui só o que atravessa processos: prompts,
// isolamento, telemetria, progresso, sinais e segredos. As teclas e as regras de decisão ficam em internal/compare.
// Ver .makercycle/state/TEST_CASES.md: CE-*
// ---------------------------------------------------------------------------

const compareRef = "# Cache\n\n## Alternativas\n\n### A: Redis\n\nTEXTO-DA-A servidor dedicado.\n\n### B: LRU\n\nTEXTO-DA-B mapa em memória.\n\n### C: SQLite\n\nTEXTO-DA-C tabela local.\n"

// newCompareHarness é o harness com a referência das três alternativas e um MAKER que grava entrega.txt.
func newCompareHarness(t *testing.T) *cycleHarness {
	t.Helper()
	h := newCycleHarness(t)
	h.WriteFile("docs/references/cache.md", compareRef)
	h.WriteFile(".gitignore", ".makercycle/\ndocs/\n")
	for _, c := range [][]string{{"add", ".gitignore"}, {"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "-m", "ignore"}} {
		if out, err := exec.Command("git", append([]string{"-C", h.Proj}, c...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", c, err, out)
		}
	}
	h.Hook("maker", `pwd -P >> "$FAKE_STATE/maker-dirs"; echo entrega > entrega.txt`)
	return h
}

// compareJSON lê os campos do COMPARE.json que os testes conferem.
type compareJSON struct {
	CompareID    string `json:"compare_id"`
	Dir          string `json:"dir"`
	Status       string `json:"status"`
	Winner       string `json:"winner"`
	Mode         string `json:"mode"`
	DecisionBy   string `json:"decision_by"`
	Objective    string `json:"objective"`
	WeightSource string `json:"weights_source"`
	Alternatives []struct {
		Label   string   `json:"label"`
		Status  string   `json:"status"`
		Reason  string   `json:"reason"`
		RunIDs  []string `json:"run_ids"`
		Metrics struct {
			Attempts     int  `json:"attempts"`
			Tokens       int  `json:"tokens"`
			TokensIn     int  `json:"tokens_in"`
			FilesChanged int  `json:"files_changed"`
			LinesAdded   int  `json:"lines_added"`
			ChecksPassed bool `json:"checks_passed"`
		} `json:"metrics"`
	} `json:"alternatives"`
}

func (h *cycleHarness) compareState() compareJSON {
	h.t.Helper()
	var st compareJSON
	raw := h.ReadFile(".makercycle/state/COMPARE.json")
	if raw == "" {
		h.t.Fatal("COMPARE.json ausente")
	}
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		h.t.Fatalf("COMPARE.json: %v", err)
	}
	return st
}

func (h *cycleHarness) git(args ...string) string {
	h.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", h.Proj}, args...)...).CombinedOutput()
	if err != nil {
		h.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (h *cycleHarness) worktrees() int {
	return strings.Count(h.git("worktree", "list", "--porcelain"), "worktree ")
}

func (h *cycleHarness) makerDirs() []string {
	b, _ := os.ReadFile(filepath.Join(h.Fake, "maker-dirs"))
	return strings.Fields(string(b))
}

// runsBy indexa runs.csv por coluna.
func (h *cycleHarness) runs() []map[string]string {
	h.t.Helper()
	rows := testutil.ReadCSV(h.t, filepath.Join(h.Proj, ".makercycle/telemetry/runs.csv"))
	var out []map[string]string
	for _, r := range rows[1:] {
		m := map[string]string{}
		for i, c := range rows[0] {
			m[c] = r[i]
		}
		out = append(out, m)
	}
	return out
}

// CE-H1: três ciclos isolados, só a comparação: main limpa, prompts separados, telemetria e arquivos (critérios 4, 5, 12, 17 e 20).
func TestE2ECompareOnlyIsolatesAlternatives(t *testing.T) {
	h := newCompareHarness(t)
	h.Setenv("MC_WORKTREE_APPLY_ON_APPROVE", "true")
	r := h.Run("-task", "criar cache", "-ref", "cache.md", "-compare-only")
	if r.Code != 0 {
		t.Fatalf("código %d\n%s", r.Code, r.Out)
	}
	cycle := "planner,critic,maker,auditor,gatekeeper,"
	if got := strings.Join(h.Roles(), ","); got != cycle+cycle+cycle+"comparator" {
		t.Fatalf("chamadas = %s", got)
	}
	names := []string{"TEXTO-DA-A", "TEXTO-DA-B", "TEXTO-DA-C"}
	for i, c := range h.Calls()[:15] {
		for j, text := range names {
			if has := strings.Contains(c.Prompt, text); has != (i/5 == j) {
				t.Errorf("chamada %d (%s) cita %s = %v", c.Seq, c.Role, text, has)
			}
		}
	}
	dirs := h.makerDirs()
	if len(dirs) != 3 || dirs[0] == dirs[1] || dirs[1] == dirs[2] {
		t.Errorf("pastas do MAKER = %v; want 3 distintas", dirs)
	}
	if s := h.git("status", "--porcelain"); s != "" || h.ReadFile("entrega.txt") != "" || h.worktrees() != 1 {
		t.Errorf("a main mudou (%q) ou sobrou worktree (%d)", s, h.worktrees())
	}
	st := h.compareState()
	if st.Status != "awaiting_decision" || st.Winner != "B" || len(st.Alternatives) != 3 {
		t.Fatalf("estado = %+v", st)
	}
	runs := h.runs()
	for i, a := range st.Alternatives {
		m := a.Metrics
		if a.Status != "approved" || m.Attempts != 1 || m.FilesChanged != 1 || m.LinesAdded != 1 || !m.ChecksPassed || len(a.RunIDs) != 1 {
			t.Errorf("%s = %+v", a.Label, a)
			continue
		}
		row := runs[i]
		if row["RunID"] != a.RunIDs[0] || row["CompareRole"] != "alt" || row["Alternative"] != a.Label || row["CompareID"] != st.CompareID || row["TotalTokensIn"] == "0" {
			t.Errorf("runs.csv de %s = %v", a.Label, row)
		}
	}
	if last := runs[len(runs)-1]; len(runs) != 4 || last["CompareRole"] != "compare" {
		t.Errorf("a comparação registra uma linha própria: %v", runs)
	}
	for _, f := range []string{"RESUMO.md", "MATRIZ.md", "MATRIZ.csv", "RELATORIO.md", "COMPARE.json", "B/PLAN.md", "B/TEST_CASES.md", "B/SPEC_REVIEW.md",
		"B/VERIFY_REPORT.md", "B/SECURITY_REPORT.md", "B/DECISION.md", "B/alt.patch", "B/ciclo.log", "B/testes-finais.log"} {
		if h.ReadFile(filepath.Join(st.Dir, f)) == "" {
			t.Errorf("%s ausente ou vazio", f)
		}
	}
	if md := h.ReadFile(".makercycle/telemetry/TELEMETRY.md"); !strings.Contains(md, "## Comparações") || !strings.Contains(md, st.CompareID) {
		t.Error("TELEMETRY.md sem a comparação")
	}
	lines := strings.Split(strings.TrimSpace(r.Out), "\n")
	if !strings.Contains(strings.Join(lines[max(0, len(lines)-4):], "\n"), "makercycle -decide B") {
		t.Errorf("o comando de decisão deve fechar a saída:\n%s", r.Out)
	}
}

// CE-H2: automático: pesos pelo objetivo, vencedora implementada no workspace com um ciclo novo (critérios 14, 27 e 28).
func TestE2ECompareAutomaticFinalCycle(t *testing.T) {
	h := newCompareHarness(t)
	h.WriteFile("docs/PROJECT_CONTEXT.md", "# Contexto\n\n## 1. Visão Geral & Stack\n\nPlataforma de pagamentos com dados sensíveis.\n")
	r := h.Run("-task", "criar cache", "-ref", "cache.md", "-compare", "-goal", "META-DA-COMPARACAO")
	if r.Code != 0 {
		t.Fatalf("código %d\n%s", r.Code, r.Out)
	}
	cmp := h.CallsOf("comparator")
	if len(cmp) != 2 || cmp[0].Seq != 1 || !strings.Contains(cmp[0].Prompt, "pagamentos") || !strings.Contains(cmp[0].Prompt, "META-DA-COMPARACAO") {
		t.Fatalf("a chamada de pesos vem antes dos ciclos: %+v", cmp)
	}
	st := h.compareState()
	if st.Status != "done" || st.DecisionBy != "auto" || st.WeightSource != "objective" || st.Objective == "" {
		t.Errorf("estado = %+v", st)
	}
	dirs, main := h.makerDirs(), h.git("rev-parse", "--show-toplevel")
	if len(dirs) != 4 || dirs[3] != main || h.ReadFile("entrega.txt") != "entrega\n" {
		t.Errorf("o ciclo final deveria rodar em %s: %v", main, dirs)
	}
	p := h.CallsOf("planner")
	if len(p) != 4 {
		t.Fatalf("%d planejamentos; want 4 (o final não reabre a comparação)", len(p))
	}
	for _, want := range []string{"Implementar a alternativa B", "RESUMO.md", "/B/PLAN.md", "docs/references/cache.md", "TEXTO-DA-B"} {
		if !strings.Contains(p[3].Prompt, want) {
			t.Errorf("prompt final sem %q", want)
		}
	}
	if runs := h.runs(); runs[len(runs)-1]["CompareRole"] != "final" || runs[len(runs)-1]["Alternative"] != "B" {
		t.Errorf("runs.csv = %v", runs)
	}
}

// CE-E1: uma reprovada não interrompe as demais (critério 6) e não passa pelos testes finais (critério 32).
func TestE2ECompareRejectedAlternativeContinues(t *testing.T) {
	h := newCompareHarness(t)
	h.Hook("gatekeeper", `if [ "$k" = 2 ]; then echo 'DECISION: AMEND_TEST' > .makercycle/state/DECISION.md; else default_behavior; fi`)
	r := h.Run("-task", "criar cache", "-ref", "cache.md", "-compare-only", "-sim", "conta: echo x >> \"$FAKE_STATE/sims\"")
	st := h.compareState()
	if r.Code != 0 || len(st.Alternatives) != 3 || st.Alternatives[1].Status != "rejected" || !strings.Contains(st.Alternatives[1].Reason, "AMEND_TEST") ||
		st.Alternatives[2].Status != "approved" || st.Winner == "B" {
		t.Fatalf("código %d, estado %+v\n%s", r.Code, st, r.Out)
	}
	if b, _ := os.ReadFile(filepath.Join(h.Fake, "sims")); string(b) != "x\nx\n" {
		t.Errorf("a simulação deveria rodar só nas 2 aprovadas: %q", b)
	}
}

// CE-X1: alternativas detectadas sem flag e sem terminal: erro de uso sem agente; -no-compare segue o ciclo normal (critério 26).
func TestE2EDetectionRequiresChoice(t *testing.T) {
	h := newCompareHarness(t)
	r := h.Run("-task", "criar cache", "-ref", "cache.md")
	if r.Code != 1 || len(h.Calls()) != 0 || !strings.Contains(r.Out, "-no-compare") || h.worktrees() != 1 {
		t.Fatalf("código %d, %d chamadas\n%s", r.Code, len(h.Calls()), r.Out)
	}
	if m, _ := filepath.Glob(filepath.Join(h.Proj, "docs/demands/2*.md")); len(m) != 0 {
		t.Errorf("a demanda não deveria ser registrada: %v", m)
	}
	if r = h.Run("-task", "criar cache", "-ref", "cache.md", "-no-compare"); r.Code != 0 || len(h.Calls()) != 5 {
		t.Errorf("-no-compare: código %d, %d chamadas\n%s", r.Code, len(h.Calls()), r.Out)
	}
}

// CE-X2: -alt com -ab-arm é recusado antes de qualquer agente (critério 1).
func TestE2ECompareRejectsABArm(t *testing.T) {
	h := newCompareHarness(t)
	r := h.Run("-task", "x", "-alt", "A: um", "-alt", "B: dois", "-ab-arm", "B-x")
	if r.Code != 1 || len(h.Calls()) != 0 || !strings.Contains(r.Out, "-ab-arm") {
		t.Errorf("código %d, %d chamadas\n%s", r.Code, len(h.Calls()), r.Out)
	}
}

// CE-E2: cota durante B: código 5 e -resume retoma B no mesmo worktree, sem repetir A (critério 18).
func TestE2ECompareQuotaResume(t *testing.T) {
	h := newCompareHarness(t)
	h.Hook("maker", `pwd -P >> "$FAKE_STATE/maker-dirs"
if [ "$k" = 2 ]; then echo '429 too many requests'; exit 1; fi
echo entrega > entrega.txt`)
	if r := h.Run("-task", "criar cache", "-ref", "cache.md", "-compare-only"); r.Code != 5 || h.worktrees() != 2 {
		t.Fatalf("código %d, worktrees %d\n%s", r.Code, h.worktrees(), r.Out)
	}
	if p := h.ReadFile(".makercycle/state/PROGRESS.json"); !strings.Contains(p, `"status": "paused"`) || !strings.Contains(p, `"alternative": "B"`) {
		t.Errorf("PROGRESS.json na pausa:\n%s", p)
	}
	r := h.Run("-resume")
	st := h.compareState()
	if r.Code != 0 || st.Status != "awaiting_decision" || h.worktrees() != 1 {
		t.Fatalf("-resume: código %d, status %q\n%s", r.Code, st.Status, r.Out)
	}
	if n := len(h.CallsOf("planner")); n != 3 {
		t.Errorf("%d planejamentos; want 3 (A e o plano de B não se repetem)", n)
	}
	if d := h.makerDirs(); len(d) != 4 || d[1] != d[2] {
		t.Errorf("B deveria continuar no mesmo worktree: %v", d)
	}
}

// CE-E3: Ctrl-C no meio de uma alternativa remove o worktree e sai com 130 (critério 21).
func TestE2ECompareInterrupt(t *testing.T) {
	h := newCompareHarness(t)
	h.Hook("maker", `echo parcial > "$FAKE_STATE/comecou"; exec sleep 20`)
	h.Run("-version") // grava models.env e project.env
	cmd := exec.Command(h.Bin, "-task", "criar cache", "-ref", "cache.md", "-compare")
	cmd.Dir, cmd.Env = h.Proj, h.env
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	cmd.WaitDelay = time.Second // o agente falso herda a saída
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(40*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	for i := 0; i < 400; i++ {
		if _, err := os.Stat(filepath.Join(h.Fake, "comecou")); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = cmd.Process.Signal(os.Interrupt)
	_ = cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 130 || h.worktrees() != 1 {
		t.Errorf("código %d, worktrees %d\n%s", code, h.worktrees(), buf.String())
	}
}

// CE-X3: chaves de API e secrets.env não chegam aos testes finais nem às simulações, e nenhum valor é gravado (critérios 13 e 33).
func TestE2ECompareKeepsSecretsOut(t *testing.T) {
	h := newCompareHarness(t)
	h.Setenv("OPENAI_API_KEY", "sk-sentinela-openai")
	h.WriteFile(".makercycle/config/secrets.env", "GEMINI_API_KEY=sk-sentinela-gemini\nDB_PASSWORD=senha-sentinela\n")
	h.Hook("auditor", `default_behavior; env >> .makercycle/state/SECURITY_REPORT.md`) // um agente descuidado copia o ambiente
	r := h.Run("-task", "criar cache", "-ref", "cache.md", "-compare-only", "-sim", "ambiente: env > \"$FAKE_STATE/env-sim\"; env")
	if r.Code != 0 {
		t.Fatalf("código %d\n%s", r.Code, r.Out)
	}
	env, err := os.ReadFile(filepath.Join(h.Fake, "env-sim"))
	if err != nil {
		t.Fatal(err)
	}
	sentinels := []string{"sk-sentinela-openai", "sk-sentinela-gemini", "senha-sentinela", "fake-key-for-tests"}
	for _, s := range sentinels {
		if strings.Contains(string(env), s) {
			t.Errorf("%s visível na simulação", s)
		}
	}
	for _, root := range []string{h.compareState().Dir, ".makercycle/telemetry", ".makercycle/state"} {
		_ = filepath.Walk(filepath.Join(h.Proj, root), func(p string, fi os.FileInfo, err error) error {
			if err != nil || fi.IsDir() {
				return nil
			}
			b, _ := os.ReadFile(p)
			for _, s := range sentinels {
				if bytes.Contains(b, []byte(s)) {
					t.Errorf("%s contém %s", p, s)
				}
			}
			return nil
		})
	}
}

// CE-H3: a configuração é a mesma para todas, mesmo que o models.env mude no meio da comparação (R2.3).
func TestE2ECompareFreezesConfiguration(t *testing.T) {
	h := newCompareHarness(t)
	h.ModelsEnv("MC_MAKER_MODEL", "modelo-inicial")
	h.Hook("gatekeeper", `default_behavior; sed 's/modelo-inicial/modelo-trocado/' "`+h.Proj+`/.makercycle/config/models.env" > "$FAKE_STATE/m" && cp "$FAKE_STATE/m" "`+h.Proj+`/.makercycle/config/models.env"`)
	if r := h.Run("-task", "criar cache", "-ref", "cache.md", "-compare-only", "-auditor-model", "auditor-da-flag"); r.Code != 0 {
		t.Fatalf("código %d\n%s", r.Code, r.Out)
	}
	for role, want := range map[string]string{"maker": "modelo-inicial", "auditor": "auditor-da-flag"} {
		calls := h.CallsOf(role)
		if len(calls) != 3 {
			t.Fatalf("%s: %d chamadas", role, len(calls))
		}
		for _, c := range calls {
			if !strings.Contains(strings.Join(c.Args, " "), "--model "+want) {
				t.Errorf("%s (chamada %d) com outro modelo: %q", role, c.Seq, c.Args[:2])
			}
		}
	}
}
