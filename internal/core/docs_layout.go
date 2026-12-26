package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ensureMakerCycleDirs cria .makercycle/{agents,config,state,telemetry}.
func EnsureMakerCycleDirs() error {
	for _, sub := range []string{"agents", "config", "state", "telemetry"} {
		if err := os.MkdirAll(filepath.Join(".makercycle", sub), 0755); err != nil {
			return err
		}
	}
	return nil
}

// ensureDocsDirs cria <docs>/demands, <docs>/logs e <docs>/references (com .gitkeep).
func EnsureDocsDirs(docsDir string) error {
	for _, sub := range []string{"demands", "logs", "references"} {
		if err := os.MkdirAll(filepath.Join(docsDir, sub), 0755); err != nil {
			return err
		}
	}
	keep := filepath.Join(docsDir, "references", ".gitkeep")
	if _, err := os.Stat(keep); os.IsNotExist(err) {
		return os.WriteFile(keep, nil, 0644)
	}
	return nil
}

const docsStructureMarker = "## Estrutura de Documentação do makercycle"

// ensureDocsStructureSection acrescenta ao PROJECT_CONTEXT.md a descrição da estrutura de pastas (idempotente).
func EnsureDocsStructureSection(contextPath, docsDir string) error {
	b, err := os.ReadFile(contextPath)
	if err != nil {
		return err
	}
	if strings.Contains(string(b), docsStructureMarker) {
		return nil
	}
	section := fmt.Sprintf("\n%s\n\n"+
		"- `%s/PROJECT_CONTEXT.md` — contexto do projeto (este arquivo).\n"+
		"- `%s/demands/INDEX.md` — índice das demandas (`| Data | Stack | Demanda | Arquivo | Status |`).\n"+
		"- `%s/demands/` — um arquivo `AAAA-MM-DD-<slug>.md` por demanda (descrição, plano, status, tentativas e tokens).\n"+
		"- `%s/references/` — material de referência do projeto (specs, links, artigos).\n"+
		"- `%s/logs/` — um log completo por execução: `AAAA-MM-DD_HHMMSS-<slug>.log` (com demanda) ou `AAAA-MM-DD_HHMMSS-stage<N>.log` (sem demanda). "+
		"Cada demanda aponta para o seu log no campo **Log de Execução**.\n",
		docsStructureMarker, docsDir, docsDir, docsDir, docsDir, docsDir)
	sep := ""
	if !strings.HasSuffix(string(b), "\n") {
		sep = "\n"
	}
	return os.WriteFile(contextPath, append(b, []byte(sep+section)...), 0644)
}
