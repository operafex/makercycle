package compare

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/cycle/cycletest"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Recusas de um COMPARE.json adulterado. Ver TEST_CASES.md: VS-*
// ---------------------------------------------------------------------------

// VS-H1 e VS-X1 (critério 6): rótulos e caminhos do estado precisam ser os da própria comparação.
func TestValidState(t *testing.T) {
	const demand = "docs/demands/2026-12-28-cache--alt-A.md"
	for name, tc := range map[string]struct {
		mut  func(*State)
		want string // trecho do erro; "" = estado válido
	}{
		"íntegro":                         {func(*State) {}, ""},
		"escolha e demanda da comparação": {func(s *State) { s.Chosen = []string{"A"}; s.Alternatives[0].Demand = demand }, ""},
		"combinação de alternativas":      {func(s *State) { s.Chosen = []string{"A", "B"}; s.Verdict.Labels = []string{"A", "B"} }, ""},
		"chosen fora das alternativas":    {func(s *State) { s.Chosen = []string{"Z"} }, `escolha "Z"`},
		"chosen com caminho":              {func(s *State) { s.Chosen = []string{"A", "../../x"} }, `escolha "../../x"`},
		"chosen com outra caixa":          {func(s *State) { s.Chosen = []string{"a"} }, `escolha "a"`},
		"veredito fora das alternativas":  {func(s *State) { s.Verdict.Labels = []string{"Z"} }, `escolha "Z"`},
		"veredito com caminho":            {func(s *State) { s.Verdict.Labels = []string{"B", "../../x"} }, `escolha "../../x"`},
		"rótulo de alternativa é caminho": {func(s *State) { s.Alternatives[0].Label = ".." }, `rótulo ".."`},
		"demanda de outra alternativa":    {func(s *State) { s.Alternatives[1].Demand = demand }, "demanda inesperada"},
		"pasta fora de docs/comparisons":  {func(s *State) { s.Dir = "docs" }, "pasta da comparação inesperada"},
		"identificador que sai da pasta":  {func(s *State) { s.CompareID, s.Dir = "..", "docs" }, "pasta da comparação inesperada"},
	} {
		t.Run(name, func(t *testing.T) {
			st := sampleState("docs/comparisons/2026-12-28-cache")
			tc.mut(&st)
			err := validState(st, "docs")
			if tc.want == "" {
				if err != nil {
					t.Errorf("estado válido recusado: %v", err)
				}
				return
			}
			if err == nil || !containsAll(err.Error(), "COMPARE.json inválido", tc.want) {
				t.Errorf("erro = %v; want %q", err, tc.want)
			}
		})
	}
}

// VS-X2: -resume com o estado adulterado falha antes de rodar qualquer ciclo. O worktree alheio, registrado no mesmo
// repositório, continua intacto. Essa recusa fica em openWorktree, não em validState.
func TestResumeRefusesTamperedState(t *testing.T) {
	for name, tc := range map[string]struct {
		mut  func(st *State, other string)
		want string
	}{
		"worktree de outra origem": {func(st *State, other string) { st.Alternatives[1].Worktree, st.Alternatives[1].Reason = other, "" }, "não foi criado para a alternativa B"},
		"chosen":                   {func(st *State, _ string) { st.Chosen = []string{"Z"} }, `escolha "Z"`},
		"veredito":                 {func(st *State, _ string) { st.Verdict.Labels = []string{"../../x"} }, `escolha "../../x"`},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, false, "")
			r.exit["B"] = exitQuota
			if o := r.start(nil); o.Code != exitQuota || r.ran() != "A,B" {
				t.Fatalf("preparo: %+v, ciclos %q", o, r.ran())
			}
			other := filepath.Join(t.TempDir(), "app-hotfix")
			cycletest.Git(t, r.repo, "worktree", "add", "-q", "--detach", other)
			testutil.WriteFiles(t, other, map[string]string{"meu.txt": "não commitado\n"})
			st := r.state()
			tc.mut(&st, other)
			if err := SaveState(r.repo, st, func(b []byte) []byte { return b }); err != nil {
				t.Fatal(err)
			}
			_, err := Resume(context.Background(), Input{}, r.deps)
			if err == nil || !strings.Contains(err.Error(), tc.want) || r.ran() != "A,B" {
				t.Errorf("erro = %v, ciclos %q; want %q sem ciclo novo", err, r.ran(), tc.want)
			}
			if _, err := os.Stat(filepath.Join(other, "meu.txt")); err != nil {
				t.Errorf("o worktree do usuário foi alterado: %v", err)
			}
		})
	}
}
