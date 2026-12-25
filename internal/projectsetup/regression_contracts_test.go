package projectsetup

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// RH-H1: o .gitignore do repositório ignora secrets.env e NÃO ignora mais project.env.
func TestRepoGitignoreVersionsProjectEnv(t *testing.T) {
	present := map[string]bool{}
	for _, line := range strings.Split(testutil.ReadRepoFile(t, ".gitignore"), "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "!") {
			continue
		}
		present[normalizeGitignoreEntry(l)] = true
	}
	if !present[".makercycle/config/secrets.env"] {
		t.Error(".gitignore deve ignorar .makercycle/config/secrets.env")
	}
	for _, banned := range []string{".makercycle/config/project.env", ".makercycle/config", ".makercycle"} {
		if present[banned] {
			t.Errorf(".gitignore não pode ignorar %q (project.env deve ser versionável)", banned)
		}
	}
}
