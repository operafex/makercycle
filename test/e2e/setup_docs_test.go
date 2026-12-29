package e2e

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// SD6-H1: a tabela "Documentação a adaptar" do PRD 6 — cada arquivo traz as flags, chaves e marcadores novos,
// nos dois idiomas. Só termos que o usuário digita ou vê na tela; a redação é livre.
func TestDocsCoverGuidedSetup(t *testing.T) {
	readme := []string{"-save-global-keys", "-force", "-yes", "[S/n/e]", "-stack", "-db", "git init", "PROJECT_CONTEXT.md",
		"makercycle:context=inicial", "makercycle -init -yes -stack go -db sqlite", "MC_ISOLATE_WORKTREE", "MC_STACK_ALTERNATIVES",
		"pyproject.toml", "Cargo.toml", "pom.xml", "build.gradle", "*.csproj", "pnpm", "Gemfile"}
	want := map[string][]string{
		"README.md":       readme,
		"README.pt-BR.md": readme,
		"docs/guides/%s/01-configuration.md": {"-save-global-keys", "~/.makercycle/config/secrets.env", "MC_ISOLATE_WORKTREE", "MC_GRAPH_ENABLED", "MC_KNOWLEDGE_GRAPH_ENABLED",
			"MC_WORKTREE_APPLY_ON_APPROVE", "MC_FORBIDDEN_PATHS", "-graph=false", "-worktree=false", "project_metrics.go"},
		"docs/guides/%s/02-impact-and-knowledge.md":    {"makercycle -setup"},
		"docs/guides/%s/03-assistants-and-worktree.md": {"makercycle -setup", "MC_WORKTREE_APPLY_ON_APPROVE", "-knowledge-graph"},
		"docs/guides/%s/04-reference.md":               {"-save-global-keys", "-yes", "-stack", "-db"},
		"skills/makercycle/SKILL.md": {"-yes", "makercycle -init -yes -stack", "-db", "-save-global-keys", "-graph=false",
			"Criar a estrutura inicial"},
	}
	for pattern, needles := range want {
		files := []string{pattern}
		if strings.Contains(pattern, "%s") {
			files = []string{strings.Replace(pattern, "%s", "en", 1), strings.Replace(pattern, "%s", "pt-BR", 1)}
		}
		for _, f := range files {
			c := testutil.ReadRepoFile(t, f)
			for _, n := range needles {
				if !strings.Contains(c, n) {
					t.Errorf("%s deve citar %q", f, n)
				}
			}
			if strings.Contains(c, "[GRAFOS]") {
				t.Errorf("%s ainda descreve a pergunta antiga dos grafos", f)
			}
		}
	}
}

// SD6-H2: a seção das opções de execução existe nos dois guias, com título próprio.
func TestGuidesHaveExecutionOptionsSection(t *testing.T) {
	for f, heads := range map[string][]string{
		"docs/guides/en/01-configuration.md":    {"## Execution options", "### Global keys"},
		"docs/guides/pt-BR/01-configuration.md": {"## Opções de execução", "### Chaves globais"},
	} {
		c := testutil.ReadRepoFile(t, f)
		for _, h := range heads {
			if !strings.Contains(c, h+"\n") {
				t.Errorf("%s sem a seção %q", f, h)
			}
		}
	}
}
