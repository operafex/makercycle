package cycle

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/core"
)

// referencesLine devolve a linha "- **Referências:**" da demanda (vazia quando não há referências).
func referencesLine(refs []string) string {
	if len(refs) == 0 {
		return ""
	}
	quoted := make([]string, len(refs))
	for i, r := range refs {
		quoted[i] = "`" + r + "`"
	}
	return "- **Referências:** " + strings.Join(quoted, ", ") + "\n"
}

func RegisterDemandInDocs(docsDir, stackName, task, modelsSummary, logName string, refs []string) string {
	demandsDir := filepath.Join(docsDir, "demands")
	_ = os.MkdirAll(demandsDir, 0755)

	datePrefix := time.Now().Format("2006-01-02")
	slug := core.Slugify(task)
	fileName := fmt.Sprintf("%s-%s.md", datePrefix, slug)
	fullPath := filepath.Join(demandsDir, fileName)

	logLine := ""
	if logName != "" {
		logLine = fmt.Sprintf("- **Log de Execução:** [`%s`](../logs/%s)\n", logName, logName)
	}

	if _, err := os.Stat(fullPath); os.IsNotExist(err) {
		content := fmt.Sprintf(
			"# Demanda: %s\n\n"+
				"- **Data:** %s\n"+
				"- **Stack:** %s\n"+
				"- **Bindings:** `%s`\n"+
				"- **Status:** `IN_PROGRESS`\n"+
				"- **Tentativas:** `0`\n"+
				"- **Tokens Totais:** `0`\n"+
				"%s%s\n"+
				"## Descrição Original\n\n%s\n\n"+
				"## Plano & Critérios de Aceite\n\n*(Será preenchido automaticamente pelo PLANNER na Etapa 1)*\n",
			task, time.Now().Format("2006-01-02 15:04"), stackName, modelsSummary, logLine, referencesLine(refs), task,
		)
		_ = os.WriteFile(fullPath, []byte(content), 0644)
	} else if b, readErr := os.ReadFile(fullPath); readErr == nil {
		// Demanda já registrada (nova execução no mesmo dia): vincula também o log e as referências desta execução.
		existing := string(b)
		extra := ""
		if logLine != "" && !strings.Contains(existing, "(../logs/"+logName+")") {
			extra += logLine
		}
		var missing []string
		for _, r := range refs {
			if !strings.Contains(existing, "`"+r+"`") {
				missing = append(missing, r)
			}
		}
		extra += referencesLine(missing)
		if extra != "" {
			sep := ""
			if !strings.HasSuffix(existing, "\n") {
				sep = "\n"
			}
			_ = os.WriteFile(fullPath, append(b, []byte(sep+"\n"+extra)...), 0644)
		}
	}

	AppendDemandIndex(demandsDir, stackName, task, fileName)

	return filepath.ToSlash(fullPath)
}

// AppendDemandIndex acrescenta a linha de uma demanda IN_PROGRESS ao INDEX.md, criando pasta e cabeçalho.
func AppendDemandIndex(demandsDir, stackName, title, fileName string) {
	_ = os.MkdirAll(demandsDir, 0755)
	indexPath := filepath.Join(demandsDir, "INDEX.md")
	if _, err := os.Stat(indexPath); os.IsNotExist(err) {
		header := "# Índice de Demandas — makercycle\n\n| Data | Stack | Demanda | Arquivo | Status |\n| :--- | :--- | :--- | :--- | :--- |\n"
		_ = os.WriteFile(indexPath, []byte(header), 0644)
	}

	cleanTitle := strings.ReplaceAll(title, "|", "-")
	row := fmt.Sprintf("| %s | %s | %s | [`%s`](%s) | `IN_PROGRESS` |\n",
		time.Now().Format("2006-01-02"), stackName, cleanTitle, fileName, fileName)

	if f, err := os.OpenFile(indexPath, os.O_APPEND|os.O_WRONLY, 0644); err == nil {
		defer f.Close()
		_, _ = f.WriteString(row)
	}
}

func UpdateDemandStatus(demandPath, status string, attempts int, tokens core.TokenStats) {
	if demandPath == "" {
		return
	}
	UpdateIndexStatus(demandPath, status)
	b, err := os.ReadFile(demandPath)
	if err != nil {
		return
	}
	content := strings.Replace(string(b), "- **Status:** `IN_PROGRESS`", fmt.Sprintf("- **Status:** `%s`", status), 1)
	content = strings.Replace(content, "- **Tentativas:** `0`", fmt.Sprintf("- **Tentativas:** `%d`", attempts), 1)
	content = strings.Replace(content, "- **Tokens Totais:** `0`", fmt.Sprintf("- **Tokens Totais:** `%s`", tokens.Format()), 1)
	_ = os.WriteFile(demandPath, []byte(content), 0644)
}

// updateIndexStatus localiza no INDEX.md (mesma pasta demands/ da demanda) as linhas da demanda
// ainda marcadas como IN_PROGRESS e troca pelo novo status. Aceita links relativos ao índice
// ("(arquivo.md)") e o formato legado "(demands/arquivo.md)".
func UpdateIndexStatus(demandPath, status string) {
	if strings.TrimSpace(status) == "" {
		return
	}
	fileName := filepath.Base(demandPath)
	indexPath := filepath.Join(filepath.Dir(demandPath), "INDEX.md")
	b, err := os.ReadFile(indexPath)
	if err != nil {
		return
	}
	lines := strings.Split(string(b), "\n")
	changed := false
	for i, line := range lines {
		linked := strings.Contains(line, "("+fileName+")") || strings.Contains(line, "(demands/"+fileName+")")
		if linked && strings.Contains(line, "`IN_PROGRESS`") {
			lines[i] = strings.Replace(line, "`IN_PROGRESS`", fmt.Sprintf("`%s`", status), 1)
			changed = true
		}
	}
	if changed {
		_ = os.WriteFile(indexPath, []byte(strings.Join(lines, "\n")), 0644)
	}
}

// resolveReferences valida os arquivos passados em -ref. Cada item é aceito como caminho direto
// (relativo ao diretório atual ou absoluto) ou, se não existir, como nome dentro de
// <docsDir>/references/. Retorna os caminhos normalizados (separador "/"), sem duplicatas.
func ResolveReferences(refs []string, docsDir string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range refs {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			return nil, fmt.Errorf("-ref não pode ser vazio")
		}
		candidates := []string{filepath.Clean(ref)}
		if !filepath.IsAbs(ref) {
			candidates = append(candidates, filepath.Join(docsDir, "references", ref))
		}
		found := ""
		for _, c := range candidates {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				found = filepath.ToSlash(c)
				break
			}
		}
		if found == "" {
			return nil, fmt.Errorf("arquivo de referência não encontrado: %s (procurado em: %s)", ref, strings.Join(candidates, ", "))
		}
		if !seen[found] {
			seen[found] = true
			out = append(out, found)
		}
	}
	return out, nil
}

// referencesPrompt monta o trecho do prompt do PLANNER que aponta para os arquivos de referência.
func referencesPrompt(refs []string) string {
	if len(refs) == 0 {
		return ""
	}
	at := make([]string, len(refs))
	for i, r := range refs {
		at[i] = "@" + r
	}
	return " Material de referência (leia integralmente antes de planejar e respeite-o no PLAN.md e nos testes): " + strings.Join(at, ", ") + "."
}
