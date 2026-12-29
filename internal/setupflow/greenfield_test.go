package setupflow

import (
	"bufio"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle/cycletest"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R4.2 a R4.4 — git inicial, contexto sem LLM e primeiro comando (GF6-*)
// ---------------------------------------------------------------------------

const gfQuestion = "[GIT] Este diretório não é um repositório git."

// gfDir é um diretório novo já com project.env, segredos e arquivos do usuário.
func gfDir(t *testing.T, identity bool) {
	t.Helper()
	cycletest.IsolateGit(t)
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL"} {
		v := ""
		if identity && k != "EMAIL" {
			v = "t@example.com"
		}
		t.Setenv(k, v)
	}
	testutil.ChdirTemp(t)
	testutil.WriteFiles(t, ".", map[string]string{
		projectsetup.ProjectEnvPath: "MC_STACK_NAME=\"Go\"\n", projectsetup.SecretsEnvPath: "OPENAI_API_KEY=sk-test-AAAA\n",
		".makercycle/agents/01_PLANNER.md": "x\n", ".makercycle/state/PLAN.md": "x\n", "notas.txt": "do usuário\n",
	})
}

func gfRun(t *testing.T, input string) (GitSetupResult, string) {
	t.Helper()
	var out strings.Builder
	res := RunGitSetup(bufio.NewReader(strings.NewReader(input)), &out, "docs", time.Second)
	return res, out.String()
}

func gfCommitted(t *testing.T) string {
	t.Helper()
	files := strings.Fields(cycletest.Git(t, ".", "ls-tree", "-r", "--name-only", "HEAD"))
	sort.Strings(files)
	return strings.Join(files, " ")
}

// [REGRESSÃO JUSTIFICADA] PRD 7 (R4.1, R7.3): o primeiro commit leva também o .gitkeep de comparisons/.
const gfWantFiles = ".gitignore .makercycle/config/project.env docs/comparisons/.gitkeep docs/demands/.gitkeep docs/logs/.gitkeep docs/references/.gitkeep"

// GF6-H1 (critério 28): S/Enter cria o repositório e um commit com exatamente os arquivos previstos.
func TestGitSetupCreatesRepoAndCommit(t *testing.T) {
	for _, input := range []string{"\n", "S\n"} {
		gfDir(t, true)
		if st := InspectGit("."); st.Repo || st.HasHead || !st.Available {
			t.Fatalf("estado inicial = %+v", st)
		}
		res, out := gfRun(t, input)
		if !res.Initialized || !res.Committed || res.Pending != "" || !strings.Contains(out, gfQuestion) {
			t.Fatalf("res=%+v\n%s", res, out)
		}
		if got := gfCommitted(t); got != gfWantFiles {
			t.Errorf("commit = %s; want %s", got, gfWantFiles)
		}
		if n := cycletest.Git(t, ".", "rev-list", "--count", "HEAD"); n != "1" {
			t.Errorf("commits = %s; want 1", n)
		}
		if gi := testutil.ReadString(t, ".gitignore"); !strings.Contains(gi, ".makercycle/config/secrets.env") || !strings.Contains(gi, ".makercycle/state/") {
			t.Errorf(".gitignore sem as entradas do makercycle:\n%s", gi)
		}
		if st := InspectGit("."); !st.Repo || !st.HasHead || st.Nested {
			t.Errorf("depois do commit o worktree fica disponível: %+v", st)
		}
	}
}

// GF7-H1 (PRD 7, R4.1): com outro diretório de docs, o commit e o .gitignore usam esse diretório, nunca "docs" fixo.
func TestGitSetupComparisonsFollowDocsDir(t *testing.T) {
	gfDir(t, true)
	var out strings.Builder
	res := RunGitSetup(bufio.NewReader(strings.NewReader("\n")), &out, "wiki", time.Second)
	if !res.Committed {
		t.Fatalf("res=%+v\n%s", res, out.String())
	}
	if got, want := gfCommitted(t), strings.ReplaceAll(gfWantFiles, "docs/", "wiki/"); got != want {
		t.Errorf("commit = %s; want %s", got, want)
	}
	gi := testutil.ReadString(t, ".gitignore")
	if !strings.Contains(gi, "\nwiki/comparisons/*\n") || !strings.Contains(gi, "\n!wiki/comparisons/.gitkeep\n") || strings.Contains(gi, "docs/comparisons") {
		t.Errorf(".gitignore:\n%s", gi)
	}
}

// GF6-E1: repositório sem commit só recebe o commit, sem levar o que o usuário já tinha no índice.
func TestGitSetupOnlyCommitsWhenHeadIsMissing(t *testing.T) {
	gfDir(t, true)
	cycletest.Git(t, ".", "init", "-q")
	cycletest.Git(t, ".", "add", "notas.txt")
	res, out := gfRun(t, "\n")
	if res.Initialized || !res.Committed || strings.Contains(out, gfQuestion) || !strings.Contains(out, "[GIT]") {
		t.Fatalf("res=%+v\n%s", res, out)
	}
	if got := gfCommitted(t); got != gfWantFiles {
		t.Errorf("commit = %s; want %s", got, gfWantFiles)
	}
	if st := cycletest.Git(t, ".", "status", "--short", "notas.txt"); st != "A  notas.txt" {
		t.Errorf("o arquivo do usuário deve continuar só no índice: %q", st)
	}
}

// GF6-E2: com commit não há pergunta; dentro de outro repositório nada é criado e uma linha informa.
func TestGitSetupSkipsExistingAndNestedRepos(t *testing.T) {
	gfDir(t, true)
	if res, _ := gfRun(t, "\n"); !res.Committed {
		t.Fatal("preparo falhou")
	}
	if res, out := gfRun(t, ""); res != (GitSetupResult{}) || strings.Contains(out, "[S/n]") {
		t.Errorf("com commit: res=%+v\n%s", res, out)
	}
	testutil.WriteFiles(t, ".", map[string]string{"sub/leia.txt": "x\n"})
	if err := os.Chdir("sub"); err != nil {
		t.Fatal(err)
	}
	res, out := gfRun(t, "S\n")
	if res.Initialized || res.Committed || projectsetup.IsDir(".git") || strings.Contains(out, "[S/n]") || strings.Count(strings.TrimSpace(out), "\n") != 0 || !strings.Contains(out, "[GIT]") {
		t.Errorf("aninhado: res=%+v\n%s", res, out)
	}
	if !InspectGit(".").Nested {
		t.Error("InspectGit deve marcar o diretório como parte de outro repositório")
	}
}

// GF6-E3: `n` não faz nada e explica o que fica indisponível.
func TestGitSetupDeclined(t *testing.T) {
	gfDir(t, true)
	res, _ := gfRun(t, "n\n")
	if res.Initialized || res.Committed || projectsetup.IsDir(".git") {
		t.Errorf("res=%+v", res)
	}
	for _, s := range []string{"worktree", "mapa de impacto", "caminhos proibidos"} {
		if !strings.Contains(res.Pending, s) {
			t.Errorf("pendência sem %q: %q", s, res.Pending)
		}
	}
}

// GF6-X1: sem user.name/user.email não há commit; a pendência traz o comando.
func TestGitSetupWithoutIdentity(t *testing.T) {
	gfDir(t, false)
	t.Setenv("HOME", t.TempDir())
	res, out := gfRun(t, "S\n")
	if !res.Initialized || res.Committed || InspectGit(".").HasHead {
		t.Errorf("res=%+v", res)
	}
	if !strings.Contains(out, "[AVISO]") || !strings.Contains(res.Pending, "git config user.name") || !strings.Contains(res.Pending, "git config user.email") {
		t.Errorf("pendência = %q\n%s", res.Pending, out)
	}
}

// GF6-X2: project.env com chave de API (legado) nunca entra no commit; arquivo que o usuário ignora também não.
func TestGitSetupNeverCommitsKeysOrIgnoredFiles(t *testing.T) {
	names := projectsetup.SecretKeyNames()
	if len(names) < 4 {
		t.Fatalf("SecretKeyNames = %v; want as chaves de provedores e as demais", names)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			gfDir(t, true)
			const sentinel = "sk-sentinela-BBBB"
			testutil.WriteFiles(t, ".", map[string]string{projectsetup.ProjectEnvPath: name + "=" + sentinel + "\n", ".gitignore": "docs/\n"})
			res, out := gfRun(t, "S\n")
			if !res.Committed || gfCommitted(t) != ".gitignore" {
				t.Errorf("res=%+v commit=%s\n%s", res, gfCommitted(t), out)
			}
			if !strings.Contains(out, "[AVISO]") || !strings.Contains(out, name) || strings.Contains(out+res.Pending, sentinel) {
				t.Errorf("deve avisar com o nome, sem mostrar o valor:\n%s", out)
			}
		})
	}
}

// GF6-X3: git ausente do PATH é uma linha de aviso, sem pergunta.
func TestGitSetupWithoutGitBinary(t *testing.T) {
	testutil.ChdirTemp(t)
	t.Setenv("PATH", t.TempDir())
	res, out := gfRun(t, "S\n")
	if res.Initialized || res.Pending == "" || strings.Contains(out, "[S/n]") || !strings.Contains(out, "[AVISO]") {
		t.Errorf("res=%+v\n%s", res, out)
	}
}

// GF6-H2 (R4.3): o contexto inicial é determinístico, marcado e nunca sobrescreve o existente.
func TestWriteInitialContext(t *testing.T) {
	testutil.ChdirTemp(t)
	stack := core.StackConfig{Name: "Go", TestCmd: "go test -race ./...", TypeCmd: "go build ./...", LintCmd: "go vet ./..."}
	written, err := WriteInitialContext("docs", stack, "sqlite")
	if err != nil || !written {
		t.Fatalf("written=%v err=%v", written, err)
	}
	c := testutil.ReadString(t, "docs/PROJECT_CONTEXT.md")
	for _, s := range []string{"<!-- makercycle:context=inicial -->", "projeto novo, sem código", "Go", "SQLite", "go test -race ./...", "go build ./...", "go vet ./...", "docs/demands/", "docs/references/", ".makercycle/", "Convenções"} {
		if !strings.Contains(c, s) {
			t.Errorf("contexto inicial sem %q:\n%s", s, c)
		}
	}
	if !HasInitialContext("docs") {
		t.Error("o marcador deve ser reconhecido")
	}
	testutil.WriteFiles(t, ".", map[string]string{"docs/PROJECT_CONTEXT.md": "do usuário\n"})
	if written, err = WriteInitialContext("docs", stack, "sqlite"); err != nil || written || testutil.ReadString(t, "docs/PROJECT_CONTEXT.md") != "do usuário\n" {
		t.Errorf("contexto existente não pode ser sobrescrito: written=%v err=%v", written, err)
	}
	if HasInitialContext("docs") {
		t.Error("contexto sem marcador não é inicial")
	}
	if _, err = WriteInitialContext("wiki", core.StackConfig{}, ""); err != nil || strings.Count(testutil.ReadString(t, "wiki/PROJECT_CONTEXT.md"), "a definir") < 2 {
		t.Errorf("sem stack nem banco o contexto diz `a definir`: %v", err)
	}
}

// GF6-H3 (R4.4): primeiro comando pronto para copiar.
func TestFirstTaskCommand(t *testing.T) {
	cases := []struct{ stack, db, want string }{
		{"Go", "SQLite", `makercycle -task "Criar a estrutura inicial em Go com SQLite: um exemplo funcional e um teste de fumaça"`},
		{"Go", "sqlite", `makercycle -task "Criar a estrutura inicial em Go com SQLite: um exemplo funcional e um teste de fumaça"`},
		{"Python", projectsetup.DatabaseNone, `makercycle -task "Criar a estrutura inicial em Python: um exemplo funcional e um teste de fumaça"`},
		{"", "PostgreSQL", `makercycle -select-stack -task "Criar a estrutura inicial do projeto com PostgreSQL: um exemplo funcional e um teste de fumaça"`},
	}
	for _, tc := range cases {
		if got := FirstTaskCommand(tc.stack, tc.db); got != tc.want {
			t.Errorf("FirstTaskCommand(%q, %q) =\n%s\nwant\n%s", tc.stack, tc.db, got, tc.want)
		}
	}
}
