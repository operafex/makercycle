package core

import (
	"fmt"
	"strings"
)

// stringList é um flag repetível (-ref a -ref b).
type StringList []string

func (l *StringList) String() string { return strings.Join(*l, ",") }

func (l *StringList) Set(v string) error {
	*l = append(*l, v)
	return nil
}

// resolveStage valida a Etapa inicial informada em -stage (1 a 5).
func ResolveStage(v int) (int, error) {
	if v < 1 || v > 5 {
		return 0, fmt.Errorf("etapa inicial inválida: %d (use 1 a 5)", v)
	}
	return v, nil
}
