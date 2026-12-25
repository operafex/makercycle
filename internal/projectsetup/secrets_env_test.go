package projectsetup

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// SE-H1: caminhos e camadas são contrato.
func TestSecretsEnvPathConstants(t *testing.T) {
	if SecretsEnvPath != ".makercycle/config/secrets.env" {
		t.Errorf("secretsEnvPath = %q", SecretsEnvPath)
	}
	want := []string{".makercycle/config/project.env", ".makercycle/config/models.env", ".makercycle/config/secrets.env"}
	if strings.Join(EnvLayerPaths, "|") != strings.Join(want, "|") {
		t.Errorf("envLayerPaths = %v; want %v", EnvLayerPaths, want)
	}
	if initActionMissing != "ausente na home" {
		t.Errorf("initActionMissing = %q", initActionMissing)
	}
}

// SE-H2: caminho global do secrets.env.
func TestGlobalSecretsEnvPath(t *testing.T) {
	home := filepath.Join(t.TempDir(), "u")
	got, err := GlobalSecretsEnvPath(home)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".makercycle", "config", "secrets.env"); got != want {
		t.Errorf("globalSecretsEnvPath = %q; want %q", got, want)
	}
}

// SE-X1: home vazia (ou só espaços) => erro.
func TestGlobalSecretsEnvPathEmptyHomeErrors(t *testing.T) {
	for _, h := range []string{"", "   "} {
		if _, err := GlobalSecretsEnvPath(h); err == nil {
			t.Errorf("home %q: esperava erro", h)
		}
	}
}

// SE-H3: projeto sem secrets.env + global presente => cópia byte a byte, permissão 0600.
func TestProvisionSecretsEnvCopiesGlobal(t *testing.T) {
	dir := t.TempDir()
	global := filepath.Join(dir, "home", "secrets.env")
	testutil.WriteFiles(t, filepath.Join(dir, "home"), map[string]string{"secrets.env": "ANTHROPIC_API_KEY=sk-global\n"})
	proj := filepath.Join(dir, "proj", ".makercycle", "config", "secrets.env")
	if err := os.MkdirAll(filepath.Dir(proj), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := provisionSecretsEnv(proj, global)
	if err != nil {
		t.Fatalf("provisionSecretsEnv: %v", err)
	}
	if res.Path != proj || res.Action != initActionFromGlobal {
		t.Errorf("res = %+v; want {%s %s}", res, proj, initActionFromGlobal)
	}
	if got := testutil.ReadString(t, proj); got != "ANTHROPIC_API_KEY=sk-global\n" {
		t.Errorf("conteúdo = %q", got)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(proj)
		if err != nil {
			t.Fatal(err)
		}
		if perm := fi.Mode().Perm(); perm != 0o600 {
			t.Errorf("permissão = %o; want 600", perm)
		}
	}
}

// SE-H4: secrets.env já existente no projeto nunca é sobrescrito.
func TestProvisionSecretsEnvKeepsExisting(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteFiles(t, dir, map[string]string{
		"home/secrets.env": "ANTHROPIC_API_KEY=sk-global\n",
		"proj/secrets.env": "ANTHROPIC_API_KEY=sk-projeto\n",
	})
	proj := filepath.Join(dir, "proj", "secrets.env")
	res, err := provisionSecretsEnv(proj, filepath.Join(dir, "home", "secrets.env"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != InitActionKept {
		t.Errorf("ação = %q; want %q", res.Action, InitActionKept)
	}
	if got := testutil.ReadString(t, proj); got != "ANTHROPIC_API_KEY=sk-projeto\n" {
		t.Errorf("secrets.env do projeto alterado: %q", got)
	}
}

// SE-E1: sem global (caminho vazio, inexistente ou diretório) => nada é criado, ação initActionMissing.
func TestProvisionSecretsEnvNoGlobal(t *testing.T) {
	dir := t.TempDir()
	globalDir := filepath.Join(dir, "global-dir")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, global := range []string{"", filepath.Join(dir, "nao-existe.env"), globalDir} {
		proj := filepath.Join(dir, "proj", "secrets.env")
		res, err := provisionSecretsEnv(proj, global)
		if err != nil {
			t.Fatalf("global %q: %v", global, err)
		}
		if res.Path != proj || res.Action != initActionMissing {
			t.Errorf("global %q: res = %+v; want {%s %s}", global, res, proj, initActionMissing)
		}
		if IsFile(proj) {
			t.Errorf("global %q: secrets.env não deveria ser criado", global)
		}
	}
}

// SE-E2: secrets.env vazio na home também é copiado (o usuário decide o conteúdo).
func TestProvisionSecretsEnvCopiesEmptyGlobal(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteFiles(t, dir, map[string]string{"home/secrets.env": ""})
	proj := filepath.Join(dir, "secrets.env")
	res, err := provisionSecretsEnv(proj, filepath.Join(dir, "home", "secrets.env"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != initActionFromGlobal || !IsFile(proj) {
		t.Errorf("res = %+v, existe=%v; want cópia do global vazio", res, IsFile(proj))
	}
}

// SE-X2: global ilegível => erro (e nenhum arquivo criado no projeto).
func TestProvisionSecretsEnvUnreadableGlobalErrors(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissões POSIX necessárias (e não-root)")
	}
	dir := t.TempDir()
	global := filepath.Join(dir, "secrets.env")
	if err := os.WriteFile(global, []byte("X=1\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(dir, "proj", "secrets.env")
	if err := os.MkdirAll(filepath.Dir(proj), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := provisionSecretsEnv(proj, global); err == nil {
		t.Fatal("esperava erro com global ilegível")
	}
	if IsFile(proj) {
		t.Error("secrets.env não deveria ser criado após erro")
	}
}

// SE-H5: aviso para chaves em project.env aponta para secrets.env e nunca expõe valores.
func TestProjectEnvKeyWarning(t *testing.T) {
	if got := ProjectEnvKeyWarning(nil); got != "" {
		t.Errorf("sem chaves => vazio; got %q", got)
	}
	want := "[AVISO] Chaves de API encontradas em .makercycle/config/project.env (versionado): ANTHROPIC_API_KEY, GEMINI_API_KEY. Mova-as para .makercycle/config/secrets.env (ignorado pelo git) e remova-as do project.env."
	if got := ProjectEnvKeyWarning([]string{"ANTHROPIC_API_KEY", "GEMINI_API_KEY"}); got != want {
		t.Errorf("projectEnvKeyWarning =\n%q\nwant\n%q", got, want)
	}
}

// SE-H6: o aviso do models.env passa a mandar as chaves para secrets.env (project.env é versionado).
func TestModelsEnvKeyWarningPointsToSecretsEnv(t *testing.T) {
	want := "[AVISO] Chaves de API encontradas em .makercycle/config/models.env (versionado): OPENAI_API_KEY. Mova-as para .makercycle/config/secrets.env (ignorado pelo git) e remova-as do models.env."
	if got := ModelsEnvKeyWarning([]string{"OPENAI_API_KEY"}); got != want {
		t.Errorf("modelsEnvKeyWarning =\n%q\nwant\n%q", got, want)
	}
}
