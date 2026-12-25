package knowledge

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/planning"
)

// AB-H1: nomes de braço aceitos e rejeitados.
func TestValidateExperimentArm(t *testing.T) {
	for _, ok := range []string{"A-high-sem-grafo", "B-high-codegraph", "C_graphify.v1", "a"} {
		if err := validateExperimentArm(ok); err != nil {
			t.Errorf("validateExperimentArm(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-A", "../B", "A/B", "A B", strings.Repeat("x", 65)} {
		if err := validateExperimentArm(bad); err == nil {
			t.Errorf("validateExperimentArm(%q) deveria falhar", bad)
		}
	}
}

// AB-H3: lista de arquivos gabarito.
func TestParseExpectedFiles(t *testing.T) {
	got := parseExpectedFiles(" app/models/issue.rb, ./lib/a.rb ,,app/models/issue.rb ")
	if want := []string{"app/models/issue.rb", "lib/a.rb"}; !reflect.DeepEqual(got, want) {
		t.Errorf("parseExpectedFiles = %q; want %q", got, want)
	}
	if got := parseExpectedFiles(""); len(got) != 0 {
		t.Errorf("vazio: %q", got)
	}
}

// AB-H5: caminho dentro/fora do repositório (irmão com prefixo de nome não conta como dentro).
func TestIsPathInside(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	cases := map[string]bool{
		root:                          true,
		filepath.Join(root, "a", "b"): true,
		filepath.Join(filepath.Dir(root), "repo2"): false,
		filepath.Dir(root):                         false,
	}
	for p, want := range cases {
		if got := IsPathInside(p, root); got != want {
			t.Errorf("isPathInside(%q) = %v; want %v", p, got, want)
		}
	}
}

// AB-H6/AB-E2: recall e precisão do IMPACT.md contra o gabarito.
func TestScoreImpact(t *testing.T) {
	s := scoreImpact([]string{"a.rb", "./b.rb", "x.rb", "y.rb"}, []string{"a.rb", "b.rb", "c.rb", "d.rb", "e.rb"})
	if s.Hits != 2 || !s.HasRecall || !s.HasPrecision {
		t.Fatalf("score = %+v", s)
	}
	if formatRatio(s.Recall, s.HasRecall) != "0.40" || formatRatio(s.Precision, s.HasPrecision) != "0.50" {
		t.Errorf("recall=%v precision=%v", s.Recall, s.Precision)
	}
	none := scoreImpact(nil, nil)
	if none.HasRecall || none.HasPrecision || formatRatio(none.Recall, none.HasRecall) != "" {
		t.Errorf("sem dados: %+v", none)
	}
}

// AB-H7/AB-E3: arquivos alterados fora das listas Arquivos: (ignorando .makercycle/ e docs/).
func TestCountFilesOutOfScope(t *testing.T) {
	tasks := []planning.Task{{Title: "Task 1", Files: []string{"app/a.rb"}, HasFilesList: true}, {Title: "Task 2", Files: []string{"test/a_test.rb"}, HasFilesList: true}}
	n, ok := countFilesOutOfScope([]string{"app/a.rb", "app/b.rb", "docs/demands/x.md", ".makercycle/state/PLAN.md", "test/a_test.rb", "lib/c.rb"},
		tasks, []string{".makercycle/", "docs/"})
	if !ok || n != 2 {
		t.Errorf("countFilesOutOfScope = %d, %v; want 2, true", n, ok)
	}
	if _, ok := countFilesOutOfScope([]string{"x"}, []planning.Task{{Title: "Task 1"}}, nil); ok {
		t.Error("plano sem Arquivos: (nível low) não permite medir o escopo")
	}
}
