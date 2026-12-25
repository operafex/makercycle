package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
)

// Índice do grafo ligado ao HEAD do git e geração do mapa de impacto (PRD 2 v2.1, L2/L3/L4).
// As dependências externas são injetadas (impactDeps); o `fatal` fica no main.

type graphRunner func(ctx context.Context, bin string, args []string) ([]byte, error)

type impactDeps struct {
	LookPath       func(string) (string, error)
	Run            graphRunner
	Shell          func(command string) (string, error)
	GitHead        func() (string, error)
	GitDirty       func() (bool, error)
	FileExists     func(string) bool
	ExtractTargets func(task string) ([]string, error) // passo inicial do PLANNER; nil = só determinístico
	Now            func() time.Time
}

type impactStatus int

const (
	impactSkipped   impactStatus = iota // sem IMPACT.md (desligado ou degradado)
	impactGenerated                     // IMPACT.md pronto para gravar
)

type impactReport struct {
	Head, GraphBin, GraphVersion                              string
	Targets, Candidates, Callers, Dependents, Tests, Warnings []string
	GeneratedAt                                               time.Time
}

type impactOutcome struct {
	Status    impactStatus
	Report    impactReport
	Warnings  []string // avisos para console/log (degradação e falhas por alvo)
	Duration  time.Duration
	Reindexed bool
}

var (
	errGraphIndexStale    = errors.New("índice do grafo desatualizado")
	errGraphReindexFailed = errors.New("falha ao reindexar o grafo")
)

const impactSkipSuffix = "; seguindo sem o IMPACT.md"

// checkGraphIndex informa se o índice é fresco: carimbo igual ao HEAD e árvore limpa.
func checkGraphIndex(stamp, head string, dirty bool) bool {
	return head != "" && strings.TrimSpace(stamp) == head && !dirty
}

func readGraphIndexStamp(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func writeGraphIndexStamp(path, head string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return core.WriteFileAtomic(path, []byte(head+"\n"), 0o644)
}

// gitDirtyArgs monta o `git status` que ignora .makercycle/, o diretório de docs e qualquer .md: Markdown
// pertence ao índice do Graphify (PRD 3, G1/G3) e não deve forçar a reindexação do CodeGraph.
func gitDirtyArgs(docsDir string) []string {
	return []string{"status", "--porcelain", "--untracked-files=normal", "--", ".", ":(exclude).makercycle", ":(exclude)" + docsDir, ":(exclude)*.md"}
}

func gitHeadCommit() (string, error) {
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func gitWorkspaceDirty(docsDir string) (bool, error) {
	out, err := exec.Command("git", gitDirtyArgs(docsDir)...).Output()
	if err != nil {
		return false, fmt.Errorf("git status: %w", err)
	}
	return strings.TrimSpace(string(out)) != "", nil
}

// graphMaxOutputBytes limita a saída capturada da CLI do grafo (evita exaustão de memória).
const graphMaxOutputBytes = 20 * 1024 * 1024

var errGraphOutputTooLarge = errors.New("saída da CLI do grafo excede o limite de 20 MiB")

// limitedBuffer grava até `limit` bytes; ao exceder, devolve erro, o que encerra a cópia do processo filho.
type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		b.exceeded = true
		return 0, errGraphOutputTooLarge
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) Bytes() []byte  { return b.buf.Bytes() }
func (b *limitedBuffer) String() string { return b.buf.String() }

// execGraphRunner executa a CLI do grafo e devolve só o stdout (o stderr vai para o erro).
func execGraphRunner(ctx context.Context, bin string, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	stdout := &limitedBuffer{limit: graphMaxOutputBytes}
	stderr := &limitedBuffer{limit: graphMaxOutputBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if stdout.exceeded {
			return nil, errGraphOutputTooLarge
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

func newImpactDeps(docsDir string) impactDeps {
	return impactDeps{
		LookPath:   exec.LookPath,
		Run:        execGraphRunner,
		Shell:      projectsetup.RunShellCommand,
		GitHead:    gitHeadCommit,
		GitDirty:   func() (bool, error) { return gitWorkspaceDirty(docsDir) },
		FileExists: projectsetup.IsFile,
		Now:        time.Now,
	}
}

func mergeSorted(lists ...[]string) []string {
	set := map[string]bool{}
	for _, l := range lists {
		for _, p := range l {
			set[p] = true
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// generateImpact valida o índice, define os alvos e consulta o grafo uma vez por alvo.
// Degradações (binário ausente, sem git, falha de consulta) viram aviso + impactSkipped;
// índice obsoleto sem reindexação e falha de reindexação são erros (o main aborta).
func generateImpact(ctx context.Context, cfg graphConfig, task string, deps impactDeps) (impactOutcome, error) {
	start := deps.Now()
	if !cfg.Enabled {
		return impactOutcome{Status: impactSkipped}, nil
	}
	out := impactOutcome{Status: impactSkipped}
	skip := func(msg string) (impactOutcome, error) {
		out.Warnings = append(out.Warnings, msg+impactSkipSuffix)
		out.Duration = deps.Now().Sub(start)
		return out, nil
	}

	if cfg.Bin == "" {
		return skip(graphBinEnvKey + " não configurado")
	}
	if _, err := deps.LookPath(cfg.Bin); err != nil {
		return skip(fmt.Sprintf("binário do grafo %q não encontrado no PATH", cfg.Bin))
	}
	head, err := deps.GitHead()
	if err != nil || head == "" {
		if err == nil {
			err = errors.New("HEAD vazio")
		}
		return skip(fmt.Sprintf("não foi possível ler o HEAD do git (%v)", err))
	}

	dirty, err := deps.GitDirty()
	if err != nil {
		dirty = true
	}
	stamp := readGraphIndexStamp(cfg.StampPath)
	if !checkGraphIndex(stamp, head, dirty) {
		if cfg.IndexCmd == "" {
			shown := stamp
			if shown == "" {
				shown = "ausente"
			}
			return out, fmt.Errorf("%w (HEAD %s, carimbo %s): configure %s em .makercycle/config/project.env "+
				"ou reindexe o grafo e grave o HEAD com: git rev-parse HEAD > %s",
				errGraphIndexStale, head, shown, graphIndexCmdEnvKey, cfg.StampPath)
		}
		if _, err := deps.Shell(cfg.IndexCmd); err != nil {
			return out, fmt.Errorf("%w: %s: %v", errGraphReindexFailed, cfg.IndexCmd, err)
		}
		if err := writeGraphIndexStamp(cfg.StampPath, head); err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("não foi possível gravar o carimbo do índice em %s: %v", cfg.StampPath, err))
		}
		out.Reindexed = true
	}

	targets := extractImpactTargets(task, deps.FileExists)
	if len(targets) < minImpactTargets && deps.ExtractTargets != nil {
		extra, err := deps.ExtractTargets(task)
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("falha no passo de extração de alvos do PLANNER: %v", err))
		}
		seen := map[string]bool{}
		for _, t := range targets {
			seen[t] = true
		}
		for _, t := range extra {
			if !seen[t] && len(targets) < maxImpactTargets {
				seen[t] = true
				targets = append(targets, t)
			}
		}
	}
	if len(targets) == 0 {
		return skip("nenhum alvo identificado na demanda")
	}

	qctx, cancel := context.WithTimeout(ctx, graphQueryTimeout)
	defer cancel()
	var callers, dependents, tests, files, reportWarnings []string
	successes := 0
	for _, target := range targets {
		raw, err := deps.Run(qctx, cfg.Bin, graphQueryArgs(cfg.Args, target))
		var res graphResult
		if err == nil {
			res, err = parseGraphOutput(raw)
		}
		if err != nil {
			w := fmt.Sprintf("consulta ao grafo falhou para %q: %v", target, err)
			reportWarnings = append(reportWarnings, w)
			out.Warnings = append(out.Warnings, w)
			continue
		}
		successes++
		callers = append(callers, res.Callers...)
		dependents = append(dependents, res.Dependents...)
		tests = append(tests, res.Tests...)
		files = append(files, res.Files...)
	}
	if successes == 0 {
		return skip("nenhuma consulta ao grafo teve sucesso")
	}

	var candidates []string
	for _, t := range targets {
		if deps.FileExists(t) {
			candidates = append(candidates, t)
		}
	}
	version := ""
	if vout, err := deps.Run(ctx, cfg.Bin, []string{"--version"}); err == nil {
		version = strings.TrimSpace(strings.SplitN(strings.TrimSpace(string(vout)), "\n", 2)[0])
	}
	out.Report = impactReport{
		Head:         head,
		GraphBin:     cfg.Bin,
		GraphVersion: version,
		Targets:      targets,
		Candidates:   mergeSorted(candidates, files),
		Callers:      mergeSorted(callers),
		Dependents:   mergeSorted(dependents),
		Tests:        mergeSorted(tests),
		Warnings:     reportWarnings,
		GeneratedAt:  deps.Now(),
	}
	out.Status = impactGenerated
	out.Duration = deps.Now().Sub(start)
	return out, nil
}
