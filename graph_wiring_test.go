package main

import (
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Tasks 8, 9 e 10: fiação em makercycle.go, project.env, contratos embutidos e READMEs
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: GW-*)
// Referência: docs/references/prd-2-makercycle-v2.1.md (L1–L9)
// ---------------------------------------------------------------------------

// GW-H1: flags novas e resolução na fronteira (antes do loop PLAN <-> CHALLENGE).
func TestMainWiresGraphForbiddenAndExperiment(t *testing.T) {
	src := readRepoFile(t, "makercycle.go")
	for _, want := range []string{
		`graphFlag := flag.Bool("graph", false,`,
		`abDirFlag := flag.String("ab-dir", "",`,
		`abArmFlag := flag.String("ab-arm", "",`,
		`abExpectedFlag := flag.String("ab-expected", "",`,
		`resolveGraphEnabled(setFlags["graph"], *graphFlag, os.Getenv)`,
		"resolveGraphConfig(os.Getenv,",
		"resolveForbiddenPaths(os.Getenv)",
		"resolveExperimentConfig(*abDirFlag, *abArmFlag, *abExpectedFlag,",
		"clearImpactState(impactReportPath, impactTargetsPath)",
		"generateImpact(",
		"writeImpactReport(impactReportPath,",
		"impactAvailable(impactReportPath)",
		"impactPlannerInstruction(",
		"criticImpactInstruction(",
		`forbiddenPathsInstruction("PLANNER", forbiddenPaths)`,
		`forbiddenPathsInstruction("CRITIC", forbiddenPaths)`,
		`forbiddenPathsInstruction("MAKER", forbiddenPaths)`,
		`forbiddenPathsInstruction("AUDITOR", forbiddenPaths)`,
		`forbiddenPathsInstruction("GATEKEEPER", forbiddenPaths)`,
		"applyForbiddenPathsCheck(",
		"gitChangedFiles()",
		"experimentHook = func(",
		"finalizeExperiment(",
		`recordEventTelemetry(runID, "S1G",`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("makercycle.go deve conter %q", want)
		}
	}
	main := src[strings.Index(src, "func main() {"):]
	iEffort := strings.Index(main, "resolvePlanEffort(os.Getenv)")
	iForbidden := strings.Index(main, "resolveForbiddenPaths(os.Getenv)")
	iImpact := strings.Index(main, "generateImpact(")
	iLoop := strings.Index(main, "runSpecLoop(")
	if iEffort < 0 || iForbidden < 0 || iImpact < 0 || iLoop < 0 || !(iEffort < iImpact && iForbidden < iLoop && iImpact < iLoop) {
		t.Errorf("ordem esperada: resolvePlanEffort < generateImpact < runSpecLoop e resolveForbiddenPaths < runSpecLoop (%d, %d, %d, %d)",
			iEffort, iForbidden, iImpact, iLoop)
	}
	i4A := strings.Index(main, "checksPassed = runDeterministicChecks(stack)")
	iCheck := strings.Index(main, "applyForbiddenPathsCheck(")
	if i4A < 0 || iCheck < i4A {
		t.Error("a checagem de caminhos proibidos roda na Etapa 4A, depois de runDeterministicChecks")
	}
}

// GW-H2: recordRunTelemetryPlan dispara o gancho do experimento em todos os desfechos.
func TestRecordRunTelemetryPlanCallsExperimentHook(t *testing.T) {
	src := readRepoFile(t, "makercycle.go")
	i := strings.Index(src, "func recordRunTelemetryPlan(")
	if i < 0 {
		t.Fatal("recordRunTelemetryPlan ausente")
	}
	body := src[i:]
	if end := strings.Index(body, "\n}\n"); end > 0 {
		body = body[:end]
	}
	if !strings.Contains(body, "experimentHook != nil") || !strings.Contains(body, "experimentHook(status, tokens, plan)") {
		t.Error("recordRunTelemetryPlan deve chamar experimentHook(status, tokens, plan) quando definido")
	}
}

// GW-H3: project.env versionado declara as chaves opcionais do PRD 2 com padrões seguros.
func TestRepoProjectEnvDeclaresGraphKeys(t *testing.T) {
	content := readRepoFile(t, ".makercycle/config/project.env")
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
		c := readRepoFile(t, file)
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
