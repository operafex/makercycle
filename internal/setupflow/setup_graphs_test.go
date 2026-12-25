package setupflow

import (
	"bufio"
	"io"
	"strings"
	"testing"
	"time"
)

// GS-H1: texto exato da pergunta e links oficiais.
func TestGraphSetupConstants(t *testing.T) {
	if want := "[GRAFOS] Deseja habilitar CodeGraph (código/SQL) e Graphify (documentação e histórico)? (Recomendado) [S/n]: "; GraphSetupPrompt != want {
		t.Errorf("graphSetupPrompt = %q, want %q", GraphSetupPrompt, want)
	}
	if CodeGraphManualURL != "https://github.com/colbymchenry/codegraph" {
		t.Errorf("codeGraphManualURL = %q", CodeGraphManualURL)
	}
	if GraphifyManualURL != "https://github.com/Graphify-Labs/graphify" {
		t.Errorf("graphifyManualURL = %q", GraphifyManualURL)
	}
}

// GS-H3: as dependências padrão existem (produção usa exec.LookPath / exec.Command).
func TestDefaultGraphInstallerDepsAreWired(t *testing.T) {
	d := defaultGraphInstallerDeps()
	if d.LookPath == nil || d.Run == nil {
		t.Fatalf("defaultGraphInstallerDeps deve preencher LookPath e Run: %+v", d)
	}
	if SetupGraphDeps.LookPath == nil || SetupGraphDeps.Run == nil {
		t.Fatalf("setupGraphDeps deve nascer com as dependências padrão")
	}
}

func TestAskGraphSetupAnswers(t *testing.T) {
	cases := []struct {
		name, input      string
		accept, answered bool
	}{
		{"enter aceita", "\n", true, true},
		{"S aceita", "S\n", true, true},
		{"s aceita", "s\n", true, true},
		{"sim aceita", "sim\n", true, true},
		{"espaços + S", "  S  \n", true, true},
		{"n recusa", "n\n", false, true},
		{"N recusa", "N\n", false, true},
		{"nao recusa", "nao\n", false, true},
		{"EOF sem texto", "", false, false},
		{"resposta inválida", "talvez\n", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf strings.Builder
			accept, answered := askGraphSetup(bufio.NewReader(strings.NewReader(tc.input)), &buf, time.Second)
			if accept != tc.accept || answered != tc.answered {
				t.Errorf("askGraphSetup(%q) = (%v, %v), want (%v, %v)", tc.input, accept, answered, tc.accept, tc.answered)
			}
			if !strings.Contains(buf.String(), GraphSetupPrompt) {
				t.Errorf("a pergunta deve ser exibida, saída: %q", buf.String())
			}
		})
	}
}

// GS-E1: terminal sem resposta — timeout devolve (false, false) sem bloquear.
func TestAskGraphSetupTimeoutDoesNotBlock(t *testing.T) {
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close(); _ = r.Close() })
	start := time.Now()
	accept, answered := askGraphSetup(bufio.NewReader(r), io.Discard, 50*time.Millisecond)
	if accept || answered {
		t.Errorf("timeout deve devolver (false, false), veio (%v, %v)", accept, answered)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("askGraphSetup bloqueou além do timeout")
	}
}
