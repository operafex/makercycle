package cycle

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R2.8 — o RESUME.env guarda -graph e -knowledge-graph (RO-*)
// ---------------------------------------------------------------------------

// RO-H1: ida e volta das duas opções; uma pausa nova sempre sobrescreve a anterior.
func TestResumeStateKeepsGraphOptions(t *testing.T) {
	p := filepath.Join(t.TempDir(), "RESUME.env")
	for _, want := range []ResumeState{
		{Stage: 1, Attempt: 1, Graph: "true", KnowledgeGraph: "false"},
		{Stage: 3, Attempt: 2, Graph: "false", KnowledgeGraph: "true"},
		{Stage: 3, Attempt: 2},
	} {
		if err := WriteResumeState(p, want); err != nil {
			t.Fatal(err)
		}
		if got, err := LoadResumeState(p); err != nil || got != want {
			t.Errorf("got %+v, %v; want %+v", got, err, want)
		}
	}
	if c := testutil.ReadString(t, p); !strings.Contains(c, "MC_RESUME_GRAPH=") || !strings.Contains(c, "MC_RESUME_KNOWLEDGE_GRAPH=") {
		t.Errorf("chaves ausentes:\n%s", c)
	}
}

// RO-E1/X1: arquivo de versão anterior carrega sem opinião sobre os grafos; valor inválido é erro que cita a chave.
func TestLoadResumeStateGraphOptionsOldAndInvalid(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteFiles(t, dir, map[string]string{
		"old.env": "MC_RESUME_STAGE=\"3\"\n",
		"bad.env": "MC_RESUME_STAGE=\"3\"\nMC_RESUME_GRAPH=\"talvez\"\n",
		"bk.env":  "MC_RESUME_STAGE=\"3\"\nMC_RESUME_KNOWLEDGE_GRAPH=\"talvez\"\n",
	})
	if st, err := LoadResumeState(filepath.Join(dir, "old.env")); err != nil || st.Graph != "" || st.KnowledgeGraph != "" {
		t.Errorf("st=%+v err=%v", st, err)
	}
	for f, key := range map[string]string{"bad.env": "MC_RESUME_GRAPH", "bk.env": "MC_RESUME_KNOWLEDGE_GRAPH"} {
		if _, err := LoadResumeState(filepath.Join(dir, f)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: err=%v", f, err)
		}
	}
}

// RO-H2: precedência na retomada — flag explícita > valor salvo > ambiente/arquivo (sem opinião).
func TestResumeFlag(t *testing.T) {
	for _, tc := range []struct {
		saved              string
		flagSet, flagValue bool
		wantSet, wantValue bool
	}{
		{"true", false, false, true, true},
		{"false", false, false, true, false},
		{"", false, false, false, false},
		{"true", true, false, true, false},
		{"false", true, true, true, true},
		{"", true, true, true, true},
	} {
		if set, value := ResumeFlag(tc.saved, tc.flagSet, tc.flagValue); set != tc.wantSet || value != tc.wantValue {
			t.Errorf("ResumeFlag(%q,%v,%v) = %v,%v; want %v,%v", tc.saved, tc.flagSet, tc.flagValue, set, value, tc.wantSet, tc.wantValue)
		}
	}
}
