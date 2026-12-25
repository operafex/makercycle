package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/operafex/makercycle/internal/projectsetup"
)

// Orquestração do grafo de conhecimento (PRD 3 v1.1, G1–G4): ponte de falhas, carimbo do índice,
// consultas por alvo e leitura dirigida. Ao contrário do CodeGraph, NUNCA aborta o ciclo: toda falha
// vira aviso e o PLANNER segue sem o KNOWLEDGE_IMPACT.md.

type knowledgeDeps struct {
	LookPath      func(string) (string, error)
	Run           graphRunner
	Shell         func(command string) (string, error)
	WriteFailures func() (int, error)      // ponte Go → RECENT_FAILURES.md
	Monitored     func() ([]string, error) // .md monitorados (carimbo)
	Now           func() time.Time
}

type knowledgeOutcome struct {
	Status    impactStatus // impactSkipped | impactGenerated (reuso do PRD 2)
	Report    knowledgeReport
	Warnings  []string
	Duration  time.Duration
	Reindexed bool
	Failures  int
}

const knowledgeSkipSuffix = "; seguindo sem o KNOWLEDGE_IMPACT.md"

func newKnowledgeDeps(docsDir, skipLog string) knowledgeDeps {
	return knowledgeDeps{
		LookPath: exec.LookPath,
		Run:      execGraphRunner,
		Shell:    projectsetup.RunShellCommand,
		WriteFailures: func() (int, error) {
			return writeRecentFailures(recentFailuresPath, filepath.Join(docsDir, "logs"), skipLog)
		},
		Monitored: func() ([]string, error) { return knowledgeMonitoredFiles(docsDir) },
		Now:       time.Now,
	}
}

// mergeKnowledgeDocs acrescenta docs a dst, mesclando seções por caminho na ordem de chegada.
func mergeKnowledgeDocs(dst []knowledgeDoc, src []knowledgeDoc) []knowledgeDoc {
	for _, d := range src {
		merged := false
		for i := range dst {
			if dst[i].Path != d.Path {
				continue
			}
			for _, s := range d.Sections {
				if !containsString(dst[i].Sections, s) {
					dst[i].Sections = append(dst[i].Sections, s)
				}
			}
			merged = true
			break
		}
		if !merged {
			dst = append(dst, knowledgeDoc{Path: d.Path, Sections: append([]string(nil), d.Sections...)})
		}
	}
	return dst
}

// generateKnowledgeImpact nunca devolve erro (G4): degradações viram Warnings + impactSkipped.
func generateKnowledgeImpact(ctx context.Context, cfg knowledgeConfig, task string, codeTargets []string, docsDir string, deps knowledgeDeps) knowledgeOutcome {
	out := knowledgeOutcome{Status: impactSkipped}
	if !cfg.Enabled {
		return out
	}
	start := deps.Now()
	warn := func(format string, a ...any) { out.Warnings = append(out.Warnings, fmt.Sprintf(format, a...)) }
	skip := func(reason string) knowledgeOutcome {
		warn("%s%s", reason, knowledgeSkipSuffix)
		out.Duration = deps.Now().Sub(start)
		return out
	}

	if n, err := deps.WriteFailures(); err != nil {
		warn("não foi possível gerar %s: %v", recentFailuresPath, err)
	} else {
		out.Failures = n
	}

	if cfg.Bin == "" {
		return skip(knowledgeBinEnvKey + " não configurado")
	}
	if _, err := deps.LookPath(cfg.Bin); err != nil {
		return skip(fmt.Sprintf("binário do grafo de conhecimento %q não encontrado no PATH", cfg.Bin))
	}

	current := ""
	files, err := deps.Monitored()
	if err == nil {
		current, err = computeKnowledgeStamp(files)
	}
	if err != nil {
		current = ""
		warn("não foi possível calcular o carimbo do índice do grafo de conhecimento: %v", err)
	}
	if !knowledgeIndexFresh(readKnowledgeStamp(cfg.StampPath), current) {
		switch {
		case cfg.IndexCmd == "":
			warn("índice do grafo de conhecimento pode estar desatualizado; configure %s (ex.: graphify update .)", knowledgeIndexCmdEnvKey)
		default:
			if _, err := deps.Shell(cfg.IndexCmd); err != nil {
				warn("falha ao reindexar o grafo de conhecimento (%s): %v; usando o índice existente", cfg.IndexCmd, err)
			} else {
				out.Reindexed = true
				if current != "" {
					if err := writeKnowledgeStamp(cfg.StampPath, current); err != nil {
						warn("não foi possível gravar %s: %v", cfg.StampPath, err)
					}
				}
			}
		}
	}

	targets := extractKnowledgeTargets(task, codeTargets)
	if len(targets) == 0 {
		return skip("nenhum alvo identificado na demanda")
	}

	qctx, cancel := context.WithTimeout(ctx, knowledgeQueryTimeout)
	defer cancel()
	var docs []knowledgeDoc
	var reportWarns []string
	succeeded := 0
	for _, t := range targets {
		raw, err := deps.Run(qctx, cfg.Bin, graphQueryArgs(cfg.Args, t))
		var res knowledgeResult
		if err == nil {
			res, err = parseKnowledgeOutput(raw, docsDir)
		}
		if err != nil {
			w := fmt.Sprintf("consulta ao grafo de conhecimento falhou para %q: %v", t, err)
			out.Warnings = append(out.Warnings, w)
			reportWarns = append(reportWarns, w)
			continue
		}
		succeeded++
		docs = mergeKnowledgeDocs(docs, res.Docs)
	}
	if succeeded == 0 {
		return skip("nenhuma consulta ao grafo de conhecimento teve sucesso")
	}
	if len(docs) == 0 {
		return skip("nenhum documento relevante encontrado no escopo documental")
	}

	excerpts, excerptWarns := collectKnowledgeExcerpts(docs, knowledgeSectionMaxBytes, knowledgeTotalMaxBytes)
	out.Warnings = append(out.Warnings, excerptWarns...)
	reportWarns = append(reportWarns, excerptWarns...)
	if len(excerpts) == 0 {
		return skip("nenhum trecho legível")
	}

	out.Report = knowledgeReport{
		Stamp:       current,
		Bin:         cfg.Bin,
		Targets:     targets,
		Excerpts:    excerpts,
		Warnings:    reportWarns,
		GeneratedAt: deps.Now(),
	}
	out.Status = impactGenerated
	out.Duration = deps.Now().Sub(start)
	return out
}
