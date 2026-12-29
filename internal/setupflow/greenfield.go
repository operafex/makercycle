package setupflow

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
)

// GitStatus descreve o git do diretório. Nested = o diretório pertence a um repositório de nível acima.
type GitStatus struct{ Available, Repo, HasHead, Nested bool }

// GitSetupResult resume o passo de git. Pending explica o que ficou por fazer.
type GitSetupResult struct {
	Initialized, Committed bool
	Pending                string
}

// InitialContextMarker marca o PROJECT_CONTEXT.md escrito sem o SCOUT.
const InitialContextMarker = "<!-- makercycle:context=inicial -->"

const gitTimeout = 30 * time.Second

const initialCommitMessage = "chore: configuração inicial do makercycle"

const gitUnavailable = "worktree, mapa de impacto e caminhos proibidos ficam indisponíveis até haver um commit"

func gitOutput(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// InspectGit observa o git de dir sem alterar nada.
func InspectGit(dir string) GitStatus {
	var st GitStatus
	if _, err := exec.LookPath("git"); err != nil {
		return st
	}
	st.Available = true
	top, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return st
	}
	st.Repo = true
	resolve := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		return p
	}
	st.Nested = resolve(top) != resolve(dir)
	_, headErr := gitOutput(dir, "rev-parse", "--verify", "-q", "HEAD")
	st.HasHead = headErr == nil
	return st
}

// RunGitSetup cria o repositório e o primeiro commit (só com .gitignore, project.env e .gitkeep) quando
// faltam. Sem reader (-yes) não pergunta. Falha de git é aviso e pendência, nunca erro.
func RunGitSetup(reader *bufio.Reader, out io.Writer, docsDir string, timeout time.Duration) GitSetupResult {
	var res GitSetupResult
	pending := func(msg string) GitSetupResult {
		res.Pending = msg
		fmt.Fprintf(out, "[AVISO] %s\n", msg)
		return res
	}
	st := InspectGit(".")
	switch {
	case !st.Available:
		return pending("git não está no PATH: " + gitUnavailable)
	case st.Repo && st.Nested:
		fmt.Fprintln(out, "[GIT] Este diretório faz parte de outro repositório git; nenhum repositório novo foi criado.")
		return res
	case st.Repo && st.HasHead:
		fmt.Fprintln(out, "[GIT] Repositório git pronto.")
		return res
	}

	question := "[GIT] Este diretório não é um repositório git. O makercycle usa o git para isolar execuções, conferir o que mudou e mapear impacto. " +
		"Criar agora (git init) e fazer o primeiro commit com o .gitignore e a configuração do projeto? [S/n]: "
	if st.Repo {
		question = "[GIT] O repositório ainda não tem commits. Fazer o primeiro commit com o .gitignore e a configuração do projeto? [S/n]: "
	}
	if reader == nil {
		fmt.Fprintln(out, "[GIT] -yes: preparando o repositório e o primeiro commit")
	} else {
		answer, outcome := projectsetup.AskValid(reader, out, question, "S ou n", timeout,
			func(a string) bool { return isOneOf(a, "", "s", "n") })
		if outcome != projectsetup.AskAnswered {
			fmt.Fprintln(out, "[GIT] Sem resposta válida: assumindo o padrão (sim)")
		}
		if strings.EqualFold(answer, "n") {
			return pending("Sem commit, " + gitUnavailable + " (git init e faça o primeiro commit)")
		}
	}

	if !st.Repo {
		if _, err := gitOutput(".", "init", "-q"); err != nil {
			return pending(err.Error())
		}
		res.Initialized = true
	}
	if err := projectsetup.EnsureProjectGitignore(".", docsDir); err != nil {
		return pending("não foi possível preparar o .gitignore: " + err.Error())
	}
	if _, err := projectsetup.EnsureDocsGitkeeps(docsDir); err != nil {
		return pending("não foi possível criar as pastas de docs: " + err.Error())
	}
	files, err := initialCommitFiles(out, docsDir)
	if err != nil {
		return pending("primeiro commit não feito: " + err.Error())
	}

	for _, ident := range []string{"GIT_AUTHOR_IDENT", "GIT_COMMITTER_IDENT"} {
		if _, err := gitOutput(".", "-c", "user.useConfigOnly=true", "var", ident); err != nil {
			return pending(fmt.Sprintf("Primeiro commit não feito: falta a identidade do git. Rode: git config user.name \"Seu Nome\" && "+
				"git config user.email voce@exemplo.com && git add %s && git commit", strings.Join(files, " ")))
		}
	}
	if _, err := gitOutput(".", append([]string{"add", "--"}, files...)...); err != nil {
		return pending("primeiro commit não feito: " + err.Error())
	}
	if _, err := gitOutput(".", append([]string{"commit", "-q", "-m", initialCommitMessage, "--only", "--"}, files...)...); err != nil {
		return pending("primeiro commit não feito: " + err.Error())
	}
	res.Committed = true
	fmt.Fprintf(out, "[GIT] Primeiro commit criado com %s\n", strings.Join(files, ", "))
	return res
}

// initialCommitFiles lista os arquivos do primeiro commit: nunca os ignorados pelo git nem um project.env
// com chave de API.
func initialCommitFiles(out io.Writer, docsDir string) ([]string, error) {
	candidates := []string{".gitignore", projectsetup.ProjectEnvPath}
	for _, sub := range []string{"demands", "logs", "references", "comparisons"} {
		candidates = append(candidates, filepath.ToSlash(filepath.Join(docsDir, sub, ".gitkeep")))
	}
	var files []string
	for _, f := range candidates {
		if !projectsetup.IsFile(f) {
			continue
		}
		if _, err := gitOutput(".", "check-ignore", "-q", "--", f); err == nil {
			continue
		}
		if f == projectsetup.ProjectEnvPath {
			env, err := projectsetup.MergeEnvLayers([]string{f}, nil)
			if err != nil {
				return nil, err
			}
			if names := apiKeyNamesIn(env); len(names) > 0 {
				fmt.Fprintf(out, "[AVISO] %s tem chaves de API (%s) e ficou fora do commit; mova-as para %s\n",
					f, strings.Join(names, ", "), projectsetup.SecretsEnvPath)
				continue
			}
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		return nil, errors.New("nenhum arquivo para commitar")
	}
	return files, nil
}

func apiKeyNamesIn(env map[string]string) []string {
	var names []string
	for _, k := range projectsetup.SecretKeyNames() {
		if env[k] != "" {
			names = append(names, k)
		}
	}
	return names
}

func orUndefined(s string) string {
	if strings.TrimSpace(s) == "" {
		return "a definir"
	}
	return s
}

// WriteInitialContext escreve o PROJECT_CONTEXT.md de projeto novo, sem LLM. Um existente nunca é sobrescrito.
func WriteInitialContext(docsDir string, stack core.StackConfig, database string) (bool, error) {
	path := filepath.Join(docsDir, "PROJECT_CONTEXT.md")
	if _, err := os.Lstat(path); err == nil {
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		return false, err
	}
	content := fmt.Sprintf(`%s
# Contexto do Projeto

## Visão geral

Este é um projeto novo, sem código. Este contexto é inicial; o `+"`makercycle -setup`"+` o substitui quando houver código.

## Stack e banco de dados

- Stack: %s
- Banco de dados: %s

## Comandos

- Build: %s
- Teste: %s
- Lint: %s

## Estrutura

- `+"`%[7]s/demands/`"+`, `+"`%[7]s/logs/`"+` e `+"`%[7]s/references/`"+`: demandas, logs e referências.
- `+"`.makercycle/`"+`: configuração e estado do ciclo.

## Convenções

- A definir. Registre aqui o que o código do projeto deve seguir.
`, InitialContextMarker, orUndefined(stack.Name), orUndefined(projectsetup.DatabaseLabel(database)),
		orUndefined(stack.TypeCmd), orUndefined(stack.TestCmd), orUndefined(stack.LintCmd), filepath.ToSlash(docsDir))
	if err := core.WriteFileAtomic(path, []byte(content), 0o644); err != nil {
		return false, err
	}
	return true, core.EnsureDocsStructureSection(path, docsDir)
}

// HasInitialContext informa se o PROJECT_CONTEXT.md ainda é o inicial.
func HasInitialContext(docsDir string) bool {
	data, err := os.ReadFile(filepath.Join(docsDir, "PROJECT_CONTEXT.md"))
	return err == nil && strings.Contains(string(data), InitialContextMarker)
}

// FirstTaskCommand monta a primeira demanda de um projeto novo, pronta para copiar.
func FirstTaskCommand(stackName, database string) string {
	command, subject := "makercycle", "em "+stackName
	if stackName == "" {
		command, subject = "makercycle -select-stack", "do projeto"
	}
	if database != "" && database != projectsetup.DatabaseNone {
		subject += " com " + projectsetup.DatabaseLabel(database)
	}
	return fmt.Sprintf(`%s -task "Criar a estrutura inicial %s: um exemplo funcional e um teste de fumaça"`, command, subject)
}
