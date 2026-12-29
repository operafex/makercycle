package setupflow

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/operafex/makercycle/internal/projectsetup"
)

// SetupFlags são as flags do -setup/-init e dos comandos -save-global* que precisam ser coerentes.
type SetupFlags struct {
	Setup, Init, Task, SaveGlobal, SaveGlobalKeys, Yes bool
	Stack, Database                                    string
	StackSet, DatabaseSet                              bool
}

// Validate roda antes de qualquer escrita e devolve o primeiro erro de uso.
func (f SetupFlags) Validate() error {
	stacks := strings.Join(projectsetup.StackFlagNames(), ", ")
	dbs := strings.Join(projectsetup.DatabaseFlagNames(), ", ")
	if _, ok := projectsetup.StackPresetByFlag(f.Stack); f.StackSet && !ok {
		return fmt.Errorf("valor inválido para -stack: %q (use %s)", f.Stack, stacks)
	}
	if _, ok := projectsetup.DatabaseByFlag(f.Database); f.DatabaseSet && !ok {
		return fmt.Errorf("valor inválido para -db: %q (use %s)", f.Database, dbs)
	}
	setup := f.Setup || f.Init
	switch {
	case f.StackSet && !setup:
		return fmt.Errorf("-stack só vale com -setup ou -init (valores: %s)", stacks)
	case f.DatabaseSet && !setup:
		return fmt.Errorf("-db só vale com -setup ou -init (valores: %s)", dbs)
	case f.Yes && !setup:
		return errors.New("-yes só vale com -setup ou -init")
	case f.SaveGlobalKeys && (setup || f.Task):
		return errors.New("-save-global-keys não combina com -setup, -init ou -task")
	}
	return nil
}

// ExecFlags devolve só as opções de execução passadas explicitamente, por chave MC_*.
func ExecFlags(set map[string]bool, worktree, graph, knowledge bool) map[string]bool {
	out := map[string]bool{}
	if set["worktree"] {
		out[keyWorktree] = worktree
	}
	if set["graph"] {
		out[keyGraph] = graph
	}
	if set["knowledge-graph"] {
		out[keyKnowledge] = knowledge
	}
	return out
}

// SaveGlobalOptions diz o que copiar para a home.
type SaveGlobalOptions struct{ Models, Keys, Force bool }

// RunSaveGlobal executa -save-global (models.env) e -save-global-keys (chaves de API, mescladas).
func RunSaveGlobal(out io.Writer, home string, o SaveGlobalOptions) error {
	if o.Models {
		gp, err := projectsetup.GlobalModelsEnvPath(home)
		if err == nil {
			err = projectsetup.SaveGlobalModelsEnv(projectsetup.ModelsEnvPath, gp)
		}
		if err != nil {
			return fmt.Errorf("Erro no -save-global: %w", err)
		}
		fmt.Fprintf(out, "[OK] %s salvo em %s (herança global para novos projetos).\n", projectsetup.ModelsEnvPath, gp)
	}
	if o.Keys {
		gp, err := projectsetup.GlobalSecretsEnvPath(home)
		if err != nil {
			return fmt.Errorf("Erro no -save-global-keys: %w", err)
		}
		res, err := projectsetup.SaveGlobalAPIKeys(projectsetup.SecretsEnvPath, gp, o.Force)
		if err != nil {
			if b, readErr := os.ReadFile(projectsetup.ProjectEnvPath); readErr == nil && len(projectsetup.APIKeysInModelsEnv(string(b))) > 0 {
				err = fmt.Errorf("%w (há chaves no project.env: mova-as para o secrets.env primeiro)", err)
			}
			return fmt.Errorf("Erro no -save-global-keys: %w", err)
		}
		fmt.Fprintf(out, "[CHAVES] %s: %s\n", res.Path, res.Summary())
		return nil
	}
	// Só o models.env foi copiado: aponta as chaves que a home não tem, sem copiá-las.
	if gp, err := projectsetup.GlobalSecretsEnvPath(home); err == nil {
		if missing, _, err := projectsetup.CompareGlobalAPIKeys(projectsetup.SecretsEnvPath, gp); err == nil && len(missing) > 0 {
			fmt.Fprintln(out, projectsetup.SaveGlobalKeysHint(missing))
		}
	}
	return nil
}

// PrintEnvKeyWarnings avisa (sem valores) sobre chaves de API em models.env e project.env.
func PrintEnvKeyWarnings(out io.Writer) {
	for _, f := range []struct {
		path string
		warn func([]string) string
	}{{projectsetup.ModelsEnvPath, projectsetup.ModelsEnvKeyWarning}, {projectsetup.ProjectEnvPath, projectsetup.ProjectEnvKeyWarning}} {
		if b, err := os.ReadFile(f.path); err == nil {
			if msg := f.warn(projectsetup.APIKeysInModelsEnv(string(b))); msg != "" {
				fmt.Fprintln(projectsetup.YellowWriter(out), msg)
			}
		}
	}
}

// NormalizeDocsDir tira espaços e barras do diretório de docs; vazio vira "docs".
func NormalizeDocsDir(value string) string {
	if v := strings.Trim(strings.TrimSpace(value), "/"); v != "" {
		return v
	}
	return "docs"
}
