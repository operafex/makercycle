package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
)

const (
	graphifyBinEnvKey  = "MC_GRAPHIFY_BIN"
	defaultGraphifyBin = "graphify"

	graphifyExitAmbiguous = 3 // nome ambíguo
	graphifyExitNoMatch   = 4 // nenhum nó casa
)

var graphifyNodeRe = regexp.MustCompile(`^NODE (.+?) \[src=([^\s\]]+)[^\]]*\]\s*$`)

// parseGraphifyQueryText lê só as linhas NODE. Mantém apenas .md; o rótulo igual ao nome do arquivo é o
// nó de página (documento sem seção).
func parseGraphifyQueryText(out string) []KnowledgeDoc {
	var docs []KnowledgeDoc
	index := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		m := graphifyNodeRe.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			continue
		}
		label, src := strings.TrimSpace(m[1]), strings.TrimPrefix(m[2], "./")
		if !strings.EqualFold(path.Ext(src), ".md") {
			continue
		}
		i, ok := index[src]
		if !ok {
			i = len(docs)
			index[src] = i
			docs = append(docs, KnowledgeDoc{Path: src})
		}
		if label != "" && label != path.Base(src) && !containsString(docs[i].Sections, label) {
			docs[i].Sections = append(docs[i].Sections, label)
		}
	}
	return docs
}

type graphifyAdapterDoc struct {
	Path     string   `json:"path"`
	Sections []string `json:"sections,omitempty"`
}

// graphifyAdapterJSON gera {"documents":[...]}; documents é sempre array (nunca null).
func graphifyAdapterJSON(docs []KnowledgeDoc) ([]byte, error) {
	payload := struct {
		Documents []graphifyAdapterDoc `json:"documents"`
	}{Documents: make([]graphifyAdapterDoc, 0, len(docs))}
	for _, d := range docs {
		payload.Documents = append(payload.Documents, graphifyAdapterDoc{Path: d.Path, Sections: d.Sections})
	}
	return json.Marshal(payload)
}

// runGraphifyAdapter executa `graphify query <alvo>` e escreve o JSON em stdout. Alvo vazio ou iniciado
// por "-" é recusado sem executar nada (argument injection). Códigos 3 e 4 viram lista vazia.
func RunGraphifyAdapter(ctx context.Context, target string, getenv func(string) string, run graphRunner, stdout io.Writer) error {
	target = strings.TrimSpace(target)
	if target == "" || strings.HasPrefix(target, "-") {
		return errors.New("alvo inválido para o Graphify")
	}
	bin := strings.TrimSpace(getenv(graphifyBinEnvKey))
	if bin == "" {
		bin = defaultGraphifyBin
	}
	qctx, cancel := context.WithTimeout(ctx, knowledgeQueryTimeout)
	defer cancel()

	var docs []KnowledgeDoc
	raw, err := run(qctx, bin, []string{"query", target})
	if err != nil {
		var ee interface{ ExitCode() int }
		if !errors.As(err, &ee) || (ee.ExitCode() != graphifyExitAmbiguous && ee.ExitCode() != graphifyExitNoMatch) {
			return err
		}
	} else {
		docs = parseGraphifyQueryText(string(raw))
	}
	data, err := graphifyAdapterJSON(docs)
	if err != nil {
		return fmt.Errorf("gerando JSON do adaptador: %w", err)
	}
	_, err = stdout.Write(append(data, '\n'))
	return err
}
