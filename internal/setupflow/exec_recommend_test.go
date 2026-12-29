package setupflow

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R2.2 e R2.3 — regras puras da proposta (EP-*)
// ---------------------------------------------------------------------------

var (
	epGitOK = GitStatus{Available: true, Repo: true, HasHead: true}
	epLarge = ProjectMetrics{Files: 1240, Lines: 186000, LongFiles: 14, LargestFile: "app/a.go", LargestLines: 3000}
	epSmall = ProjectMetrics{Files: 30, Lines: 900}
)

func epHas(bins ...string) func(string) bool {
	return func(b string) bool {
		for _, x := range bins {
			if x == b {
				return true
			}
		}
		return false
	}
}

func epOption(t *testing.T, opts []ExecOption, key string) ExecOption {
	t.Helper()
	for _, o := range opts {
		if o.Key == key {
			return o
		}
	}
	t.Fatalf("opção %s ausente: %+v", key, opts)
	return ExecOption{}
}

func epValues(opts []ExecOption) string {
	var v []string
	for _, o := range opts {
		v = append(v, o.Value)
	}
	return strings.Join(v, ",")
}

// EP-H1: tabela do critério 8. Ordem: worktree, aplicar, CodeGraph, Graphify, proibidos.
func TestProposeExecOptions(t *testing.T) {
	long := ProjectMetrics{Files: 40, Lines: 15000, LongFiles: 6, LargestFile: "catalog/product.php", LargestLines: 5420}
	cases := []struct {
		name    string
		in      ExecInputs
		values  string
		reasons map[string]string // chave -> trecho do motivo
	}{
		{"a) grande, npm sem uv/pipx/pip", ExecInputs{Metrics: epLarge, Git: epGitOK, HasBinary: epHas("npm"), ForbiddenDirs: []string{"vendor/", "build/"}},
			"true,true,true,false,vendor/,build/", map[string]string{"MC_KNOWLEDGE_GRAPH_ENABLED": "falta uv, pipx ou pip", "MC_GRAPH_ENABLED": "npm install -g @colbymchenry/codegraph"}},
		{"b) pequeno", ExecInputs{Metrics: epSmall, Git: epGitOK, HasBinary: epHas("npm", "uv")},
			"false,false,false,false,", map[string]string{"MC_ISOLATE_WORKTREE": "use -worktree numa tarefa", "MC_WORKTREE_APPLY_ON_APPROVE": "worktree", "MC_GRAPH_ENABLED": "projeto pequeno", "MC_KNOWLEDGE_GRAPH_ENABLED": "projeto pequeno"}},
		{"c) sem git e grande", ExecInputs{Metrics: epLarge, Git: GitStatus{Available: true}, HasBinary: epHas("codegraph", "pipx")},
			"false,false,true,true,", map[string]string{"MC_ISOLATE_WORKTREE": "sem repositório git", "MC_KNOWLEDGE_GRAPH_ENABLED": "pipx install graphify"}},
		{"c2) repositório sem commit", ExecInputs{Metrics: epLarge, Git: GitStatus{Available: true, Repo: true}, HasBinary: epHas()},
			"false,false,false,false,", map[string]string{"MC_ISOLATE_WORKTREE": "nenhum commit", "MC_GRAPH_ENABLED": "falta npm"}},
		{"f) poucos arquivos longos", ExecInputs{Metrics: long, Git: epGitOK, HasBinary: epHas("npm", "pip")},
			"true,true,true,true,", map[string]string{"MC_GRAPH_ENABLED": "poucos arquivos (40), mas 6 passam de 1.000 linhas (maior: catalog/product.php, 5.420)"}},
		{"g) grande por linhas", ExecInputs{Metrics: ProjectMetrics{Files: 150, Lines: 25000}, Git: epGitOK, HasBinary: epHas("codegraph", "graphify")},
			"true,true,true,true,", map[string]string{"MC_GRAPH_ENABLED": "25 mil linhas"}},
		{"h) um só arquivo longo", ExecInputs{Metrics: ProjectMetrics{Files: 150, Lines: 5000, LongFiles: 1}, Git: epGitOK, HasBinary: epHas("npm", "uv")},
			"false,false,false,false,", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := ProposeExecOptions(tc.in)
			if got := epValues(opts); got != tc.values {
				t.Errorf("valores = %q; want %q", got, tc.values)
			}
			for _, o := range opts {
				if o.Reason == "" && o.Key != "MC_FORBIDDEN_PATHS" {
					t.Errorf("%s sem motivo", o.Key)
				}
				if o.FromProject || o.FromFlag {
					t.Errorf("%s não veio do projeto nem de flag: %+v", o.Key, o)
				}
			}
			for key, want := range tc.reasons {
				o := epOption(t, opts, key)
				if text := o.Reason + " " + o.Install; !strings.Contains(text, want) {
					t.Errorf("%s: motivo %q sem %q", key, text, want)
				}
			}
		})
	}
}

// EP-E1 (critério 8e): valor atual é mantido e marcado; a flag vence os dois; `aplicar` acompanha o worktree final.
func TestProposeExecOptionsKeepsCurrentAndFlags(t *testing.T) {
	in := ExecInputs{Metrics: epLarge, Git: epGitOK, HasBinary: epHas("codegraph", "graphify"), ForbiddenDirs: []string{"vendor/"},
		Current: map[string]string{"MC_ISOLATE_WORKTREE": "false", "MC_GRAPH_ENABLED": "false", "MC_FORBIDDEN_PATHS": "legado/"}}
	opts := ProposeExecOptions(in)
	if got := epValues(opts); got != "false,false,false,true,legado/" {
		t.Errorf("valores = %q", got)
	}
	for _, key := range []string{"MC_ISOLATE_WORKTREE", "MC_GRAPH_ENABLED", "MC_FORBIDDEN_PATHS"} {
		if !epOption(t, opts, key).FromProject {
			t.Errorf("%s deve ser marcada como valor atual", key)
		}
	}
	in.Flags = map[string]bool{"MC_ISOLATE_WORKTREE": true, "MC_KNOWLEDGE_GRAPH_ENABLED": false}
	opts = ProposeExecOptions(in)
	if got := epValues(opts); got != "true,true,false,false,legado/" {
		t.Errorf("com flags: valores = %q", got)
	}
	if o := epOption(t, opts, "MC_ISOLATE_WORKTREE"); !o.FromFlag || o.FromProject {
		t.Errorf("flag deve ser marcada: %+v", o)
	}
	text := FormatExecProposal(in, opts)
	for _, s := range []string{"(atual)", "(definida por flag)"} {
		if !strings.Contains(text, s) {
			t.Errorf("proposta sem %q:\n%s", s, text)
		}
	}
}

// EP-H2 (critério 13): a tabela traz contagem, valor, motivo, consequência e os comandos de instalação.
func TestFormatExecProposal(t *testing.T) {
	in := ExecInputs{Metrics: epLarge, Git: epGitOK, HasBinary: epHas("npm"), ForbiddenDirs: []string{"vendor/", "build/"}, Current: map[string]string{"OPENAI_API_KEY": "sk-test-AAAA"}}
	text := FormatExecProposal(in, ProposeExecOptions(in))
	for _, s := range []string{
		"[EXECUÇÃO] Configuração proposta para este projeto (1.240 arquivos, 186 mil linhas, 14 passam de 1.000 linhas; repositório git):",
		"Worktree isolado", "não deixa código pela metade", "Aplicar entrega aprovada", "WORKTREE.patch",
		"CodeGraph (impacto)", "npm install -g @colbymchenry/codegraph", "usa mais tokens por demanda",
		"Graphify (conhecimento)", "falta uv, pipx ou pip", "Caminhos proibidos", "vendor/, build/",
	} {
		if !strings.Contains(text, s) {
			t.Errorf("proposta sem %q:\n%s", s, text)
		}
	}
	if strings.Contains(text, "sk-test-AAAA") {
		t.Error("a proposta nunca mostra valores de chave")
	}
}

// EP-H3 (critério 14): só pastas existentes de terceiros ou geradas; nunca migrations/ nem db/.
func TestForbiddenDirsIn(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"vendor/a": "", "build/a": "", "migrations/a": "", "db/a": "", "node_modules": "arquivo, não pasta"})
	if got := strings.Join(ForbiddenDirsIn(root), ","); got != "vendor/,build/" {
		t.Errorf("proibidos = %q; want vendor/,build/", got)
	}
	if got := ForbiddenDirsIn(t.TempDir()); len(got) != 0 {
		t.Errorf("projeto sem essas pastas: %v", got)
	}
}
