package setupflow

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/projectsetup"
)

// WR-H1: sem banco e sem projeto novo, o prompt do SCOUT é exatamente o legado.
func TestBuildScoutPromptForLegacyWhenNothingToAdd(t *testing.T) {
	if got, want := buildScoutPromptFor("wiki", "wiki", "Go", "", false), buildScoutPrompt("wiki", "wiki", "Go"); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// WR-H2: com banco definido, o SCOUT recebe MC_DATABASE.
func TestBuildScoutPromptForInjectsDatabase(t *testing.T) {
	base := buildScoutPrompt("", "docs", "Go")
	if got, want := buildScoutPromptFor("", "docs", "Go", "SQLite", false), projectsetup.WithDatabaseContext(base, "SQLite"); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// WR-H3: em projeto novo, o SCOUT é instruído a gerar PROJECT_CONTEXT.md inicial com stack e banco, sem falhar por diretório vazio.
func TestBuildScoutPromptForGreenfield(t *testing.T) {
	base := projectsetup.WithDatabaseContext(buildScoutPrompt("", "docs", "Rust"), "PostgreSQL")
	got := buildScoutPromptFor("", "docs", "Rust", "PostgreSQL", true)
	if !strings.HasPrefix(got, base) {
		t.Fatalf("o prompt de projeto novo deve estender o prompt com banco:\n%q", got)
	}
	for _, s := range []string{"Projeto novo", "Não falhe por diretório vazio", "docs/PROJECT_CONTEXT.md", "'Rust'", "'PostgreSQL'"} {
		if !strings.Contains(got, s) {
			t.Errorf("prompt de projeto novo sem %q:\n%s", s, got)
		}
	}
}

// WR-E1: projeto novo sem stack nem banco escolhidos usa "(a definir)".
func TestBuildScoutPromptForGreenfieldUndefined(t *testing.T) {
	got := buildScoutPromptFor("", "docs", "", "", true)
	if strings.Count(got, "'(a definir)'") != 2 {
		t.Errorf("stack e banco indefinidos devem aparecer como '(a definir)':\n%s", got)
	}
	if strings.Contains(got, "MC_DATABASE): ") {
		t.Errorf("sem banco não há linha de MC_DATABASE:\n%s", got)
	}
}
