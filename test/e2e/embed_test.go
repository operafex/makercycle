package e2e

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/assets"

	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 2: módulo Go e assets embutidos (go.mod, embed.go)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: EM-*)
// ---------------------------------------------------------------------------

// EM-H1: go.mod declara o módulo público.
func TestGoModModulePath(t *testing.T) {
	first := strings.SplitN(strings.TrimSpace(testutil.ReadRepoFile(t, "go.mod")), "\n", 2)[0]
	if got, want := strings.TrimSpace(first), "module github.com/operafex/makercycle"; got != want {
		t.Errorf("go.mod linha 1 = %q; want %q", got, want)
	}
}

// EM-H3: os sete contratos de agente estão embutidos, byte a byte iguais aos do repositório.
func TestEmbeddedAgentsMatchRepo(t *testing.T) {
	entries, err := fs.ReadDir(assets.AgentsFS, projectsetup.EmbeddedAgentsDir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", projectsetup.EmbeddedAgentsDir, err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	// [REGRESSÃO JUSTIFICADA] PRD 7 (R3.1): 06_COMPARATOR.md julga as alternativas.
	want := []string{"00_SCOUT.md", "01_PLANNER.md", "02_CRITIC.md", "03_MAKER.md", "04_AUDITOR.md", "05_GATEKEEPER.md", "06_COMPARATOR.md"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("agentes embutidos = %v; want %v", names, want)
	}
	for _, n := range want {
		b, err := fs.ReadFile(assets.AgentsFS, projectsetup.EmbeddedAgentsDir+"/"+n)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != testutil.ReadRepoFile(t, "internal/assets/agents/"+n) {
			t.Errorf("%s embutido difere do arquivo do repositório", n)
		}
	}
}

// EM-H5: o template models.env embutido é idêntico ao do repositório e não está vazio.
func TestEmbeddedModelsEnvMatchesRepo(t *testing.T) {
	if len(assets.ModelsEnv) == 0 {
		t.Fatal("assets.ModelsEnv vazio")
	}
	if string(assets.ModelsEnv) != testutil.ReadRepoFile(t, "internal/assets/config/models.env") {
		t.Error("assets.ModelsEnv difere de .makercycle/config/models.env")
	}
}

// EM-X1: o template embutido (distribuído publicamente no binário) não carrega chaves de provedor.
func TestEmbeddedModelsEnvHasNoProviderKeys(t *testing.T) {
	if keys := projectsetup.APIKeysInModelsEnv(string(assets.ModelsEnv)); len(keys) != 0 {
		t.Errorf("template embutido contém chaves de API com valor: %v", keys)
	}
}

// EM-H6: o template embutido declara as skills padrão (para o -init instalá-las num projeto novo).
func TestEmbeddedModelsEnvDeclaresSkills(t *testing.T) {
	var env []string
	for k, v := range projectsetup.ParseEnvContent(string(assets.ModelsEnv)) {
		env = append(env, k+"="+v)
	}
	if got := projectsetup.InitSkillsToInstall(env); len(got) == 0 {
		t.Error("template embutido deveria declarar ao menos uma MC_*_SKILL")
	}
}
