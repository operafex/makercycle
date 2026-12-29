package compare

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Child é o contexto que o processo pai entrega ao ciclo filho.
type Child struct {
	CompareID   string `json:"compare_id"`
	Alternative string `json:"alternative"`
	Role        string `json:"role"`
	RunID       string `json:"run_id"`
	MainDir     string `json:"main_dir"`
	Index       int    `json:"index"`
	Total       int    `json:"total"`
}

// ChildFromEnv devolve nil fora de um ciclo filho.
func ChildFromEnv(getenv func(string) string) (*Child, error) {
	v := getenv(ChildEnv)
	if v == "" {
		return nil, nil
	}
	var c Child
	if err := json.Unmarshal([]byte(v), &c); err != nil {
		return nil, fmt.Errorf("%s inválido: %w", ChildEnv, err)
	}
	if c.RunID == "" || c.MainDir == "" {
		return nil, errors.New(ChildEnv + " incompleto")
	}
	return &c, nil
}

// EnvEntry devolve a entrada "CHAVE=valor" do ambiente do filho.
func (c Child) EnvEntry() string {
	data, _ := json.Marshal(c) // só strings e inteiros
	return ChildEnv + "=" + string(data)
}

const (
	sectionImplement   = "Alternativa a implementar"
	sectionChosen      = "Alternativa escolhida"
	sectionCombination = "Combinação escolhida"
)

// PromptSuffix devolve o texto da alternativa da demanda, anexado ao prompt de todos os papéis.
func PromptSuffix(demandContent string) string {
	for _, title := range []string{sectionImplement, sectionChosen, sectionCombination} {
		if body, ok := Section(demandContent, title); ok && body != "" {
			return fmt.Sprintf(" ## %s (vale somente isto; ignore outras abordagens citadas nas referências): %s", title, body)
		}
	}
	return ""
}
