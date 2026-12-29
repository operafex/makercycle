package setupflow

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R1.1, R1.5, R3.11 e R4.6 — validação das flags novas e comandos -save-global* (CL-*)
// ---------------------------------------------------------------------------

// CL-H1/X1 (critério 32): combinações aceitas e erros de uso com a lista válida.
func TestSetupFlagsValidate(t *testing.T) {
	stacks, dbs := "go, node-api, node-front, python, rust", "postgres, sqlite, mysql, mongodb, none"
	cases := []struct {
		name string
		f    SetupFlags
		want string // trechos do erro separados por "|" ("" = aceito)
	}{
		{"nada", SetupFlags{}, ""},
		{"init completo", SetupFlags{Init: true, Yes: true, Stack: "go", StackSet: true, Database: "none", DatabaseSet: true}, ""},
		{"setup com yes", SetupFlags{Setup: true, Yes: true}, ""},
		{"os dois save-global", SetupFlags{SaveGlobal: true, SaveGlobalKeys: true}, ""},
		{"stack inválida", SetupFlags{Init: true, Stack: "cobol", StackSet: true}, stacks},
		{"stack vazia", SetupFlags{Init: true, StackSet: true}, stacks},
		{"banco inválido", SetupFlags{Setup: true, Database: "oracle", DatabaseSet: true}, dbs},
		{"stack fora do setup", SetupFlags{Stack: "go", StackSet: true}, "-setup ou -init|" + stacks},
		{"stack inválida fora do setup", SetupFlags{Stack: "cobol", StackSet: true}, stacks},
		{"banco fora do setup", SetupFlags{Database: "sqlite", DatabaseSet: true}, "-setup ou -init|" + dbs},
		{"yes numa tarefa", SetupFlags{Task: true, Yes: true}, "-setup ou -init"},
		{"chaves com init", SetupFlags{Init: true, SaveGlobalKeys: true}, "-save-global-keys"},
		{"chaves com tarefa", SetupFlags{Task: true, SaveGlobalKeys: true}, "-save-global-keys"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.f.Validate()
			if tc.want == "" {
				if err != nil {
					t.Errorf("erro inesperado: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("esperava erro com %q", tc.want)
			}
			for _, want := range strings.Split(tc.want, "|") {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("erro = %v; want conter %q", err, want)
				}
			}
		})
	}
}

// CL-H2 (critério 7): -save-global copia só o models.env e dá a dica com nomes; -save-global-keys copia as chaves.
func TestRunSaveGlobal(t *testing.T) {
	testutil.ChdirTemp(t)
	home := t.TempDir()
	testutil.WriteFiles(t, ".", map[string]string{projectsetup.ModelsEnvPath: "MC_X=1\n", projectsetup.SecretsEnvPath: "OPENAI_API_KEY=" + stSecretA + "\n"})
	secrets := filepath.Join(home, ".makercycle/config/secrets.env")

	var out strings.Builder
	if err := RunSaveGlobal(&out, home, SaveGlobalOptions{Models: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "[DICA] As chaves OPENAI_API_KEY não foram copiadas. Para reutilizá-las em outros projetos: makercycle -save-global-keys") || projectsetup.IsFile(secrets) {
		t.Errorf("saída:\n%s", out.String())
	}
	out.Reset()
	if err := RunSaveGlobal(&out, home, SaveGlobalOptions{Models: true, Keys: true}); err != nil {
		t.Fatal(err)
	}
	if testutil.ReadString(t, secrets) != "OPENAI_API_KEY="+stSecretA+"\n" || strings.Contains(out.String(), "[DICA]") || !strings.Contains(out.String(), "adicionadas: OPENAI_API_KEY") {
		t.Errorf("saída:\n%s", out.String())
	}
	if strings.Contains(out.String(), stSecretA) {
		t.Error("valor de chave na saída")
	}
}

// CL-X2 (critério 4): sem HOME há erro e nada é criado no diretório atual.
func TestRunSaveGlobalWithoutHome(t *testing.T) {
	testutil.ChdirTemp(t)
	testutil.WriteFiles(t, ".", map[string]string{projectsetup.SecretsEnvPath: "OPENAI_API_KEY=" + stSecretB + "\n"})
	var out strings.Builder
	err := RunSaveGlobal(&out, "", SaveGlobalOptions{Keys: true})
	if err == nil || strings.Contains(err.Error()+out.String(), stSecretB) {
		t.Errorf("err=%v saída=%s", err, out.String())
	}
	if files, _ := filepath.Glob(".makercycle/config/*"); len(files) != 1 {
		t.Errorf("nada pode ser criado: %v", files)
	}
}
