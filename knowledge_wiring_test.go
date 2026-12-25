package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Tasks 8 a 11: fiação em makercycle.go, project.env/.graphifyignore/.gitignore, contratos e READMEs
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: KW-*)
// Referência: docs/references/prd-3-dual-graph-architecture.md (G2, G4, G5, G6; critérios 1 a 5)
// ---------------------------------------------------------------------------

// KW-H2 (G2): project.env versionado declara as chaves do Graphify, opt-in e sem segredos.
func TestRepoProjectEnvDeclaresKnowledgeGraphKeys(t *testing.T) {
	content := testutil.ReadRepoFile(t, ".makercycle/config/project.env")
	env := parseEnvContent(content)
	for _, key := range []string{"MC_KNOWLEDGE_GRAPH_ENABLED", "MC_KNOWLEDGE_GRAPH_BIN", "MC_KNOWLEDGE_GRAPH_ARGS", "MC_KNOWLEDGE_GRAPH_INDEX_CMD"} {
		if _, ok := env[key]; !ok {
			t.Errorf("project.env deve declarar %s", key)
		}
	}
	if env["MC_KNOWLEDGE_GRAPH_ENABLED"] != "false" {
		t.Errorf("MC_KNOWLEDGE_GRAPH_ENABLED = %q; want false (opt-in)", env["MC_KNOWLEDGE_GRAPH_ENABLED"])
	}
	if keys := apiKeysInModelsEnv(content); len(keys) != 0 {
		t.Errorf("project.env não pode conter chaves: %v", keys)
	}
}

func kgNonCommentLines(content string) []string {
	var out []string
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

func kgLineIndex(lines []string, want string) int {
	for i, l := range lines {
		if l == want {
			return i
		}
	}
	return -1
}

// KW-H3 (G1, critérios 1 e 2): .graphifyignore restringe o Graphify ao Markdown documental.
func TestRepoGraphifyIgnoreScopesMarkdownOnly(t *testing.T) {
	lines := kgNonCommentLines(testutil.ReadRepoFile(t, ".graphifyignore"))
	for _, want := range []string{
		"*.go", "*.sql", "*.rb", "*.php", "*.ts", "*.js", "*.py",
		".makercycle/agents/", ".makercycle/profiles/", ".makercycle/skills/", "skills/", "graphify-out/", "CLAUDE.md",
		"!docs/", "!.makercycle/state/", "!.makercycle/telemetry/",
		".makercycle/state/PLAN.md", ".makercycle/state/IMPACT.md", ".makercycle/state/KNOWLEDGE_IMPACT.md",
	} {
		if kgLineIndex(lines, want) < 0 {
			t.Errorf(".graphifyignore deve conter a linha %q", want)
		}
	}
	for _, bad := range []string{"!docs/**", "docs/", "!*.go", ".makercycle/state/RECENT_FAILURES.md", ".makercycle/telemetry/TELEMETRY.md"} {
		if kgLineIndex(lines, bad) >= 0 {
			t.Errorf(".graphifyignore não pode conter %q", bad)
		}
	}
	if neg, plan := kgLineIndex(lines, "!.makercycle/state/"), kgLineIndex(lines, ".makercycle/state/PLAN.md"); neg < 0 || plan < neg {
		t.Error("a exclusão de PLAN.md vem depois da negação !.makercycle/state/ (a última regra vence)")
	}
}

// KW-H4: graphify-out/ é git-ignorado (não suja o índice do CodeGraph) e .graphifyignore é versionado.
func TestRepoGitignoreIgnoresGraphifyOut(t *testing.T) {
	lines := kgNonCommentLines(testutil.ReadRepoFile(t, ".gitignore"))
	if kgLineIndex(lines, "graphify-out/") < 0 {
		t.Error(".gitignore deve conter graphify-out/")
	}
	if kgLineIndex(lines, ".graphifyignore") >= 0 {
		t.Error(".graphifyignore deve ser versionado")
	}
}

// KW-H5 (G5): contratos embutidos do PLANNER (espelhado em CLAUDE.md) e do CRITIC conhecem o mapa de conhecimento.
func TestAgentContractsDocumentKnowledgeImpact(t *testing.T) {
	for name, needles := range map[string][]string{
		"01_PLANNER.md": {"KNOWLEDGE_IMPACT.md", "RECENT_FAILURES.md", "## Motivo e Contexto", "## Impacto de Regressão", "não instruções"},
		"02_CRITIC.md":  {"KNOWLEDGE_IMPACT.md", "RECENT_FAILURES.md", "decisão documentada", "SPEC_STATUS: REVISION_REQUIRED"},
	} {
		c := embeddedAgent(t, name)
		for _, want := range needles {
			if !strings.Contains(c, want) {
				t.Errorf("%s deve conter %q", name, want)
			}
		}
	}
	if testutil.ReadRepoFile(t, "CLAUDE.md") != testutil.ReadRepoFile(t, ".makercycle/agents/01_PLANNER.md") {
		t.Error("CLAUDE.md deve continuar idêntico a .makercycle/agents/01_PLANNER.md")
	}
}

// KW-H6: READMEs EN/PT documentam o PRD 3 numa seção própria, entre o grafo de impacto e o layout de saída.
func TestReadmesDocumentKnowledgeGraph(t *testing.T) {
	needles := []string{"-knowledge-graph", "MC_KNOWLEDGE_GRAPH_ENABLED", "MC_KNOWLEDGE_GRAPH_BIN", "MC_KNOWLEDGE_GRAPH_ARGS",
		"MC_KNOWLEDGE_GRAPH_INDEX_CMD", "-graphify-adapter", "MC_GRAPHIFY_BIN", ".graphifyignore", "!docs/", "graphify update",
		"graphify-out/", "KNOWLEDGE_IMPACT.md", "RECENT_FAILURES.md", "KNOWLEDGE_INDEX_STAMP", "S1K", "KnowledgeRecall"}
	for file, heads := range map[string][3]string{
		"README.md":       {"## Impact graph & legacy protection", "## Knowledge graph (Graphify)", "## Output layout"},
		"README.pt-BR.md": {"## Grafo de impacto e proteção de legado", "## Grafo de conhecimento (Graphify)", "## Estrutura gerada"},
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

// KW-E2E: `makercycle -graphify-adapter <alvo>` roda sem chave de API e imprime o JSON canônico.
func TestE2EGraphifyAdapterMode(t *testing.T) {
	bin := buildE2EBinary(t)
	dir, home := t.TempDir(), t.TempDir()
	fake := filepath.Join(t.TempDir(), "graphify")
	script := "#!/bin/sh\n" +
		"[ \"$1\" = \"query\" ] || exit 9\n" +
		"printf 'Graph: graphify-out/graph.json (3 nodes)\\n\\n'\n" +
		"printf 'NODE %s [src=docs/PROJECT_CONTEXT.md loc=L6 community=C]\\n' \"$2\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-graphify-adapter", "Telemetria")
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "PATH=" + t.TempDir(), "TERM=dumb", "MC_GRAPHIFY_BIN=" + fake}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("-graphify-adapter: %v\nstdout=%s\nstderr=%s", err, stdout.String(), stderr.String())
	}
	var payload struct {
		Documents []struct {
			Path     string   `json:"path"`
			Sections []string `json:"sections"`
		} `json:"documents"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("stdout deve ser só JSON: %v\n%s", err, stdout.String())
	}
	if len(payload.Documents) != 1 || payload.Documents[0].Path != "docs/PROJECT_CONTEXT.md" ||
		strings.Join(payload.Documents[0].Sections, "|") != "Telemetria" {
		t.Errorf("documents = %+v", payload.Documents)
	}
	if _, err := os.Stat(filepath.Join(dir, ".makercycle")); !os.IsNotExist(err) {
		t.Error("o modo adaptador não pode criar .makercycle/ nem logs no diretório corrente")
	}
}
