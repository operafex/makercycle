package compare

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
)

const stateFile = "COMPARE.json"

func under(base, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(base, filepath.FromSlash(p))
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return core.WriteFileAtomic(path, data, 0o644)
}

// SaveState grava o estado em .makercycle/state e na pasta da comparação.
func SaveState(mainDir string, st State, redact func([]byte) []byte) error {
	clean, err := redactState(st, redact)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	for _, p := range []string{StatePath, st.Dir + "/" + stateFile} {
		if err := writeFile(under(mainDir, p), data); err != nil {
			return fmt.Errorf("gravando o estado da comparação: %w", err)
		}
	}
	return nil
}

// redactState redige só os textos, antes de serializar: um valor curto como "1" ou "true" não pode quebrar o JSON.
// Os campos que identificam a comparação não mudam, porque a retomada depende deles.
func redactState(st State, redact func([]byte) []byte) (State, error) {
	var clean State
	data, err := json.Marshal(st)
	if err != nil {
		return clean, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var tree any
	if err := dec.Decode(&tree); err != nil {
		return clean, err
	}
	if data, err = json.Marshal(redactStrings(tree, redact)); err != nil {
		return clean, err
	}
	if err := json.Unmarshal(data, &clean); err != nil {
		return clean, err
	}
	clean.CompareID, clean.Dir, clean.CreatedAt, clean.BaseCommit, clean.Status = st.CompareID, st.Dir, st.CreatedAt, st.BaseCommit, st.Status
	return clean, nil
}

func redactStrings(v any, redact func([]byte) []byte) any {
	switch x := v.(type) {
	case string:
		return string(redact([]byte(x)))
	case []any:
		for i := range x {
			x[i] = redactStrings(x[i], redact)
		}
	case map[string]any:
		for k := range x {
			x[k] = redactStrings(x[k], redact)
		}
	}
	return v
}

// validState recusa um estado cujos caminhos sairiam de <docs>/comparisons/<id> ou de <docs>/demands: eles viram alvo
// de escrita e remoção.
func validState(st State, docsDir string) error {
	if !isSimpleName(st.CompareID) || st.Dir != path.Join(filepath.ToSlash(docsDir), "comparisons", st.CompareID) {
		return fmt.Errorf("COMPARE.json inválido: pasta da comparação inesperada (%q)", st.Dir)
	}
	labels := map[string]bool{}
	for _, a := range st.Alternatives {
		if !labelRe.MatchString(a.Label) || a.Label == "." || a.Label == ".." {
			return fmt.Errorf("COMPARE.json inválido: rótulo %q", a.Label)
		}
		demand := path.Join(filepath.ToSlash(docsDir), "demands", st.CompareID+"--alt-"+a.Label+".md")
		if a.Demand != "" && a.Demand != demand {
			return fmt.Errorf("COMPARE.json inválido: demanda inesperada (%q)", a.Demand)
		}
		labels[a.Label] = true
	}
	for _, l := range append(append([]string{}, st.Chosen...), st.Verdict.Labels...) {
		if !labels[l] {
			return fmt.Errorf("COMPARE.json inválido: escolha %q não é uma alternativa", l)
		}
	}
	return nil
}

// LoadState lê um COMPARE.json.
func LoadState(path string) (State, error) {
	var st State
	data, err := os.ReadFile(path)
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}, fmt.Errorf("%s inválido: %w", path, err)
	}
	return st, nil
}

func isSimpleName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\`)
}

// allStates lê as comparações de <docs>/comparisons, da mais recente para a mais antiga.
func allStates(docsDir string) []State {
	paths, _ := filepath.Glob(filepath.Join(docsDir, "comparisons", "*", stateFile))
	var out []State
	for _, p := range paths {
		if st, err := LoadState(p); err == nil {
			out = append(out, st)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

// FindAwaiting devolve a comparação com decisão pendente: a mais recente ou a de compareID.
func FindAwaiting(docsDir, compareID string) (State, error) {
	if compareID != "" {
		if !isSimpleName(compareID) {
			return State{}, fmt.Errorf("-compare-id inválido: %q", compareID)
		}
		st, err := LoadState(filepath.Join(docsDir, "comparisons", compareID, stateFile))
		if err != nil {
			return State{}, fmt.Errorf("comparação %q não encontrada: %w", compareID, err)
		}
		if st.Status != StatusAwaiting {
			return State{}, fmt.Errorf("a comparação %q não está aguardando decisão (status: %s)", compareID, st.Status)
		}
		return st, nil
	}
	for _, st := range allStates(docsDir) {
		if st.Status == StatusAwaiting {
			return st, nil
		}
	}
	return State{}, errors.New("nenhuma comparação aguardando decisão")
}

// NewRedactor troca por [REDACTED] os valores das chaves de API e dos nomes informados.
func NewRedactor(getenv func(string) string, names []string) func([]byte) []byte {
	var values []string
	for _, n := range append(append([]string{}, projectsetup.SecretKeyNames()...), names...) {
		v := strings.Trim(strings.TrimSpace(getenv(n)), `"'`)
		if v == "" {
			continue
		}
		values = append(values, v)
		if enc, err := json.Marshal(v); err == nil && string(enc[1:len(enc)-1]) != v {
			values = append(values, string(enc[1:len(enc)-1]))
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	return func(b []byte) []byte {
		for _, v := range values {
			b = bytes.ReplaceAll(b, []byte(v), []byte("[REDACTED]"))
		}
		return b
	}
}
