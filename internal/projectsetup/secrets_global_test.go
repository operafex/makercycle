package projectsetup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R1 — exportar as API keys do projeto para ~/.makercycle/config/secrets.env (GK-*)
// ---------------------------------------------------------------------------

const (
	gkSecretA = "sk-test-AAAA"
	gkSecretB = "sk-test-BBBB"
)

// gkPaths grava o secrets.env do projeto e devolve os caminhos do projeto e do global (dentro de uma home falsa).
func gkPaths(t *testing.T, project string) (projectPath, globalPath string) {
	t.Helper()
	projectPath = filepath.Join(t.TempDir(), "secrets.env")
	if err := os.WriteFile(projectPath, []byte(project), 0o600); err != nil {
		t.Fatal(err)
	}
	globalPath, err := GlobalSecretsEnvPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return projectPath, globalPath
}

func gkMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

// GK-H1: cria o global (0600, pasta 0700) só com as chaves reconhecidas.
func TestSaveGlobalAPIKeysCreatesFile(t *testing.T) {
	p, g := gkPaths(t, "# nota do projeto\nMINHA_VAR=segredo-proprio\nexport ANTHROPIC_API_KEY=\""+gkSecretA+"\"\nOPENAI_API_KEY="+gkSecretB+"\nGEMINI_API_KEY=\n")
	res, err := SaveGlobalAPIKeys(p, g, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Added, ",") != "ANTHROPIC_API_KEY,OPENAI_API_KEY" || len(res.Kept)+len(res.Conflicts)+len(res.Overwritten) != 0 {
		t.Errorf("resultado = %+v", res)
	}
	content := testutil.ReadString(t, g)
	env := ParseEnvContent(content)
	if len(env) != 2 || env["ANTHROPIC_API_KEY"] != gkSecretA || env["OPENAI_API_KEY"] != gkSecretB {
		t.Errorf("o global deve ter só as duas chaves reconhecidas e preenchidas")
	}
	if strings.Contains(content, "nota do projeto") {
		t.Error("comentários do projeto não são copiados")
	}
	if m := gkMode(t, g); m != 0o600 {
		t.Errorf("arquivo global com modo %o; want 600", m)
	}
	if m := gkMode(t, filepath.Dir(g)); m != 0o700 {
		t.Errorf("pasta global com modo %o; want 700", m)
	}
}

// GK-H2: mescla chave a chave; em conflito a home vence, salvo com force. O resto do arquivo é preservado.
func TestSaveGlobalAPIKeysMerges(t *testing.T) {
	const home = "# minhas chaves\nOPENAI_API_KEY=a\nGEMINI_API_KEY=g\nOUTRA=1\n"
	for _, tc := range []struct {
		force  bool
		openai string
	}{{false, "a"}, {true, "b"}} {
		p, g := gkPaths(t, "ANTHROPIC_API_KEY=x\nOPENAI_API_KEY=b\nGEMINI_API_KEY=g\n")
		testutil.WriteTestFile(t, g, home)
		res, err := SaveGlobalAPIKeys(p, g, tc.force)
		if err != nil {
			t.Fatal(err)
		}
		content := testutil.ReadString(t, g)
		env := ParseEnvContent(content)
		if env["ANTHROPIC_API_KEY"] != "x" || env["OPENAI_API_KEY"] != tc.openai || env["GEMINI_API_KEY"] != "g" || env["OUTRA"] != "1" || !strings.Contains(content, "# minhas chaves\n") {
			t.Errorf("force=%v: global = %q", tc.force, content)
		}
		if strings.Join(res.Added, ",") != "ANTHROPIC_API_KEY" || strings.Join(res.Kept, ",") != "GEMINI_API_KEY" {
			t.Errorf("force=%v: resultado = %+v", tc.force, res)
		}
		conflicts, over := "OPENAI_API_KEY", ""
		if tc.force {
			conflicts, over = "", "OPENAI_API_KEY"
		}
		if strings.Join(res.Conflicts, ",") != conflicts || strings.Join(res.Overwritten, ",") != over {
			t.Errorf("force=%v: conflitos = %v, sobrescritas = %v", tc.force, res.Conflicts, res.Overwritten)
		}
		if m := gkMode(t, g); m != 0o600 {
			t.Errorf("o global deve voltar a 0600, veio %o", m)
		}
	}
}

// GK-E1: chave vazia na home conta como ausente, e a última definição não vazia do projeto é a que vale (como no carregamento das camadas).
func TestSaveGlobalAPIKeysEmptyAndDuplicate(t *testing.T) {
	p, g := gkPaths(t, "OPENAI_API_KEY=velha\nOPENAI_API_KEY=nova\n")
	testutil.WriteTestFile(t, g, "OPENAI_API_KEY=\n")
	res, err := SaveGlobalAPIKeys(p, g, false)
	if err != nil || strings.Join(res.Added, ",") != "OPENAI_API_KEY" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if env := ParseEnvContent(testutil.ReadString(t, g)); env["OPENAI_API_KEY"] != "nova" {
		t.Error("a home deve receber o último valor não vazio do projeto")
	}
}

// GK-H3: o resumo traz só nomes, no formato do PRD.
func TestGlobalKeysResultSummary(t *testing.T) {
	r := GlobalKeysResult{Added: []string{"ANTHROPIC_API_KEY"}, Conflicts: []string{"OPENAI_API_KEY"}}
	if got, want := r.Summary(), "adicionadas: ANTHROPIC_API_KEY | mantidas: nenhuma | conflito (home preservada): OPENAI_API_KEY"; got != want {
		t.Errorf("Summary() = %q; want %q", got, want)
	}
	r = GlobalKeysResult{Kept: []string{"GEMINI_API_KEY"}, Overwritten: []string{"OPENAI_API_KEY", "MC_API_KEY"}}
	if got, want := r.Summary(), "adicionadas: nenhuma | mantidas: GEMINI_API_KEY | conflito (home preservada): nenhuma | sobrescritas: OPENAI_API_KEY, MC_API_KEY"; got != want {
		t.Errorf("Summary() = %q; want %q", got, want)
	}
}

// GK-X1: sem chaves reconhecidas (ou sem arquivo) há erro próprio e o global não é criado.
func TestSaveGlobalAPIKeysWithoutKeys(t *testing.T) {
	p, g := gkPaths(t, "OUTRA=1\nOPENAI_API_KEY=\"\"\n")
	for _, path := range []string{p, filepath.Join(t.TempDir(), "ausente.env")} {
		if _, err := SaveGlobalAPIKeys(path, g, true); !errors.Is(err, ErrNoProjectAPIKeys) {
			t.Errorf("%s: err = %v; want ErrNoProjectAPIKeys", path, err)
		}
	}
	if _, err := os.Lstat(filepath.Dir(g)); err == nil {
		t.Error("nada deve ser criado na home")
	}
	if msg := ErrNoProjectAPIKeys.Error(); !strings.Contains(msg, SecretsEnvPath) {
		t.Errorf("a mensagem deve dizer onde configurar as chaves: %q", msg)
	}
}

// GK-X2: destino que é link simbólico ou pasta é recusado, sem tocar no alvo e sem citar valores.
func TestSaveGlobalAPIKeysRefusesUnsafeDestination(t *testing.T) {
	p, g := gkPaths(t, "OPENAI_API_KEY="+gkSecretA+"\n")
	target := filepath.Join(t.TempDir(), "alheio")
	testutil.WriteTestFile(t, target, "intacto\n")
	if err := os.MkdirAll(filepath.Dir(g), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, g); err != nil {
		t.Skipf("symlink indisponível: %v", err)
	}
	for _, force := range []bool{false, true} {
		_, err := SaveGlobalAPIKeys(p, g, force)
		if err == nil || !strings.Contains(err.Error(), "link simbólico") || strings.Contains(err.Error(), gkSecretA) {
			t.Errorf("force=%v: err = %v", force, err)
		}
	}
	if testutil.ReadString(t, target) != "intacto\n" {
		t.Error("o arquivo apontado pelo link foi alterado")
	}
	if fi, err := os.Lstat(g); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("o link do usuário não deve ser substituído")
	}
	if err := os.Remove(g); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(g, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveGlobalAPIKeys(p, g, false); err == nil {
		t.Error("destino que é pasta deve ser recusado")
	}
	if _, err := SaveGlobalAPIKeys(p, "", false); err == nil {
		t.Error("caminho global vazio deve ser erro")
	}
}

// GK-H4: a comparação separa as chaves ausentes na home das que têm valor diferente.
func TestCompareGlobalAPIKeys(t *testing.T) {
	p, g := gkPaths(t, "GEMINI_API_KEY=g\nOPENAI_API_KEY=b\nANTHROPIC_API_KEY=x\n")
	testutil.WriteTestFile(t, g, "OPENAI_API_KEY=a\nGEMINI_API_KEY=g\n")
	missing, different, err := CompareGlobalAPIKeys(p, g)
	if err != nil || strings.Join(missing, ",") != "ANTHROPIC_API_KEY" || strings.Join(different, ",") != "OPENAI_API_KEY" {
		t.Errorf("missing=%v different=%v err=%v", missing, different, err)
	}
}

// GK-H5: a dica do -save-global cita só os nomes ausentes na home; sem chaves ausentes não há dica.
func TestSaveGlobalKeysHint(t *testing.T) {
	want := "[DICA] As chaves ANTHROPIC_API_KEY, OPENAI_API_KEY não foram copiadas. Para reutilizá-las em outros projetos: makercycle -save-global-keys"
	if got := SaveGlobalKeysHint([]string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY"}); got != want {
		t.Errorf("hint = %q; want %q", got, want)
	}
	if got := SaveGlobalKeysHint(nil); got != "" {
		t.Errorf("sem chaves não há dica: %q", got)
	}
}
