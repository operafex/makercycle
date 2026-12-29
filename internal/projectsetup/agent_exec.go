package projectsetup

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/runlog"
)

func agentLabel(a core.AgentBinding) string {
	stage := a.Label
	if a.Stage != "" {
		stage = a.Label + ": " + a.Stage
	}
	return fmt.Sprintf("%s — %s | %s", stage, a.Alias, a.Model)
}

// runAgent executa o agente preservando a assinatura legada (utilizada no setup da Etapa 0 e testes legados).
func RunAgent(agent core.AgentBinding, prompt string, tryJSON bool) (core.TokenStats, error) {
	mode, err := ResolveAuthMode(os.Getenv("MC_AUTH_MODE"))
	if err != nil {
		mode = AuthModeAPIKey
	}
	res := RunAgentStep(agent, prompt, tryJSON, mode, LoadOmniRouteConfig(os.Getenv))
	return res.Stats, res.Err
}

// PromptSuffix é acrescentado ao prompt de todas as etapas (usado pelo ciclo de uma alternativa na comparação).
var PromptSuffix string

// runAgentStep executa uma etapa de agente com telemetria, fallback OmniRoute e registro limpo de logs.
func RunAgentStep(agent core.AgentBinding, prompt string, tryJSON bool, authMode string, omni OmniRouteConfig) AgentResult {
	runner := func(a core.AgentBinding, env []string, p string, tj bool) (core.TokenStats, string, error) {
		label := agentLabel(a)
		start := time.Now()
		runlog.LogBlock("PROMPT ENVIADO — "+label, p)
		stats, text, err := runAgentCore(a, label, p, tj, env)
		runlog.LogBlock("RESPOSTA RECEBIDA — "+label, text)
		runlog.LogEvent("%s concluído em %s (erro: %v)", label, core.FormatElapsed(time.Since(start)), err)
		return stats, text, err
	}
	runlog.HoldIfInterrupted()
	prompt += PromptSuffix
	res := RunAgentWithFallback(agent, prompt, tryJSON, authMode, omni, os.Environ(), runner, YellowWriter(os.Stdout))
	runlog.HoldIfInterrupted()
	return res
}

func runAgentCore(agent core.AgentBinding, label, prompt string, tryJSON bool, env []string) (core.TokenStats, string, error) {
	if env == nil {
		// Nunca deixar o subprocesso herdar o ambiente cru: aplica a mesma montagem de autenticação.
		env = AgentEnvFromProcess()
	}
	baseArgs := []string{}
	if strings.TrimSpace(agent.Model) != "" {
		baseArgs = append(baseArgs, "--model", agent.Model)
	}
	baseArgs = append(baseArgs, strings.Fields(agent.Args)...)
	baseArgs = append(baseArgs, "-p", prompt)

	// A saída do agente é sempre capturada (nunca transmitida ao vivo) enquanto o spinner redesenha a linha;
	// ela só é impressa depois que o spinner limpa a linha.
	run := func(args []string) (out string, err error) {
		core.WithSpinner(label, func() { out, err = execCaptureEnv(agent.Bin, args, env) })
		return out, err
	}

	if tryJSON {
		jsonArgs := append(append([]string{}, baseArgs...), "--output-format", "json")
		rawOut, err := run(jsonArgs)
		if err == nil {
			// Comando executou com sucesso: NUNCA reexecutar (evita trabalho duplicado e efeitos colaterais).
			text, stats, hasUsage, ok := core.ParseJSONUsage(rawOut)
			if !ok || text == "" {
				text = rawOut
			}
			fmt.Println(text)
			if !ok || !hasUsage {
				stats = core.ExtractOrEstimateTokens(prompt, text)
			}
			return stats, text, nil
		}
		if !isUnsupportedFlagError(rawOut) {
			// Falha real do agente (não é incompatibilidade de flag): não reexecutar.
			fmt.Print(rawOut)
			return core.ExtractOrEstimateTokens(prompt, rawOut), rawOut, err
		}
		// Flag --output-format não suportada pelo binário: fallback único para modo texto.
		runlog.LogEvent("%s: --output-format não suportado; fallback único para modo texto", label)
	}

	rawOut, err := run(baseArgs)
	fmt.Print(rawOut)
	return core.ExtractOrEstimateTokens(prompt, rawOut), rawOut, err
}

var unsupportedFlagRe = regexp.MustCompile(`(?i)(unknown|unrecognized|invalid|unexpected)\s+(option|flag|argument)|flag provided but not defined|no such option`)

func isUnsupportedFlagError(output string) bool {
	return unsupportedFlagRe.MatchString(output)
}

// execCaptureEnv executa o comando capturando stdout+stderr (sem escrever no console), permitindo passar variáveis de ambiente customizadas.
func execCaptureEnv(bin string, args, env []string) (string, error) {
	cmd := exec.Command(bin, args...)
	if env != nil {
		cmd.Env = env
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

// execCapture executa o comando capturando stdout+stderr (sem escrever no console).
func ExecCapture(bin string, args []string) (string, error) {
	return execCaptureEnv(bin, args, AgentEnvFromProcess())
}

// agentEnvFromProcess monta o ambiente do subprocesso a partir de os.Environ() (já com models.env/project.env carregados)
// usando o modo de autenticação configurado.
func AgentEnvFromProcess() []string {
	mode, err := ResolveAuthMode(os.Getenv("MC_AUTH_MODE"))
	if err != nil {
		mode = AuthModeAPIKey
	}
	return BuildAgentEnv(os.Environ(), mode, LoadOmniRouteConfig(os.Getenv), false)
}

func RunShellCommand(command string) (string, error) {
	cmd := exec.Command("sh", "-c", command)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}
