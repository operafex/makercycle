package projectsetup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"github.com/operafex/makercycle/internal/core"
)

// ErrStackNotSelected indica que não há comando de testes para rodar o ciclo.
var ErrStackNotSelected = errors.New("nenhuma stack escolhida: rode makercycle -select-stack num terminal ou defina MC_STACK_NAME e MC_TEST_CMD em " + ProjectEnvPath)

const stackConfirmPrompt = "Confirmar esta stack como padrão do projeto? [S/n] (ou digite 'p' para personalizar): "

// chooseCandidate pergunta qual stack usar entre os candidatos. custom=true pede o menu de presets.
func chooseCandidate(reader *bufio.Reader, out io.Writer, cands []StackCandidate) (index int, custom bool) {
	if len(cands) == 1 {
		c := cands[0]
		fmt.Fprintf(out, "[STACK] Detectada: %s (%s) | testes: %s\n", c.Stack.Name, c.Source, testLabel(c.Stack))
		answer, outcome := AskValid(reader, out, stackConfirmPrompt, "S, n ou p", DefaultPromptTimeout, func(a string) bool {
			switch a {
			case "", "S", "s", "n", "N", "p", "P":
				return true
			}
			return false
		})
		if outcome != AskAnswered {
			fmt.Fprintf(out, "[AVISO] Sem resposta válida: usando a stack detectada (%s)\n", c.Stack.Name)
		}
		return 0, answer != "" && !strings.EqualFold(answer, "s")
	}

	fmt.Fprintln(out, "[STACK] Mais de uma stack detectada:")
	for i, c := range cands {
		fmt.Fprintf(out, "  [%d] %s (%s) | testes: %s\n", i+1, c.Stack.Name, c.Source, testLabel(c.Stack))
	}
	prompt := fmt.Sprintf("Qual é a stack principal? (1-%d, ou 'p' para personalizar) [Enter = 1]: ", len(cands))
	answer, outcome := AskValid(reader, out, prompt, fmt.Sprintf("1 a %d ou p", len(cands)), DefaultPromptTimeout, func(a string) bool {
		if a == "" || strings.EqualFold(a, "p") {
			return true
		}
		n, err := strconv.Atoi(a)
		return err == nil && n >= 1 && n <= len(cands)
	})
	if outcome != AskAnswered {
		fmt.Fprintf(out, "[AVISO] Sem resposta válida: usando a stack detectada (%s)\n", cands[0].Stack.Name)
	}
	if strings.EqualFold(answer, "p") {
		return 0, true
	}
	if n, err := strconv.Atoi(answer); err == nil {
		return n - 1, false
	}
	return 0, false
}

func testLabel(s core.StackConfig) string {
	if s.TestCmd == "" {
		return "a definir"
	}
	return s.TestCmd
}

// ConfirmSetupStack pede confirmação da stack detectada no -setup/-init e grava a escolha em project.env.
// Sem stack detectada abre o menu de presets (Enter/EOF = pular: só as chaves de documentação são gravadas).
func ConfirmSetupStack(reader *bufio.Reader, out io.Writer, envPath, root, docsDir, existingDocs string) (core.StackConfig, bool, error) {
	updates := map[string]string{
		"MC_DOCS_DIR":      docsDir,
		"MC_EXISTING_DOCS": existingDocs,
	}
	skip := func() (core.StackConfig, bool, error) {
		_, err := UpdateProjectEnv(envPath, updates)
		return core.StackConfig{}, false, err
	}

	cands := DetectStackCandidates(root)
	var chosen core.StackConfig
	buildCmd, chosenIndex, custom := "", -1, len(cands) == 0
	if !custom {
		index, wantsCustom := chooseCandidate(reader, out, cands)
		custom, chosen, chosenIndex = wantsCustom, cands[index].Stack, index
	}
	if custom {
		preset, picked, err := SelectStackPreset(reader, out)
		if err != nil {
			return core.StackConfig{}, false, err
		}
		switch {
		case picked:
			chosen, buildCmd, chosenIndex = preset.StackConfig(), preset.BuildCmd, -1
			updates["MC_BUILD_CMD"] = buildCmd
		case len(cands) == 0:
			return skip()
		}
	}

	if chosen.TestCmd == "" {
		cmd, outcome := AskValid(reader, out, "Comando de testes (MC_TEST_CMD, obrigatório): ", "um comando, sem aspas duplas", DefaultPromptTimeout,
			func(a string) bool { return a != "" && !strings.Contains(a, `"`) })
		if outcome != AskAnswered {
			fmt.Fprintln(out, "[AVISO] Sem comando de testes, a stack fica para depois. Para escolher: makercycle -select-stack")
			return skip()
		}
		chosen.TestCmd = cmd
	}

	for k, v := range StackEnvValues(chosen) {
		updates[k] = v
	}
	if len(cands) > 1 {
		var others []string
		for i, c := range cands {
			if i != chosenIndex {
				others = append(others, c.Stack.Name)
			}
		}
		updates["MC_STACK_ALTERNATIVES"] = strings.Join(others, ", ")
	}
	if _, err := UpdateProjectEnv(envPath, updates); err != nil {
		return core.StackConfig{}, false, err
	}
	fmt.Fprintf(out, "[STACK] Stack salva como padrão do projeto: %s\n", chosen.Name)
	for _, w := range CheckStackBinaries(chosen, exec.LookPath) {
		fmt.Fprintln(out, w)
	}
	return chosen, true, nil
}

// ResolveRunStack resolve a stack de uma rodada do MakerCycle: usa project.env em silêncio quando válido
// (e forceSelect é falso); caso contrário abre o menu e salva a escolha.
func ResolveRunStack(reader *bufio.Reader, out io.Writer, envPath string, forceSelect bool) (core.StackConfig, error) {
	if !forceSelect {
		if s, err := LoadProjectStack(envPath); err == nil {
			fmt.Fprintf(out, "[INFO] Stack do projeto: %s (via project.env)\n", s.Name)
			return s, nil
		}
	}
	s, err := SelectStack(reader, out, envPath)
	if err != nil {
		return core.StackConfig{}, err
	}
	if err := WriteProjectEnv(envPath, StackEnvValues(s)); err != nil {
		fmt.Fprintf(out, "[AVISO] Não foi possível salvar a stack em %s: %v\n", envPath, err)
	}
	return s, nil
}

// SelectStack abre o menu único de stacks: a do projeto (se houver), os presets e a personalizada.
func SelectStack(reader *bufio.Reader, out io.Writer, envPath string) (core.StackConfig, error) {
	current, err := LoadProjectStack(envPath)
	have := err == nil
	if !have {
		fmt.Fprintf(out, "[AVISO] Não foi possível carregar a stack do projeto (motivo: %v). Por favor, selecione manualmente:\n", err)
		if detected, ok := DetectStack("."); ok && detected.TestCmd != "" {
			current, have = detected, true
		}
	}

	offset := 0
	fmt.Fprintln(out, "\nQual stack deve ser utilizada nesta execução?")
	if have {
		offset = 1
		fmt.Fprintf(out, "  [1] Projeto Atual (Auto-detectado): %s\n", current.Name)
	}
	printPresets(out, offset)
	total := offset + len(StackPresets) + 1
	prompt := fmt.Sprintf("Escolha uma opção (1-%d): ", total)
	if have {
		prompt = fmt.Sprintf("Escolha uma opção (1-%d) [Enter = 1]: ", total)
	}
	answer, outcome := AskValid(reader, out, prompt, fmt.Sprintf("1 a %d", total), DefaultPromptTimeout, func(a string) bool {
		if a == "" {
			return have
		}
		n, err := strconv.Atoi(a)
		return err == nil && n >= 1 && n <= total
	})

	fallback := func() (core.StackConfig, error) {
		if !have {
			return core.StackConfig{}, ErrStackNotSelected
		}
		fmt.Fprintf(out, "[AVISO] Sem resposta válida: usando a stack do projeto (%s)\n", current.Name)
		return current, nil
	}
	if outcome != AskAnswered {
		return fallback()
	}
	n, _ := strconv.Atoi(answer)
	switch {
	case answer == "" || have && n == 1:
		return current, nil
	case n-offset <= len(StackPresets):
		return StackPresets[n-offset-1].StackConfig(), nil
	}
	preset, picked, err := promptCustomPreset(reader, out)
	if err != nil {
		return core.StackConfig{}, err
	}
	if !picked {
		return fallback()
	}
	return preset.StackConfig(), nil
}
