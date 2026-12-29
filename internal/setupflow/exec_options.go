package setupflow

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/knowledge"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
)

// ExecOptionsConfig configura o passo "Execução".
type ExecOptionsConfig struct {
	EnvPath, ModelsEnvPath string
	Greenfield, AssumeYes  bool
	Flags                  map[string]bool
	Metrics                ProjectMetrics
	Git                    GitStatus
	ForbiddenDirs          []string
	Deps                   GraphInstallerDeps
	Timeout                time.Duration
}

// ExecOptionsResult resume o passo.
type ExecOptionsResult struct {
	Saved    bool
	Warnings []string
}

const (
	execQuestion   = "Aceitar? [S/n/e]  (Enter ou S: salvar | e: editar uma a uma | n: configurar depois): "
	execGreenfield = "[EXECUÇÃO] Projeto novo: grafos e worktree ficam para depois (uma dica aparece quando o projeto crescer)"
	execDeclined   = "[EXECUÇÃO] Nada foi alterado. Para configurar depois: makercycle -setup"
	execExhausted  = "[AVISO] Sem resposta válida: nada foi gravado nem instalado"
)

var execKeys = []string{keyWorktree, keyApply, keyGraph, keyKnowledge, keyForbidden}

func isOneOf(answer string, accepted ...string) bool {
	for _, a := range accepted {
		if strings.EqualFold(answer, a) {
			return true
		}
	}
	return false
}

func readEnvFile(path string) (map[string]string, error) {
	if !projectsetup.IsFile(path) {
		return map[string]string{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("lendo %s: %w", path, err)
	}
	return projectsetup.ParseEnvContent(string(data)), nil
}

func allExecConfigured(env map[string]string) bool {
	for _, k := range execKeys {
		v, ok := env[k]
		if !ok || v == "" && k != keyForbidden {
			return false
		}
	}
	return true
}

func currentExecLine(env map[string]string) string {
	forbidden := env[keyForbidden]
	if forbidden == "" {
		forbidden = "nenhum"
	}
	return fmt.Sprintf("[EXECUÇÃO] atual: worktree=%s | aplicar=%s | CodeGraph=%s | Graphify=%s | proibidos=%s",
		yesNo(env[keyWorktree]), yesNo(env[keyApply]), yesNo(env[keyGraph]), yesNo(env[keyKnowledge]), forbidden)
}

// RunExecOptions propõe a configuração de execução, grava o que for aceito e provisiona os grafos.
// Só devolve erro em falha de leitura ou gravação.
func RunExecOptions(reader *bufio.Reader, out io.Writer, cfg ExecOptionsConfig) (ExecOptionsResult, error) {
	var res ExecOptionsResult
	if cfg.Greenfield {
		fmt.Fprintln(out, execGreenfield)
		if len(cfg.Flags) == 0 {
			return res, nil
		}
		updates := map[string]string{}
		for k, v := range cfg.Flags {
			updates[k] = fmt.Sprint(v)
		}
		if _, err := projectsetup.UpdateProjectEnv(cfg.EnvPath, updates); err != nil {
			return res, err
		}
		res.Saved = true
		fmt.Fprintln(out, "[EXECUÇÃO] Opções definidas por flag foram salvas.")
		return res, nil
	}

	current, err := readEnvFile(cfg.EnvPath)
	if err != nil {
		return res, err
	}
	if len(cfg.Flags) == 0 && allExecConfigured(current) {
		fmt.Fprintln(out, currentExecLine(current))
		if cfg.AssumeYes {
			return res, nil
		}
		answer, _ := projectsetup.AskValid(reader, out, "Alterar? [s/N]: ", "s ou n", cfg.Timeout,
			func(a string) bool { return isOneOf(a, "", "s", "n") })
		if !strings.EqualFold(answer, "s") {
			return res, nil
		}
	}

	in := ExecInputs{Metrics: cfg.Metrics, Git: cfg.Git, ForbiddenDirs: cfg.ForbiddenDirs, Current: current, Flags: cfg.Flags,
		HasBinary: func(bin string) bool {
			_, err := cfg.Deps.LookPath(bin)
			return err == nil
		}}
	opts := ProposeExecOptions(in)
	proposal := FormatExecProposal(in, opts)
	fmt.Fprint(out, "\n"+proposal)
	runlog.LogBlock("PROPOSTA DE EXECUÇÃO", proposal)

	values := map[string]string{}
	for _, o := range opts {
		values[o.Key] = o.Value
	}
	if !cfg.AssumeYes {
		answer, outcome := projectsetup.AskValid(reader, out, execQuestion, "S, n ou e", cfg.Timeout,
			func(a string) bool { return isOneOf(a, "", "s", "n", "e") })
		switch {
		case outcome == projectsetup.AskNoAnswer || strings.EqualFold(answer, "n"):
			fmt.Fprintln(out, execDeclined)
			return res, nil
		case outcome == projectsetup.AskExhausted:
			fmt.Fprintln(out, execExhausted)
			fmt.Fprintln(out, execDeclined)
			return res, nil
		case strings.EqualFold(answer, "e"):
			if !editExecOptions(reader, out, cfg.Timeout, opts, values) {
				fmt.Fprintln(out, execDeclined)
				return res, nil
			}
		}
	}
	return saveExecOptions(out, cfg, current, values)
}

// editExecOptions pergunta opção por opção. false = sem resposta ou três inválidas no meio (nada deve
// ser gravado).
func editExecOptions(reader *bufio.Reader, out io.Writer, timeout time.Duration, opts []ExecOption, values map[string]string) bool {
	for _, o := range opts {
		if o.Key == keyApply && values[keyWorktree] != "true" {
			values[keyApply] = "false"
			continue
		}
		value := values[o.Key]
		if o.Key == keyForbidden {
			shown := value
			if shown == "" {
				shown = "nenhum"
			}
			answer, outcome := projectsetup.AskValid(reader, out,
				fmt.Sprintf("%s (atual: %s) [Enter = mantém, - limpa, ou lista separada por vírgulas]: ", o.Label, shown),
				"caminhos relativos, sem a raiz, sem globs e sem \"..\"", timeout, validForbiddenAnswer)
			switch {
			case outcome == projectsetup.AskNoAnswer:
				return false
			case outcome == projectsetup.AskExhausted:
				fmt.Fprintln(out, execExhausted)
				return false
			case answer == "-":
				values[o.Key] = ""
			case answer != "":
				values[o.Key] = answer
			}
			continue
		}
		answer, outcome := projectsetup.AskValid(reader, out,
			fmt.Sprintf("%s? (%s) [Enter = mantém %s; s ou n]: ", o.Label, o.Reason, yesNo(value)), "s ou n", timeout,
			func(a string) bool { return isOneOf(a, "", "s", "n") })
		switch {
		case outcome == projectsetup.AskNoAnswer:
			return false
		case outcome == projectsetup.AskExhausted:
			fmt.Fprintln(out, execExhausted)
			return false
		case strings.EqualFold(answer, "s"):
			values[o.Key] = "true"
		case strings.EqualFold(answer, "n"):
			values[o.Key] = "false"
		}
	}
	if values[keyWorktree] != "true" {
		values[keyApply] = "false"
	}
	return true
}

func validForbiddenAnswer(answer string) bool {
	if answer == "" || answer == "-" {
		return true
	}
	if strings.Contains(answer, `"`) {
		return false
	}
	_, err := knowledge.ResolveForbiddenPaths(func(string) string { return answer })
	return err == nil
}

// hasCustomGraphBin informa se o usuário já ligou o grafo com um binário próprio, que não deve ser tocado.
func hasCustomGraphBin(env map[string]string, enabledKey, binKey, standard string) bool {
	bin := env[binKey]
	return strings.EqualFold(env[enabledKey], "true") && bin != "" && bin != standard
}

func saveExecOptions(out io.Writer, cfg ExecOptionsConfig, current, values map[string]string) (ExecOptionsResult, error) {
	var res ExecOptionsResult
	updates := map[string]string{}
	for k, v := range values {
		updates[k] = v
	}
	provision := func(name, enabledKey, binKey, standard, url string, env map[string]string, ensure func(io.Writer, GraphInstallerDeps) bool) {
		if updates[enabledKey] != "true" || hasCustomGraphBin(current, enabledKey, binKey, standard) {
			return
		}
		if !ensure(out, cfg.Deps) {
			updates[enabledKey] = "false"
			msg := fmt.Sprintf("%s ficou desligado. Instale (%s) e rode makercycle -setup de novo", name, url)
			fmt.Fprintf(out, "[AVISO] %s\n", msg)
			res.Warnings = append(res.Warnings, msg)
			return
		}
		for k, v := range env {
			updates[k] = v
		}
	}
	provision("CodeGraph", keyGraph, "MC_GRAPH_BIN", "codegraph", CodeGraphManualURL, CodeGraphEnvValues(), EnsureCodeGraph)
	provision("Graphify", keyKnowledge, "MC_KNOWLEDGE_GRAPH_BIN", "makercycle", GraphifyManualURL, GraphifyEnvValues(), EnsureGraphify)

	if _, err := projectsetup.UpdateProjectEnv(cfg.EnvPath, updates); err != nil {
		return res, err
	}
	res.Saved = true
	fmt.Fprintln(out, "[EXECUÇÃO] Configuração salva em "+cfg.EnvPath)

	models, err := projectsetup.MergeEnvLayers([]string{cfg.ModelsEnvPath}, nil)
	if err != nil {
		fmt.Fprintf(out, "[AVISO] %v\n", err)
	}
	for _, k := range execKeys {
		if v := models[k]; v != "" && v != updates[k] {
			msg := fmt.Sprintf("%s=%q em %s vence o project.env e anula a escolha; remova a linha", k, v, cfg.ModelsEnvPath)
			fmt.Fprintf(out, "[AVISO] %s\n", msg)
			res.Warnings = append(res.Warnings, msg)
		}
	}
	return res, nil
}
