package setupflow

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/projectsetup"
)

const (
	GraphSetupPrompt   = "[GRAFOS] Deseja habilitar CodeGraph (código/SQL) e Graphify (documentação e histórico)? (Recomendado) [S/n]: "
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

// graphSetupResult resume o passo guiado.
type GraphSetupResult struct {
	Answered  bool // houve resposta válida (false em EOF/timeout/inválida)
	Accepted  bool // usuário aceitou
	CodeGraph bool // CodeGraph habilitado ao final
	Graphify  bool // Graphify habilitado ao final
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

// askGraphSetup faz a pergunta [S/n] (Enter = sim). Sem resposta válida devolve answered=false.
func askGraphSetup(reader *bufio.Reader, out io.Writer, timeout time.Duration) (accept, answered bool) {
	line, ok := projectsetup.PromptWithTimeoutFrom(reader, out, GraphSetupPrompt, timeout)
	if !ok {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "s", "sim", "y", "yes":
		return true, true
	case "n", "nao", "não", "no":
		return false, true
	}
	if out != nil {
		fmt.Fprintf(out, "\n[AVISO] Resposta inválida (%q). Responda S ou n.\n", line)
	}
	return false, false
}

// ensureCodeGraph garante o binário codegraph (instalando via npm se preciso) e roda a indexação inicial.
// Devolve true quando o binário está disponível; falha na indexação só avisa.
func EnsureCodeGraph(out io.Writer, deps GraphInstallerDeps) bool {
	if _, err := deps.LookPath("codegraph"); err != nil {
		installed := false
		if _, npmErr := deps.LookPath("npm"); npmErr == nil {
			fmt.Fprintln(out, "[GRAFOS] Instalando CodeGraph: npm install -g @colbymchenry/codegraph")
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
	fmt.Fprintln(out, "[GRAFOS] Indexando o repositório com CodeGraph...")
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
			fmt.Fprintf(out, "[GRAFOS] Instalando Graphify: %s %s\n", m.bin, strings.Join(m.args, " "))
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
	fmt.Fprintln(out, "[GRAFOS] Indexando o repositório com Graphify...")
	if err := deps.Run(out, "graphify", "update", "."); err != nil {
		fmt.Fprintf(out, "[AVISO] A indexação inicial do Graphify falhou (%v). Ela será refeita a cada -task.\n", err)
	}
	fmt.Fprintln(out, "[OK] Graphify habilitado.")
	return true
}

// runGuidedGraphSetup executa o passo guiado: pergunta, provisiona cada ferramenta de forma independente
// e grava o resultado em project.env numa única escrita. Sem resposta, não grava nem executa nada.
func RunGuidedGraphSetup(reader *bufio.Reader, out io.Writer, envPath string, deps GraphInstallerDeps,
	timeout time.Duration) (GraphSetupResult, error) {
	var res GraphSetupResult
	if out == nil {
		out = io.Discard
	}
	accept, answered := askGraphSetup(reader, out, timeout)
	res.Answered, res.Accepted = answered, accept
	if !answered {
		fmt.Fprintln(out, "\n[AVISO] Grafos não configurados (sem resposta). Rode makercycle -setup novamente para habilitá-los.")
		return res, nil
	}

	existing := map[string]string{}
	if data, err := os.ReadFile(envPath); err == nil {
		existing = projectsetup.ParseEnvContent(string(data))
	}

	updates := map[string]string{}
	apply := func(enabled bool, flagKey string, values map[string]string) {
		if enabled {
			for k, v := range values {
				updates[k] = v
			}
			return
		}
		if _, ok := existing[flagKey]; !ok {
			updates[flagKey] = "false"
		}
	}

	if accept {
		res.CodeGraph = EnsureCodeGraph(out, deps)
		res.Graphify = EnsureGraphify(out, deps)
	} else {
		fmt.Fprintln(out, "[GRAFOS] Grafos desabilitados. Rode makercycle -setup novamente para habilitá-los.")
	}
	apply(res.CodeGraph, "MC_GRAPH_ENABLED", CodeGraphEnvValues())
	apply(res.Graphify, "MC_KNOWLEDGE_GRAPH_ENABLED", GraphifyEnvValues())

	if len(updates) > 0 {
		if err := projectsetup.WriteProjectEnv(envPath, updates); err != nil {
			return res, fmt.Errorf("gravando configuração dos grafos: %w", err)
		}
	}
	return res, nil
}
