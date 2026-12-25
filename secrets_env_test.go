package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/projectsetup"
)

// ---------------------------------------------------------------------------
// secrets_env.go — Tasks 1 e 2: secrets.env (herança da home) e carregamento
// em camadas project.env -> models.env -> secrets.env -> ambiente do SO.
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: SE-*, EL-*)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// mergeEnvLayers / loadEnvLayers
// ---------------------------------------------------------------------------

func writeLayers(t *testing.T, project, models, secrets string) []string {
	t.Helper()
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "project.env"), filepath.Join(dir, "models.env"), filepath.Join(dir, "secrets.env")}
	for i, c := range []string{project, models, secrets} {
		if c == "<ausente>" {
			continue
		}
		if err := os.WriteFile(paths[i], []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

// EL-H1: precedência crescente project.env < models.env < secrets.env < ambiente do SO.
func TestMergeEnvLayersPrecedence(t *testing.T) {
	paths := writeLayers(t,
		"A=project\nB=project\nC=project\nD=project\n",
		"B=models\nC=models\nD=models\n",
		"C=secrets\nD=secrets\n",
	)
	got, err := projectsetup.MergeEnvLayers(paths, fakeGetenv(map[string]string{"D": "so"}))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "project", "B": "models", "C": "secrets"}
	if len(got) != len(want) {
		t.Errorf("got = %v; want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q; want %q", k, got[k], v)
		}
	}
	if _, ok := got["D"]; ok {
		t.Errorf("D já exportada no SO não pode ser sobrescrita: %v", got)
	}
}

// EL-H2: sintaxe aceita — comentários, linhas vazias, export, aspas, espaços, '=' no valor, CRLF.
func TestMergeEnvLayersParsing(t *testing.T) {
	paths := writeLayers(t,
		"# comentário\n\nexport A=\"aspas duplas\"\r\n  B = 'simples'  \nC=x=y\nsem_igual\n=semchave\n",
		"<ausente>", "<ausente>",
	)
	got, err := projectsetup.MergeEnvLayers(paths, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "aspas duplas", "B": "simples", "C": "x=y"}
	if len(got) != len(want) {
		t.Errorf("got = %v; want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q; want %q", k, got[k], v)
		}
	}
}

// EL-E1: arquivos ausentes são ignorados sem erro; mapa nunca é nil.
func TestMergeEnvLayersMissingFiles(t *testing.T) {
	paths := writeLayers(t, "<ausente>", "<ausente>", "<ausente>")
	got, err := projectsetup.MergeEnvLayers(paths, nil)
	if err != nil {
		t.Fatalf("arquivos ausentes não são erro: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("got = %v; want mapa vazio não nil", got)
	}
}

// EL-E2: valor vazio numa camada superior NÃO apaga o valor de uma camada inferior.
func TestMergeEnvLayersEmptyValueDoesNotOverride(t *testing.T) {
	paths := writeLayers(t, "ANTHROPIC_API_KEY=sk-proj\nVAZIA=\n", "<ausente>", "ANTHROPIC_API_KEY=\"\"\n")
	got, err := projectsetup.MergeEnvLayers(paths, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got["ANTHROPIC_API_KEY"] != "sk-proj" {
		t.Errorf("ANTHROPIC_API_KEY = %q; want sk-proj", got["ANTHROPIC_API_KEY"])
	}
	if _, ok := got["VAZIA"]; ok {
		t.Errorf("chave cujo valor final é vazio deve ser omitida: %v", got)
	}
}

// EL-E3: variável do SO vazia ou só com espaços conta como ausente (arquivo prevalece).
func TestMergeEnvLayersBlankOSValueIsUnset(t *testing.T) {
	paths := writeLayers(t, "<ausente>", "<ausente>", "GEMINI_API_KEY=g-secret\n")
	got, err := projectsetup.MergeEnvLayers(paths, fakeGetenv(map[string]string{"GEMINI_API_KEY": "  "}))
	if err != nil {
		t.Fatal(err)
	}
	if got["GEMINI_API_KEY"] != "g-secret" {
		t.Errorf("GEMINI_API_KEY = %q; want g-secret", got["GEMINI_API_KEY"])
	}
}

// EL-X1: camada ilegível (diretório) => erro citando o caminho, mas as demais camadas continuam valendo.
func TestMergeEnvLayersUnreadableLayerKeepsOthers(t *testing.T) {
	paths := writeLayers(t, "A=project\n", "B=models\n", "<ausente>")
	if err := os.MkdirAll(paths[2], 0o755); err != nil { // secrets.env é um diretório
		t.Fatal(err)
	}
	got, err := projectsetup.MergeEnvLayers(paths, nil)
	if err == nil {
		t.Fatal("esperava erro para camada ilegível")
	}
	if !strings.Contains(err.Error(), paths[2]) {
		t.Errorf("erro deve citar %s: %v", paths[2], err)
	}
	if got["A"] != "project" || got["B"] != "models" {
		t.Errorf("camadas legíveis devem ser mantidas: %v", got)
	}
}

// EL-H3: loadEnvLayers aplica o merge em os.Environ respeitando variáveis já exportadas.
func TestLoadEnvLayersSetsProcessEnv(t *testing.T) {
	paths := writeLayers(t, "MC_EL_A=project\nMC_EL_B=project\n", "MC_EL_B=models\n", "MC_EL_C=secrets\nMC_EL_D=secrets\n")
	t.Setenv("MC_EL_A", "")
	t.Setenv("MC_EL_B", "")
	t.Setenv("MC_EL_C", "")
	t.Setenv("MC_EL_D", "exportada")
	if err := projectsetup.LoadEnvLayers(paths); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"MC_EL_A": "project", "MC_EL_B": "models", "MC_EL_C": "secrets", "MC_EL_D": "exportada"} {
		if got := os.Getenv(k); got != v {
			t.Errorf("%s = %q; want %q", k, got, v)
		}
	}
}

// EL-X2: loadEnvLayers devolve o erro da camada ilegível, mas aplica as demais.
func TestLoadEnvLayersPartialOnError(t *testing.T) {
	paths := writeLayers(t, "MC_EL_P=ok\n", "<ausente>", "<ausente>")
	if err := os.MkdirAll(paths[1], 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MC_EL_P", "")
	if err := projectsetup.LoadEnvLayers(paths); err == nil {
		t.Fatal("esperava erro")
	}
	if got := os.Getenv("MC_EL_P"); got != "ok" {
		t.Errorf("MC_EL_P = %q; want ok", got)
	}
}

// EL-H4: chave de API só no secrets.env satisfaz a validação de auth (fluxo real do main).
func TestSecretsEnvKeySatisfiesAuth(t *testing.T) {
	paths := writeLayers(t, "MC_STACK_NAME=Go\n", "MC_AUTH_MODE=api_key\n", "ANTHROPIC_API_KEY=sk-only-secrets\n")
	for _, k := range projectsetup.ProviderAPIKeyNames {
		t.Setenv(k, "")
	}
	t.Setenv("MC_OMNIROUTE_ENABLED", "")
	t.Setenv("MC_AUTH_MODE", "")
	if err := projectsetup.LoadEnvLayers(paths); err != nil {
		t.Fatal(err)
	}
	if err := projectsetup.ValidateAuthConfig(projectsetup.AuthModeAPIKey, os.Getenv); err != nil {
		t.Fatalf("chave do secrets.env deveria satisfazer a auth: %v", err)
	}
	assertEnvSingle(t, projectsetup.AgentEnvFromProcess(), "ANTHROPIC_API_KEY", "sk-only-secrets")
}

// ---------------------------------------------------------------------------
// Avisos: project.env agora é versionado => chaves nele são vazamento em potencial.
// ---------------------------------------------------------------------------
