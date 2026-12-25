package main

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Tasks 8, 9 e 10: fiação em makercycle.go, project.env, contratos embutidos e READMEs
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: GW-*)
// Referência: docs/references/prd-2-makercycle-v2.1.md (L1–L9)
// ---------------------------------------------------------------------------

// GW-H3: project.env versionado declara as chaves opcionais do PRD 2 com padrões seguros.
func TestRepoProjectEnvDeclaresGraphKeys(t *testing.T) {
	content := testutil.ReadRepoFile(t, ".makercycle/config/project.env")
	env := parseEnvContent(content)
	for _, key := range []string{"MC_GRAPH_ENABLED", "MC_GRAPH_BIN", "MC_GRAPH_ARGS", "MC_GRAPH_INDEX_CMD", "MC_FORBIDDEN_PATHS"} {
		if _, ok := env[key]; !ok {
			t.Errorf("project.env deve declarar %s", key)
		}
	}
	if env["MC_GRAPH_ENABLED"] != "false" {
		t.Errorf("MC_GRAPH_ENABLED = %q; want false (opt-in)", env["MC_GRAPH_ENABLED"])
	}
	if env["MC_FORBIDDEN_PATHS"] != "" {
		t.Errorf("MC_FORBIDDEN_PATHS deve vir vazio neste repositório: %q", env["MC_FORBIDDEN_PATHS"])
	}
	if keys := apiKeysInModelsEnv(content); len(keys) != 0 {
		t.Errorf("project.env não pode conter chaves: %v", keys)
	}
}

// GW-H4: contratos embutidos conhecem IMPACT.md (L6) e MC_FORBIDDEN_PATHS (L7), sem veredito inexistente.
func TestAgentContractsDocumentImpactAndForbiddenPaths(t *testing.T) {
	wants := map[string][]string{
		"01_PLANNER.md":    {"IMPACT.md", "MC_FORBIDDEN_PATHS", "Arquivos:", "## Impacto de Regressão"},
		"02_CRITIC.md":     {"IMPACT.md", "MC_FORBIDDEN_PATHS", "SPEC_STATUS: REVISION_REQUIRED", "dependente"},
		"03_MAKER.md":      {"MC_FORBIDDEN_PATHS"},
		"04_AUDITOR.md":    {"MC_FORBIDDEN_PATHS", "git diff --name-only", "SEC_STATUS: VULNERABILITY_FOUND"},
		"05_GATEKEEPER.md": {"MC_FORBIDDEN_PATHS", "git diff --name-only", "DECISION: RETRY_EXECUTION", "FORBIDDEN_PATHS_TOUCHED"},
	}
	for name, needles := range wants {
		c := embeddedAgent(t, name)
		for _, want := range needles {
			if !strings.Contains(c, want) {
				t.Errorf("%s deve conter %q", name, want)
			}
		}
		if strings.Contains(c, "REJECT_RETRY") {
			t.Errorf("%s não pode usar REJECT_RETRY: o Go só roteia DECISION: RETRY_EXECUTION", name)
		}
	}
}

// GW-H5: READMEs EN/PT documentam o PRD 2 numa seção própria, entre o esforço e o layout de saída.
func TestReadmesDocumentImpactGraph(t *testing.T) {
	needles := []string{"-graph", "MC_GRAPH_ENABLED", "MC_GRAPH_BIN", "MC_GRAPH_ARGS", "{{TARGET}}", "MC_GRAPH_INDEX_CMD",
		"IMPACT.md", "MC_FORBIDDEN_PATHS", "-ab-dir", "-ab-arm", "-ab-expected", "MANIFEST.json", "SCORES.csv", "RELATORIO.md",
		"~/.makercycle/experiments/", "php -l"}
	for file, heads := range map[string][3]string{
		"README.md":       {"## Planning effort (MC_PLAN_EFFORT)", "## Impact graph & legacy protection", "## Output layout"},
		"README.pt-BR.md": {"## Esforço do planejamento (MC_PLAN_EFFORT)", "## Grafo de impacto e proteção de legado", "## Estrutura gerada"},
	} {
		c := testutil.ReadRepoFile(t, file)
		for _, want := range needles {
			if !strings.Contains(c, want) {
				t.Errorf("%s deve conter %q", file, want)
			}
		}
		i0, i1, i2 := strings.Index(c, heads[0]), strings.Index(c, heads[1]), strings.Index(c, heads[2])
		if i0 < 0 || i1 < 0 || i2 < 0 || !(i0 < i1 && i1 < i2) {
			t.Errorf("%s: %q deve ficar entre %q e %q (%d, %d, %d)", file, heads[1], heads[0], heads[2], i0, i1, i2)
		}
	}
}
