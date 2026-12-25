package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Tasks 2, 5, 6, 7 e 8: fiação em makercycle.go / init_run.go / stage_summary.go, READMEs e E2E
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: PW-*)
// Referência: docs/references/prd-4-assistant-skill-and-preflight.md (critérios 1 a 5)
// ---------------------------------------------------------------------------

func requireOrder(t *testing.T, src string, needles ...string) {
	t.Helper()
	last := -1
	for _, n := range needles {
		i := strings.Index(src, n)
		if i < 0 {
			t.Errorf("trecho ausente: %q", n)
			return
		}
		if i < last {
			t.Errorf("ordem errada: %q deveria vir depois de %q", n, needles)
			return
		}
		last = i
	}
}

// PW-H5: os dois READMEs documentam a skill, o progresso, -watch, MC_NOTIFY e -refine, na seção nova e na ordem certa.
func TestReadmesDocumentAssistantSkillAndProgress(t *testing.T) {
	needles := []string{"skills/makercycle/SKILL.md", "npx skills add operafex/makercycle", "-init-skills", ".claude/skills/makercycle/SKILL.md",
		".gemini/skills/makercycle/SKILL.md", ".agents/skills/makercycle/SKILL.md", "PROGRESS.json", "makercycle -watch", "MC_NOTIFY",
		"osascript", "notify-send", "makercycle -refine", "MC_REFINE_MODEL", "S1R", "[E1/5] PLAN"}
	for file, heads := range map[string][3]string{
		"README.md":       {"## Knowledge graph (Graphify)", "## AI assistants & live progress", "## Output layout"},
		"README.pt-BR.md": {"## Grafo de conhecimento (Graphify)", "## Assistentes de IA e progresso em tempo real", "## Estrutura gerada"},
	} {
		c := testutil.ReadRepoFile(t, file)
		for _, want := range needles {
			if !strings.Contains(c, want) {
				t.Errorf("%s deve conter %q", file, want)
			}
		}
		requireOrder(t, c, heads[0], heads[1], heads[2])
	}
}

// PW-E2E1: -init provisiona a skill nas ferramentas presentes; -init -init-skills cobre as três.
func TestE2EInitProvisionsAssistantSkill(t *testing.T) {
	bin := buildE2EBinary(t)
	proj, home := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(proj, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := testutil.ReadRepoFile(t, "skills/makercycle/SKILL.md")
	r := runE2E(t, bin, proj, home, "\n", "-init")
	if got := testutil.ReadString(t, filepath.Join(proj, ".claude", "skills", "makercycle", "SKILL.md")); got != want {
		t.Errorf(".claude/skills/makercycle/SKILL.md difere da skill oficial\n%s", r.Out)
	}
	if projectsetup.IsDir(filepath.Join(proj, ".gemini")) || projectsetup.IsDir(filepath.Join(proj, ".agents")) {
		t.Error("sem -init-skills, só as ferramentas presentes recebem a skill")
	}
	r = runE2E(t, bin, proj, home, "\n", "-init", "-init-skills")
	for _, tool := range []string{".gemini", ".agents"} {
		if got := testutil.ReadString(t, filepath.Join(proj, tool, "skills", "makercycle", "SKILL.md")); got != want {
			t.Errorf("%s: skill não provisionada com -init-skills\n%s", tool, r.Out)
		}
	}
}

// PW-E2E2: -init-skills sem -init falha com mensagem clara (antes de exigir chave de API).
func TestE2EInitSkillsRequiresInit(t *testing.T) {
	bin := buildE2EBinary(t)
	r := runE2E(t, bin, t.TempDir(), t.TempDir(), "", "-init-skills")
	if r.Code != 1 || !strings.Contains(r.Out, "-init-skills") || strings.Contains(r.Out, "flag provided but not defined") {
		t.Errorf("código %d; want 1 com mensagem própria citando -init-skills (flag definida)\n%s", r.Code, r.Out)
	}
	if strings.Contains(strings.ToLower(r.Out), "api_key") || strings.Contains(r.Out, "ANTHROPIC_API_KEY") {
		t.Errorf("a validação de -init-skills deve ocorrer antes da exigência de chave de API\n%s", r.Out)
	}
}

// PW-E2E3: -watch lê o PROGRESS.json sem chave de API e sai com 0 (done) ou 1 (error).
func TestE2EWatchReadsProgress(t *testing.T) {
	bin := buildE2EBinary(t)
	for status, code := range map[string]int{cycle.ProgressDone: 0, cycle.ProgressError: 1} {
		proj := t.TempDir()
		st := sampleProgress(status)
		st.Stage, st.StageLabel, st.Outcome = "S5", "E5 GATE", "APPROVE_MERGE"
		b, _ := json.Marshal(st)
		testutil.WriteTestFile(t, filepath.Join(proj, ".makercycle", "state", "PROGRESS.json"), string(b))
		r := runE2E(t, bin, proj, t.TempDir(), "", "-watch")
		if r.Code != code || !strings.Contains(r.Out, "E5 GATE") || !strings.Contains(r.Out, status) {
			t.Errorf("%s: código %d (want %d)\n%s", status, r.Code, code, r.Out)
		}
		if strings.Contains(r.Out, "\x1b") {
			t.Errorf("%s: sem TTY o -watch não usa ANSI", status)
		}
	}
}
