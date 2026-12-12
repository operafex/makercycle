package main

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// Task 1: configuração do grafo de conhecimento, escopo documental, parser da saída JSON,
// alvos documentais e separação de escopo do CodeGraph (knowledge_graph.go, graph.go)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: KG-*)
// Referência: docs/references/prd-3-dual-graph-architecture.md (G1, G2, G4)
// ---------------------------------------------------------------------------

// kgDocsString serializa a lista de documentos de forma estável (nil e vazio se equivalem).
func kgDocsString(docs []knowledgeDoc) string {
	parts := make([]string, 0, len(docs))
	for _, d := range docs {
		parts = append(parts, d.Path+"["+strings.Join(d.Sections, "|")+"]")
	}
	return strings.Join(parts, ";")
}

// KG-H1/KG-X1: valores aceitos de MC_KNOWLEDGE_GRAPH_ENABLED; inválido gera erro citando a chave.
func TestParseKnowledgeEnabled(t *testing.T) {
	for _, raw := range []string{"", "false", "0", "no", "off", " FALSE "} {
		if got, err := parseKnowledgeEnabled(raw); err != nil || got {
			t.Errorf("parseKnowledgeEnabled(%q) = %v, %v; want false, nil", raw, got, err)
		}
	}
	for _, raw := range []string{"true", "1", "yes", "on", " True "} {
		if got, err := parseKnowledgeEnabled(raw); err != nil || !got {
			t.Errorf("parseKnowledgeEnabled(%q) = %v, %v; want true, nil", raw, got, err)
		}
	}
	_, err := parseKnowledgeEnabled("talvez")
	if err == nil || !strings.Contains(err.Error(), "MC_KNOWLEDGE_GRAPH_ENABLED") {
		t.Errorf("valor inválido deve gerar erro citando MC_KNOWLEDGE_GRAPH_ENABLED: %v", err)
	}
}

// KG-H2: a flag -knowledge-graph, quando informada, vence o ambiente (independente de -graph).
func TestResolveKnowledgeEnabledFlagWinsOverEnv(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "MC_KNOWLEDGE_GRAPH_ENABLED" {
				return v
			}
			return ""
		}
	}
	if got, err := resolveKnowledgeEnabled(true, false, env("true")); err != nil || got {
		t.Errorf("-knowledge-graph=false explícito deve vencer o ambiente: %v, %v", got, err)
	}
	if got, err := resolveKnowledgeEnabled(true, true, env("lixo")); err != nil || !got {
		t.Errorf("flag explícita ignora valor inválido do ambiente: %v, %v", got, err)
	}
	if got, err := resolveKnowledgeEnabled(false, false, env("on")); err != nil || !got {
		t.Errorf("sem flag, vale o ambiente: %v, %v", got, err)
	}
	if _, err := resolveKnowledgeEnabled(false, false, env("lixo")); err == nil {
		t.Error("sem flag, ambiente inválido deve gerar erro")
	}
}

// KG-H3: chaves MC_KNOWLEDGE_GRAPH_* (trim), padrão de argumentos e caminhos de estado.
func TestResolveKnowledgeConfig(t *testing.T) {
	vals := map[string]string{
		"MC_KNOWLEDGE_GRAPH_BIN":       "  makercycle ",
		"MC_KNOWLEDGE_GRAPH_ARGS":      "  ",
		"MC_KNOWLEDGE_GRAPH_INDEX_CMD": " graphify update . ",
		"MC_GRAPH_BIN":                 "codegraph",
	}
	cfg := resolveKnowledgeConfig(func(k string) string { return vals[k] }, true)
	want := knowledgeConfig{Enabled: true, Bin: "makercycle", Args: "{{TARGET}}", IndexCmd: "graphify update .",
		StampPath: ".makercycle/state/KNOWLEDGE_INDEX_STAMP"}
	if cfg != want {
		t.Errorf("resolveKnowledgeConfig = %+v; want %+v", cfg, want)
	}
	vals["MC_KNOWLEDGE_GRAPH_ARGS"] = " -graphify-adapter {{TARGET}} "
	if cfg := resolveKnowledgeConfig(func(k string) string { return vals[k] }, false); cfg.Args != "-graphify-adapter {{TARGET}}" || cfg.Enabled {
		t.Errorf("args explícitos/enabled: %+v", cfg)
	}
	if knowledgeImpactPath != ".makercycle/state/KNOWLEDGE_IMPACT.md" ||
		recentFailuresPath != ".makercycle/state/RECENT_FAILURES.md" ||
		knowledgeIndexStampPath != ".makercycle/state/KNOWLEDGE_INDEX_STAMP" {
		t.Errorf("caminhos de estado: %q %q %q", knowledgeImpactPath, recentFailuresPath, knowledgeIndexStampPath)
	}
	if maxKnowledgeTargets != 5 {
		t.Errorf("maxKnowledgeTargets = %d; want 5", maxKnowledgeTargets)
	}
}

// KG-H4/KG-E1/KG-X2: escopo documental do Graphify (G1) — só os .md monitorados, nunca código ou estado interno.
func TestIsKnowledgeScopePath(t *testing.T) {
	in := []string{
		"docs/PROJECT_CONTEXT.md", "docs/references/prd-3.md", "docs/demands/2026-12-11-x.md", "docs/demands/INDEX.md",
		"README.md", "README.pt-BR.md", ".makercycle/telemetry/TELEMETRY.md", ".makercycle/state/RECENT_FAILURES.md",
	}
	out := []string{
		"", "docs/logs/a.log", "docs/references/sub/a.md", "docs/other.md", "docs/references/x.txt", "CLAUDE.md",
		".makercycle/state/PLAN.md", ".makercycle/state/KNOWLEDGE_IMPACT.md", ".makercycle/state/IMPACT.md",
		".makercycle/agents/01_PLANNER.md", ".makercycle/telemetry/runs.csv", "graph.go", "../docs/PROJECT_CONTEXT.md",
		"/docs/PROJECT_CONTEXT.md", "docs/../docs/PROJECT_CONTEXT.md", "-docs.md", "sub/README.md", "C:\\docs\\x.md",
	}
	for _, p := range in {
		if !isKnowledgeScopePath(p, "docs") {
			t.Errorf("isKnowledgeScopePath(%q) = false; want true", p)
		}
	}
	for _, p := range out {
		if isKnowledgeScopePath(p, "docs") {
			t.Errorf("isKnowledgeScopePath(%q) = true; want false", p)
		}
	}
	if !isKnowledgeScopePath("documentation/PROJECT_CONTEXT.md", "documentation") || isKnowledgeScopePath("docs/PROJECT_CONTEXT.md", "documentation") {
		t.Error("o escopo segue o <DOCS_DIR> configurado")
	}
	if !isKnowledgeScopePath("docs/references/a.md", "./docs/") {
		t.Error("<DOCS_DIR> com ./ e / final deve ser normalizado")
	}
}

// KG-H5: categorias do KNOWLEDGE_IMPACT.md (G4).
func TestKnowledgeCategoryOf(t *testing.T) {
	cases := map[string]knowledgeCategory{
		"docs/PROJECT_CONTEXT.md":              knowledgeCatDocs,
		"docs/references/prd-3.md":             knowledgeCatDocs,
		"README.pt-BR.md":                      knowledgeCatDocs,
		"docs/demands/2026-12-11-x.md":         knowledgeCatDemands,
		".makercycle/state/RECENT_FAILURES.md": knowledgeCatDemands,
		".makercycle/telemetry/TELEMETRY.md":   knowledgeCatTelemetry,
		"graph.go":                             knowledgeCatNone,
		"CLAUDE.md":                            knowledgeCatNone,
	}
	for p, want := range cases {
		if got := knowledgeCategoryOf(p, "docs"); got != want {
			t.Errorf("knowledgeCategoryOf(%q) = %v; want %v", p, got, want)
		}
	}
}

// KG-H6: formato canônico do adaptador e variantes (seções, #âncora, heading/label, mescla por caminho).
func TestParseKnowledgeOutputCanonical(t *testing.T) {
	raw := `{"documents":[
		{"path":"./docs/PROJECT_CONTEXT.md","sections":["Decisão de Arquitetura","## Telemetria",""," Decisão de Arquitetura "]},
		{"path":"docs/references/prd-3.md#Graphify"},
		{"file":"README.md","heading":"Uso"},
		{"path":"docs/PROJECT_CONTEXT.md","sections":["Riscos"]}
	]}`
	res, err := parseKnowledgeOutput([]byte(raw), "docs")
	if err != nil {
		t.Fatalf("parseKnowledgeOutput: %v", err)
	}
	want := "docs/PROJECT_CONTEXT.md[Decisão de Arquitetura|Telemetria|Riscos];docs/references/prd-3.md[Graphify];README.md[Uso]"
	if got := kgDocsString(res.Docs); got != want {
		t.Errorf("docs = %s\nwant  %s", got, want)
	}

	arr := `[{"source_file":".makercycle/telemetry/TELEMETRY.md","label":"TELEMETRY.md"},
		{"source_file":".makercycle/state/RECENT_FAILURES.md","label":"2026-12-10 15:27 — x (RETRY_EXECUTION)"}]`
	res, err = parseKnowledgeOutput([]byte(arr), "docs")
	if err != nil {
		t.Fatalf("array no topo: %v", err)
	}
	want = ".makercycle/telemetry/TELEMETRY.md[];.makercycle/state/RECENT_FAILURES.md[2026-12-10 15:27 — x (RETRY_EXECUTION)]"
	if got := kgDocsString(res.Docs); got != want {
		t.Errorf("array: %s\nwant   %s", got, want)
	}
	if res, err := parseKnowledgeOutput([]byte(`{"documents":[]}`), "docs"); err != nil || len(res.Docs) != 0 {
		t.Errorf("lista vazia é válida: %v, %v", res, err)
	}
}

// KG-X3: hardening — caminhos inseguros, fora do escopo, com crase ou "-" inicial e seções com quebra de linha são descartados.
func TestParseKnowledgeOutputFiltersUnsafeAndOutOfScope(t *testing.T) {
	raw := `{"documents":[
		{"path":"/etc/passwd.md"}, {"path":"../x.md"}, {"path":"docs/../../x.md"}, {"path":"-rf.md"},
		{"path":"docs/logs/a.log"}, {"path":"graph.go"}, {"path":"CLAUDE.md"}, {"path":".makercycle/state/PLAN.md"},
		{"path":"docs/references/sub/deep.md"}, {"path":"C:\\docs\\x.md"}, {"path":"docs/references/a` + "`" + `b.md"},
		{"path":"docs/demands/2026-x.md","sections":["ok","linha\nquebrada"]}
	]}`
	res, err := parseKnowledgeOutput([]byte(raw), "docs")
	if err != nil {
		t.Fatalf("JSON válido não é erro: %v", err)
	}
	if got := kgDocsString(res.Docs); got != "docs/demands/2026-x.md[ok]" {
		t.Errorf("só o documento seguro e no escopo sobrevive: %s", got)
	}
}

// KG-X4: saída que não é JSON estruturado é erro (o orquestrador degrada com aviso).
func TestParseKnowledgeOutputRejectsUnstructured(t *testing.T) {
	for _, raw := range []string{"NODE Telemetria [src=docs/PROJECT_CONTEXT.md loc=L6]", `"texto"`, "42", ""} {
		if _, err := parseKnowledgeOutput([]byte(raw), "docs"); err == nil {
			t.Errorf("parseKnowledgeOutput(%q) deve falhar", raw)
		}
	}
}

// KG-H7/KG-X5: alvos documentais — trechos entre crases + alvos do CodeGraph, sem "-" inicial, sem duplicatas, máx. 5.
func TestExtractKnowledgeTargets(t *testing.T) {
	task := "Ajustar `Telemetria` em `docs/references/prd-3.md`, ignorar `ab` e `--rm -rf` e repetir `Telemetria`."
	got := extractKnowledgeTargets(task, []string{"graph.go", "-x", "Telemetria", ""})
	want := []string{"Telemetria", "docs/references/prd-3.md", "graph.go"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("extractKnowledgeTargets = %q; want %q", got, want)
	}
	got = extractKnowledgeTargets("`aaa` `bbb` `ccc` `ddd` `eee` `fff` `ggg`", []string{"hhh"})
	if len(got) != 5 || got[4] != "eee" {
		t.Errorf("limite de 5 alvos: %q", got)
	}
	long := strings.Repeat("x", 81)
	got = extractKnowledgeTargets("ver `"+long+"` e `Graphify`", nil)
	if !reflect.DeepEqual(got, []string{"Graphify"}) {
		t.Errorf("trecho com mais de 80 caracteres é ignorado: %q", got)
	}
}

// KG-E2: sem crases nem alvos de código, a própria demanda (normalizada, até 160 runas) vira a consulta.
func TestExtractKnowledgeTargetsFallback(t *testing.T) {
	got := extractKnowledgeTargets("  -- melhorar   a\n telemetria  ", nil)
	if !reflect.DeepEqual(got, []string{"melhorar a telemetria"}) {
		t.Errorf("fallback = %q", got)
	}
	got = extractKnowledgeTargets(strings.Repeat("á", 300), nil)
	if len(got) != 1 || utf8.RuneCountInString(got[0]) != 160 || !utf8.ValidString(got[0]) {
		t.Errorf("fallback deve truncar em 160 runas válidas: %d", utf8.RuneCountInString(strings.Join(got, "")))
	}
	if got := extractKnowledgeTargets(" \n\t ", nil); len(got) != 0 {
		t.Errorf("demanda vazia não gera alvo: %q", got)
	}
	if got := extractKnowledgeTargets("---", nil); len(got) != 0 {
		t.Errorf("só hifens não gera alvo: %q", got)
	}
}

// KG-H8: arquivos que pertencem só à camada documental/histórica (nunca vão ao CodeGraph).
func TestIsKnowledgeOnlyPath(t *testing.T) {
	for p, want := range map[string]bool{
		"docs/a.md": true, "README.MD": true, "notes.markdown": true, "docs/logs/a.log": true, "runs.csv": true,
		"graph.go": false, "db/schema.sql": false, "app/models/issue.rb": false, "": false,
	} {
		if got := isKnowledgeOnlyPath(p); got != want {
			t.Errorf("isKnowledgeOnlyPath(%q) = %v; want %v", p, got, want)
		}
	}
}

// KG-H9 (critério de aceite 2): o CodeGraph nunca recebe .md, .log ou .csv como alvo.
func TestCodeGraphTargetsSkipKnowledgeFiles(t *testing.T) {
	all := func(string) bool { return true }
	got := extractImpactTargets("Rever `docs/references/prd-3.md`, graph.go, docs/logs/a.log e .makercycle/telemetry/runs.csv", all)
	if !reflect.DeepEqual(got, []string{"graph.go"}) {
		t.Errorf("extractImpactTargets = %q; want [graph.go]", got)
	}
	got = parseImpactTargets("- docs/a.md\n- graph.go\n- runs.csv\n- `README.md`\n- docs/logs/x.log\n")
	if !reflect.DeepEqual(got, []string{"graph.go"}) {
		t.Errorf("parseImpactTargets = %q; want [graph.go]", got)
	}
}
