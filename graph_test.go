package main

import (
	"reflect"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Task 1: ativação opt-in, binário externo e parser da saída do grafo (graph.go)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: GR-*)
// Referência: docs/references/prd-2-makercycle-v2.1.md (L1, L2, L4)
// ---------------------------------------------------------------------------

// GR-H1/GR-E1/GR-X1: MC_GRAPH_ENABLED aceita formas booleanas usuais; vazio vale false; lixo é erro.
func TestParseGraphEnabled(t *testing.T) {
	cases := map[string]bool{
		"": false, "false": false, "FALSE": false, "0": false, "no": false, "off": false, "  false  ": false,
		"true": true, "True": true, "1": true, "yes": true, "on": true, " TRUE ": true,
	}
	for raw, want := range cases {
		got, err := parseGraphEnabled(raw)
		if err != nil {
			t.Errorf("parseGraphEnabled(%q) erro inesperado: %v", raw, err)
			continue
		}
		if got != want {
			t.Errorf("parseGraphEnabled(%q) = %v; want %v", raw, got, want)
		}
	}
	for _, raw := range []string{"talvez", "2", "enabled", "truee"} {
		if _, err := parseGraphEnabled(raw); err == nil {
			t.Errorf("parseGraphEnabled(%q) deveria falhar", raw)
		} else if !strings.Contains(err.Error(), "MC_GRAPH_ENABLED") {
			t.Errorf("erro deve citar MC_GRAPH_ENABLED: %v", err)
		}
	}
}

// GR-H2/GR-E2: a flag -graph, quando informada, prevalece sobre MC_GRAPH_ENABLED (mesmo inválido).
func TestResolveGraphEnabledFlagWinsOverEnv(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "MC_GRAPH_ENABLED" {
				return v
			}
			return ""
		}
	}
	if got, err := resolveGraphEnabled(true, true, env("false")); err != nil || !got {
		t.Errorf("-graph=true deve ativar: got %v, %v", got, err)
	}
	if got, err := resolveGraphEnabled(true, false, env("true")); err != nil || got {
		t.Errorf("-graph=false explícito deve desativar: got %v, %v", got, err)
	}
	if got, err := resolveGraphEnabled(true, true, env("lixo")); err != nil || !got {
		t.Errorf("flag explícita ignora env inválido: got %v, %v", got, err)
	}
	if got, err := resolveGraphEnabled(false, false, env("true")); err != nil || !got {
		t.Errorf("sem flag, MC_GRAPH_ENABLED=true ativa: got %v, %v", got, err)
	}
	if got, err := resolveGraphEnabled(false, false, env("")); err != nil || got {
		t.Errorf("sem flag e sem env, fica desligado: got %v, %v", got, err)
	}
	if _, err := resolveGraphEnabled(false, false, env("lixo")); err == nil {
		t.Error("sem flag, MC_GRAPH_ENABLED inválido deve falhar")
	}
}

// GR-H3/GR-E3: resolveGraphConfig lê as chaves MC_GRAPH_* e aplica o padrão de MC_GRAPH_ARGS.
func TestResolveGraphConfig(t *testing.T) {
	env := map[string]string{
		"MC_GRAPH_BIN":       "  codegraph ",
		"MC_GRAPH_ARGS":      " callers --format json {{TARGET}} ",
		"MC_GRAPH_INDEX_CMD": " codegraph index . ",
	}
	cfg := resolveGraphConfig(func(k string) string { return env[k] }, true)
	want := graphConfig{
		Enabled:   true,
		Bin:       "codegraph",
		Args:      "callers --format json {{TARGET}}",
		IndexCmd:  "codegraph index .",
		StampPath: graphIndexStampPath,
	}
	if cfg != want {
		t.Errorf("resolveGraphConfig = %+v; want %+v", cfg, want)
	}

	empty := resolveGraphConfig(func(string) string { return "" }, false)
	if empty.Enabled || empty.Bin != "" || empty.IndexCmd != "" {
		t.Errorf("sem env: %+v", empty)
	}
	if empty.Args != defaultGraphArgs || defaultGraphArgs != "impact --json {{TARGET}}" {
		t.Errorf("Args padrão = %q (defaultGraphArgs=%q); want impact --json {{TARGET}}", empty.Args, defaultGraphArgs)
	}
	if graphIndexStampPath != ".makercycle/state/GRAPH_INDEX_HEAD" {
		t.Errorf("graphIndexStampPath = %q", graphIndexStampPath)
	}
	if impactReportPath != ".makercycle/state/IMPACT.md" || impactTargetsPath != ".makercycle/state/IMPACT_TARGETS.md" {
		t.Errorf("caminhos do impacto: %q, %q", impactReportPath, impactTargetsPath)
	}
	if minImpactTargets != 2 || maxImpactTargets != 5 {
		t.Errorf("limites de alvos = %d..%d; want 2..5", minImpactTargets, maxImpactTargets)
	}
}

// GR-H4/GR-E4: o alvo substitui {{TARGET}} sem quebrar em espaços; sem placeholder, vai no fim.
func TestGraphQueryArgs(t *testing.T) {
	cases := []struct {
		tmpl, target string
		want         []string
	}{
		{"impact --json {{TARGET}}", "app/models/issue.rb", []string{"impact", "--json", "app/models/issue.rb"}},
		{"callers --symbol={{TARGET}} --json", "Issue#visible?", []string{"callers", "--symbol=Issue#visible?", "--json"}},
		{"affected --json", "lib/x.rb", []string{"affected", "--json", "lib/x.rb"}},
		{"impact {{TARGET}}", "dir com espaço/a.php", []string{"impact", "dir com espaço/a.php"}},
		{"", "a.go", []string{"a.go"}},
	}
	for _, c := range cases {
		if got := graphQueryArgs(c.tmpl, c.target); !reflect.DeepEqual(got, c.want) {
			t.Errorf("graphQueryArgs(%q, %q) = %q; want %q", c.tmpl, c.target, got, c.want)
		}
	}
}

// GR-H5: classificação de caminhos de teste (Go, Ruby, PHP, JS e pastas de teste).
func TestIsTestFilePath(t *testing.T) {
	yes := []string{"plan_scope_test.go", "test/unit/issue_test.rb", "spec/models/issue_spec.rb",
		"tests/Unit/CartTest.php", "src/a.test.ts", "src/b.spec.js", "web/__tests__/x.js", "test/fixtures/data.yml"}
	no := []string{"app/models/issue.rb", "plan_scope.go", "upload/catalog/controller/product.php", "contest.go", "latest/x.rb"}
	for _, p := range yes {
		if !isTestFilePath(p) {
			t.Errorf("isTestFilePath(%q) = false; want true", p)
		}
	}
	for _, p := range no {
		if isTestFilePath(p) {
			t.Errorf("isTestFilePath(%q) = true; want false", p)
		}
	}
}

// GR-H6: JSON aninhado com chaves reconhecidas, itens string e objeto, testes reclassificados.
func TestParseGraphOutputCategorizes(t *testing.T) {
	raw := []byte(`{
	  "target": "app/models/issue.rb",
	  "files": ["app/models/issue.rb"],
	  "callers": [{"file": "app/controllers/issues_controller.rb", "symbol": "IssuesController#show", "line": 10},
	              {"path": "./lib/redmine/helpers.rb:42"}],
	  "dependents": {"direct": ["app/models/journal.rb"], "transitive": [{"filePath": "app/models/project.rb"}]},
	  "affected": ["test/unit/issue_test.rb", "app/models/journal.rb"],
	  "tests": [{"file_path": "test/functional/issues_controller_test.rb"}],
	  "stats": {"count": 7, "name": "ignorado"}
	}`)
	got, err := parseGraphOutput(raw)
	if err != nil {
		t.Fatalf("parseGraphOutput: %v", err)
	}
	if want := []string{"app/models/issue.rb"}; !reflect.DeepEqual(got.Files, want) {
		t.Errorf("Files = %q; want %q", got.Files, want)
	}
	if want := []string{"app/controllers/issues_controller.rb", "lib/redmine/helpers.rb"}; !reflect.DeepEqual(got.Callers, want) {
		t.Errorf("Callers = %q; want %q", got.Callers, want)
	}
	if want := []string{"app/models/journal.rb", "app/models/project.rb"}; !reflect.DeepEqual(got.Dependents, want) {
		t.Errorf("Dependents = %q; want %q (sem duplicatas, testes fora)", got.Dependents, want)
	}
	if want := []string{"test/functional/issues_controller_test.rb", "test/unit/issue_test.rb"}; !reflect.DeepEqual(got.Tests, want) {
		t.Errorf("Tests = %q; want %q", got.Tests, want)
	}
}

// GR-E5: array no topo, chaves em caixa/hífen variados e objeto vazio são aceitos.
func TestParseGraphOutputTopLevelArrayAndKeyVariants(t *testing.T) {
	got, err := parseGraphOutput([]byte(`[{"Called-By": ["a.php"]}, {"IMPACTED": ["b.php"], "Test_Files": ["tests/BTest.php"]}]`))
	if err != nil {
		t.Fatalf("parseGraphOutput: %v", err)
	}
	if !reflect.DeepEqual(got.Callers, []string{"a.php"}) || !reflect.DeepEqual(got.Dependents, []string{"b.php"}) ||
		!reflect.DeepEqual(got.Tests, []string{"tests/BTest.php"}) {
		t.Errorf("resultado = %+v", got)
	}
	empty, err := parseGraphOutput([]byte(`{}`))
	if err != nil {
		t.Fatalf("objeto vazio deve ser válido: %v", err)
	}
	if len(empty.Callers)+len(empty.Dependents)+len(empty.Tests)+len(empty.Files) != 0 {
		t.Errorf("objeto vazio deve gerar resultado vazio: %+v", empty)
	}
}

// GR-X2: saída vazia, texto livre ou JSON escalar não é saída estruturada.
func TestParseGraphOutputRejectsUnstructured(t *testing.T) {
	for _, raw := range []string{"", "   ", "Indexing... done", `"string"`, `42`, `{"callers": [`} {
		if _, err := parseGraphOutput([]byte(raw)); err == nil {
			t.Errorf("parseGraphOutput(%q) deveria falhar", raw)
		}
	}
}

// GR-H7: alvos determinísticos: caminhos existentes e símbolos entre crases, em ordem e sem duplicatas.
func TestExtractImpactTargets(t *testing.T) {
	exists := func(p string) bool {
		return map[string]bool{"app/models/issue.rb": true, "plan_scope.go": true, "lib/redmine/helpers.rb": true}[p]
	}
	text := "Corrigir `Issue#visible?` em app/models/issue.rb, revisar `./plan_scope.go` e (lib/redmine/helpers.rb). " +
		"Ignorar app/nao_existe.rb e `naoexiste.rb`; repetir app/models/issue.rb."
	got := extractImpactTargets(text, exists)
	want := []string{"Issue#visible?", "plan_scope.go", "app/models/issue.rb", "lib/redmine/helpers.rb"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("extractImpactTargets = %q; want %q", got, want)
	}
}

// GR-E6: no máximo 5 alvos; texto sem caminhos/símbolos devolve vazio; símbolos curtos são ignorados.
func TestExtractImpactTargetsLimitsAndEmpty(t *testing.T) {
	all := func(string) bool { return true }
	got := extractImpactTargets("a/1.go a/2.go a/3.go a/4.go a/5.go a/6.go", all)
	if len(got) != 5 || got[4] != "a/5.go" {
		t.Errorf("limite de 5 alvos: %q", got)
	}
	if got := extractImpactTargets("melhorar a performance da listagem de tarefas `ab`", all); len(got) != 0 {
		t.Errorf("sem caminhos/símbolos válidos: %q", got)
	}
}

// GR-H8/GR-E7: arquivo de alvos do passo inicial do PLANNER (bullets, crases, comentários, limite).
func TestParseImpactTargets(t *testing.T) {
	content := "# Alvos\n<!-- comentário -->\n\n- `app/models/issue.rb` — modelo principal\n* Issue#visible?\n1. ./lib/a.rb\n+ app/models/issue.rb\nb.rb\nc.rb\nd.rb\n"
	got := parseImpactTargets(content)
	want := []string{"app/models/issue.rb", "Issue#visible?", "lib/a.rb", "b.rb", "c.rb"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseImpactTargets = %q; want %q", got, want)
	}
	if got := parseImpactTargets(""); len(got) != 0 {
		t.Errorf("conteúdo vazio: %q", got)
	}
}

// GR-H9: prompt do passo inicial (leve) do PLANNER que grava IMPACT_TARGETS.md.
func TestBuildImpactTargetsPrompt(t *testing.T) {
	p := buildImpactTargetsPrompt("Corrigir filtro de tarefas", "docs")
	for _, want := range []string{"Corrigir filtro de tarefas", ".makercycle/state/IMPACT_TARGETS.md", "2 a 5", "docs/PROJECT_CONTEXT.md", "um por linha"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt deve conter %q: %s", want, p)
		}
	}
	if strings.Contains(p, "01_PLANNER.md") {
		t.Error("o passo inicial não deve carregar o contrato completo do PLANNER (economia de tokens)")
	}
}
