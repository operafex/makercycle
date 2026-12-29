package setupflow

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

const (
	CodeGraphManualURL = "https://github.com/colbymchenry/codegraph"
	GraphifyManualURL  = "https://github.com/Graphify-Labs/graphify"
)

// graphInstallTimeout limita cada comando de instalação/indexação (var para testes).
var graphInstallTimeout = 10 * time.Minute

// graphInstallerDeps isola PATH e execução de processos (testes determinísticos, sem rede).
type GraphInstallerDeps struct {
	LookPath func(file string) (string, error)
	Run      func(out io.Writer, name string, args ...string) error
}

// setupGraphDeps são as dependências usadas pelo -setup (substituídas nos testes).
var SetupGraphDeps = defaultGraphInstallerDeps()

// graphPythonInstallers lista, em ordem de preferência, como instalar o Graphify.
var graphPythonInstallers = []struct {
	bin  string
	args []string
}{
	{"uv", []string{"tool", "install", "graphify"}},
	{"pipx", []string{"install", "graphify"}},
	{"pip", []string{"install", "--user", "graphify"}},
}

func defaultGraphInstallerDeps() GraphInstallerDeps {
	return GraphInstallerDeps{
		LookPath: exec.LookPath,
		Run: func(out io.Writer, name string, args ...string) error {
			if out == nil {
				out = io.Discard
			}
			ctx, cancel := context.WithTimeout(context.Background(), graphInstallTimeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Stdout = out
			cmd.Stderr = out
			return cmd.Run()
		},
	}
}

// codeGraphEnvValues devolve as chaves MC_GRAPH_* gravadas quando o CodeGraph fica disponível.
func CodeGraphEnvValues() map[string]string {
	return map[string]string{
		"MC_GRAPH_ENABLED":   "true",
		"MC_GRAPH_BIN":       "codegraph",
		"MC_GRAPH_ARGS":      "impact --json {{TARGET}}",
		"MC_GRAPH_INDEX_CMD": "codegraph index .",
	}
}

// graphifyEnvValues devolve as chaves MC_KNOWLEDGE_GRAPH_* gravadas quando o Graphify fica disponível.
func GraphifyEnvValues() map[string]string {
	return map[string]string{
		"MC_KNOWLEDGE_GRAPH_ENABLED":   "true",
		"MC_KNOWLEDGE_GRAPH_BIN":       "makercycle",
		"MC_KNOWLEDGE_GRAPH_ARGS":      "-graphify-adapter {{TARGET}}",
		"MC_KNOWLEDGE_GRAPH_INDEX_CMD": "graphify update .",
	}
}

// ensureCodeGraph garante o binário codegraph (instalando via npm se preciso) e roda a indexação inicial.
// Devolve true quando o binário está disponível; falha na indexação só avisa.
func EnsureCodeGraph(out io.Writer, deps GraphInstallerDeps) bool {
	if _, err := deps.LookPath("codegraph"); err != nil {
		installed := false
		if _, npmErr := deps.LookPath("npm"); npmErr == nil {
			fmt.Fprintln(out, "[EXECUÇÃO] Instalando CodeGraph: npm install -g @colbymchenry/codegraph")
			if runErr := deps.Run(out, "npm", "install", "-g", "@colbymchenry/codegraph"); runErr != nil {
				fmt.Fprintf(out, "[AVISO] A instalação do CodeGraph via npm falhou: %v\n", runErr)
			} else if _, err := deps.LookPath("codegraph"); err == nil {
				installed = true
			}
		}
		if !installed {
			fmt.Fprintf(out, "[AVISO] Não consegui instalar o CodeGraph. Instale manualmente: %s\n", CodeGraphManualURL)
			return false
		}
	}
	fmt.Fprintln(out, "[EXECUÇÃO] Indexando o repositório com CodeGraph...")
	if err := deps.Run(out, "codegraph", "index", "."); err != nil {
		fmt.Fprintf(out, "[AVISO] A indexação inicial do CodeGraph falhou (%v). Ela será refeita a cada -task.\n", err)
	}
	fmt.Fprintln(out, "[OK] CodeGraph habilitado.")
	return true
}

// ensureGraphify garante o binário graphify (uv > pipx > pip --user) e roda a indexação inicial.
// Devolve true quando o binário está disponível; falha na indexação só avisa.
func EnsureGraphify(out io.Writer, deps GraphInstallerDeps) bool {
	if _, err := deps.LookPath("graphify"); err != nil {
		installed := false
		for _, m := range graphPythonInstallers {
			if _, mErr := deps.LookPath(m.bin); mErr != nil {
				continue
			}
			fmt.Fprintf(out, "[EXECUÇÃO] Instalando Graphify: %s %s\n", m.bin, strings.Join(m.args, " "))
			if runErr := deps.Run(out, m.bin, m.args...); runErr != nil {
				fmt.Fprintf(out, "[AVISO] %s não conseguiu instalar o Graphify: %v\n", m.bin, runErr)
				continue
			}
			if _, lpErr := deps.LookPath("graphify"); lpErr == nil {
				installed = true
				break
			}
		}
		if !installed {
			fmt.Fprintf(out, "[AVISO] Não consegui instalar o Graphify. Instale manualmente: %s\n", GraphifyManualURL)
			return false
		}
	}
	fmt.Fprintln(out, "[EXECUÇÃO] Indexando o repositório com Graphify...")
	if err := deps.Run(out, "graphify", "update", "."); err != nil {
		fmt.Fprintf(out, "[AVISO] A indexação inicial do Graphify falhou (%v). Ela será refeita a cada -task.\n", err)
	}
	fmt.Fprintln(out, "[OK] Graphify habilitado.")
	return true
}
