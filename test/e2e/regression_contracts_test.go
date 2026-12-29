package e2e

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/assets"

	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Tasks 3, 4 e 5: contratos anti-regressão, .gitignore/secrets.env do próprio repositório e READMEs.
// (o carregamento em camadas do env é testado por comportamento em cycle_env_test.go: WR-*)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: WR-*, AR-*, RH-*)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Contratos anti-regressão (.makercycle/agents/*.md, embutidos no binário)
// ---------------------------------------------------------------------------

func embeddedAgent(t *testing.T, name string) string {
	t.Helper()
	b, err := assets.AgentsFS.ReadFile(projectsetup.EmbeddedAgentsDir + "/" + name)
	if err != nil {
		t.Fatalf("lendo %s embutido: %v", name, err)
	}
	return string(b)
}

func assertContainsFold(t *testing.T, file, content string, needles ...string) {
	t.Helper()
	low := strings.ToLower(content)
	for _, n := range needles {
		if !strings.Contains(low, strings.ToLower(n)) {
			t.Errorf("%s deve conter %q", file, n)
		}
	}
}

// AR-H1: o PLANNER exige a seção "Impacto de Regressão" no PLAN.md mapeando módulos existentes afetados.
func TestPlannerContractRequiresRegressionImpact(t *testing.T) {
	c := embeddedAgent(t, "01_PLANNER.md")
	assertContainsFold(t, "01_PLANNER.md", c, "## Impacto de Regressão", "módulos existentes")
	if !strings.Contains(c, "Impacto de Regressão") {
		t.Error("01_PLANNER.md deve citar a seção com acento exato: \"Impacto de Regressão\"")
	}
}

// AR-H2: o CRITIC cobra a seção e a cobertura de testes das áreas afetadas (senão REVISION_REQUIRED).
func TestCriticContractEnforcesRegressionCoverage(t *testing.T) {
	c := embeddedAgent(t, "02_CRITIC.md")
	assertContainsFold(t, "02_CRITIC.md", c, "Impacto de Regressão", "cobertura de testes")
	i := strings.Index(c, "Impacto de Regressão")
	if i < 0 || !strings.Contains(c[i:], "SPEC_STATUS: REVISION_REQUIRED") {
		t.Error("02_CRITIC.md deve exigir SPEC_STATUS: REVISION_REQUIRED quando a seção/cobertura faltar (após a regra de Impacto de Regressão)")
	}
}

// AR-H3: AUDITOR e GATEKEEPER proíbem afrouxar, remover ou contornar testes regressivos pré-existentes.
func TestAuditorAndGatekeeperForbidRegressionBypass(t *testing.T) {
	for _, n := range []string{"04_AUDITOR.md", "05_GATEKEEPER.md"} {
		assertContainsFold(t, n, embeddedAgent(t, n),
			"PROIBIDO",
			"testes regressivos pré-existentes",
			"afrouxamento",
			"remoção",
			"bypass",
			"justificativa arquitetural",
		)
	}
}

// AR-H4: o GATEKEEPER roteia a violação para uma decisão que bloqueia o merge.
func TestGatekeeperRoutesRegressionBypassToBlockingDecision(t *testing.T) {
	c := embeddedAgent(t, "05_GATEKEEPER.md")
	i := strings.Index(strings.ToLower(c), "testes regressivos pré-existentes")
	if i < 0 {
		t.Fatal("05_GATEKEEPER.md sem a regra de testes regressivos")
	}
	if !strings.Contains(c[i:], "RETRY_EXECUTION") && !strings.Contains(c[i:], "ESCALATE_PLANNER") {
		t.Error("a regra anti-regressão do GATEKEEPER deve indicar DECISION: RETRY_EXECUTION ou ESCALATE_PLANNER")
	}
}

// AR-H5: o AUDITOR registra a violação como achado no SECURITY_REPORT (SEC_STATUS: VULNERABILITY_FOUND).
func TestAuditorRoutesRegressionBypassToFinding(t *testing.T) {
	c := embeddedAgent(t, "04_AUDITOR.md")
	i := strings.Index(strings.ToLower(c), "testes regressivos pré-existentes")
	if i < 0 || !strings.Contains(c[i:], "VULNERABILITY_FOUND") {
		t.Error("a regra anti-regressão do AUDITOR deve levar a SEC_STATUS: VULNERABILITY_FOUND")
	}
}

// AR-E1: os contratos preservam os vereditos lidos pelo Go (strings.Contains) — nada pode sumir.
func TestAgentContractsKeepVerdictLiterals(t *testing.T) {
	cases := map[string][]string{
		"01_PLANNER.md":    {"UI_SKILL: REQUIRED", "UI_SKILL: NONE", "MC_1_DONE"},
		"02_CRITIC.md":     {"SPEC_STATUS: APPROVED", "SPEC_STATUS: REVISION_REQUIRED", "UI_SKILL: REQUIRED"},
		"04_AUDITOR.md":    {"SEC_STATUS: PASS", "SEC_STATUS: VULNERABILITY_FOUND", ".makercycle/state/SECURITY_REPORT.md"},
		"05_GATEKEEPER.md": {"DECISION: APPROVE_MERGE", "DECISION: RETRY_EXECUTION", "DECISION: AMEND_TEST", "DECISION: ESCALATE_PLANNER", "ATTEMPT:"},
	}
	for n, needles := range cases {
		c := embeddedAgent(t, n)
		for _, s := range needles {
			if !strings.Contains(c, s) {
				t.Errorf("%s perdeu o literal %q", n, s)
			}
		}
	}
}

// AR-E2: o CLAUDE.md da raiz é guia de contribuição; o contrato do PLANNER é o 01_PLANNER.md embutido (TestClaudeMdIsContributorGuide, ui_skill_wiring_test.go).

// ---------------------------------------------------------------------------
// Higiene do repositório: project.env passa a ser versionável.
// ---------------------------------------------------------------------------

var (
	providerKeyLine = regexp.MustCompile(`(?m)^[#\s]*(export\s+)?(ANTHROPIC_API_KEY|OPENAI_API_KEY|GEMINI_API_KEY|MC_API_KEY|LLM_API_KEY|MC_OMNIROUTE_API_KEY|ANTHROPIC_AUTH_TOKEN)\s*=\s*["']?[^"'\s]+`)
	secretLiteral   = regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{10,}|sk-proj-[A-Za-z0-9_-]{10,}|sk-[A-Za-z0-9]{32,}|AIza[0-9A-Za-z_-]{30,}`)
)

// projectEnvSecrets descreve as chaves de API declaradas em path. Só cita nomes: nunca devolva o valor.
func projectEnvSecrets(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, m := range providerKeyLine.FindAllStringSubmatch(string(b), -1) {
		found = append(found, "declara "+m[2])
	}
	if secretLiteral.Match(b) {
		found = append(found, "contém um literal com formato de chave de API")
	}
	return found, nil
}

// [REGRESSÃO JUSTIFICADA] RH-X1: o project.env da raiz do repositório não contém chaves (nem em linhas comentadas),
// porque é versionado. Antes o caminho era relativo a test/e2e e o teste sempre pulava. Só pula se o arquivo não existe.
func TestRepoProjectEnvHasNoSecrets(t *testing.T) {
	found, err := projectEnvSecrets(filepath.Join(testutil.RepoRoot(t), projectsetup.ProjectEnvPath))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("project.env ausente neste checkout: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		t.Errorf("project.env (versionado) %s: mova para %s", f, projectsetup.SecretsEnvPath)
	}
}

// RH-X4: a verificação acima detecta de fato uma chave, sem tocar no project.env real e sem citar o valor.
func TestProjectEnvSecretsDetectsKeys(t *testing.T) {
	const value = "sk-sentinela-1234"
	cases := map[string]string{ // conteúdo → trecho esperado; "" = limpo
		"MC_STACK_NAME=\"Go\"\nMC_TEST_CMD=\"go test ./...\"\n": "",
		"OPENAI_API_KEY=\"\"\n":                                 "",
		"MC_STACK_NAME=Go\nLLM_API_KEY=" + value + "\n":         "LLM_API_KEY",
		"# LLM_API_KEY=" + value + "\n":                         "LLM_API_KEY",
		"  #export LLM_API_KEY = '" + value + "'\n":             "LLM_API_KEY",
		"OUTRA=" + "sk-ant-" + strings.Repeat("a", 12) + "\n":   "literal",
	}
	for _, name := range projectsetup.SecretKeyNames() {
		cases[name+"="+value+"\n"] = name
	}
	for content, want := range cases {
		found, err := projectEnvSecrets(testutil.WriteEnv(t, content))
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(found, "; ")
		if (want == "") != (len(found) == 0) || !strings.Contains(got, want) || strings.Contains(got, value) {
			t.Errorf("%q: achados = %q; want %q", content, got, want)
		}
	}
	if _, err := projectEnvSecrets(filepath.Join(t.TempDir(), "project.env")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("arquivo ausente: erro = %v", err)
	}
}

// RH-X2: os templates versionados/embutidos também não carregam literais de chave.
func TestVersionedConfigHasNoSecretLiterals(t *testing.T) {
	for _, f := range []string{".makercycle/config/models.env", ".makercycle/config/another_model.env"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if secretLiteral.Match(b) || providerKeyLine.Match(b) {
			t.Errorf("%s (versionado) contém chave de API", f)
		}
	}
}

// RH-H2: READMEs documentam secrets.env, a herança da home e a ordem de precedência.
func TestReadmesDocumentSecretsEnv(t *testing.T) {
	for _, file := range []string{"README.md", "README.pt-BR.md"} {
		c := testutil.ReadDocs(t, file)
		for _, s := range []string{
			".makercycle/config/secrets.env",
			"~/.makercycle/config/secrets.env",
			"project.env -> models.env -> secrets.env",
		} {
			if !strings.Contains(c, s) {
				t.Errorf("%s deve conter %q", file, s)
			}
		}
	}
}

// RH-X3: READMEs não descrevem mais project.env como ignorado pelo git nem como lugar das chaves.
func TestReadmesNoLongerIgnoreProjectEnv(t *testing.T) {
	for _, file := range []string{"README.md", "README.pt-BR.md"} {
		c := strings.ToLower(testutil.ReadDocs(t, file))
		for _, s := range []string{
			"project.env` (git-ignored",
			"project.env` (ignored by git)",
			"project.env` (ignorado pelo git",
			"project.env (git-ignored)",
			"project.env (ignorado pelo git)",
			"`.makercycle/config/project.env` to `.gitignore`",
			"`.makercycle/config/project.env` ao `.gitignore`",
			"exclusively** in `.makercycle/config/project.env`",
			"exclusivamente** em `.makercycle/config/project.env`",
		} {
			if strings.Contains(c, s) {
				t.Errorf("%s ainda contém %q (project.env agora é versionado; chaves vão para secrets.env)", file, s)
			}
		}
	}
}
