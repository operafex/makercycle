package compare

import (
	"bufio"
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Confirmação das simulações e seção escondida em comentário HTML. Ver TEST_CASES.md: CS-*
// ---------------------------------------------------------------------------

const simQuestion = "Executar esses comandos? [s/N]"

// CS-H1, CS-E1 e CS-X1: comandos vindos de arquivo só rodam com um "sim" digitado num terminal; -yes não dispensa isso.
func TestConfirmSimulations(t *testing.T) {
	sims := []Simulation{{Name: "carga", Command: "./carga.sh -n 10"}, {Name: "oculta", Command: "echo \x1b[8mrm"}}
	for name, tc := range map[string]struct {
		sims                  []Simulation
		fromFile, interactive bool
		input                 string
		ok, asks, fails       bool
	}{
		"arquivo, aceite s":     {sims, true, true, "s\n", true, true, false},
		"arquivo, aceite SIM":   {sims, true, true, "SIM\n", true, true, false},
		"arquivo, recusa":       {sims, true, true, "n\n", false, true, false},
		"arquivo, Enter":        {sims, true, true, "\n", false, true, false},
		"arquivo, inválida":     {sims, true, true, "zzz\n", false, true, false},
		"arquivo, EOF":          {sims, true, true, "", false, true, false},
		"arquivo, sem terminal": {sims, true, false, "s\n", false, false, true},
		"-sim, com terminal":    {sims, false, true, "", true, false, false},
		"-sim, sem terminal":    {sims, false, false, "", true, false, false},
		"nenhuma, sem terminal": {nil, true, false, "", true, false, false},
	} {
		for _, yes := range []bool{false, true} {
			label := name
			if yes {
				label += ", -yes"
			}
			t.Run(label, func(t *testing.T) {
				var out bytes.Buffer
				s := &session{in: Input{Yes: yes}, redact: func(b []byte) []byte { return b },
					d: Deps{Interactive: tc.interactive, In: bufio.NewReader(strings.NewReader(tc.input)), Out: &out}}
				ok, err := s.confirmSimulations(tc.sims, "ref.md", tc.fromFile)
				if ok != tc.ok || (err != nil) != tc.fails {
					t.Errorf("= %v, %v; want ok=%v erro=%v\n%s", ok, err, tc.ok, tc.fails, out.String())
				}
				if tc.fails && (err == nil || !containsAll(err.Error(), "ref.md", "-sim")) {
					t.Errorf("o erro deve citar a origem e a saída: %v", err)
				}
				if got := strings.Contains(out.String(), simQuestion); got != tc.asks {
					t.Errorf("perguntou = %v; want %v\n%s", got, tc.asks, out.String())
				}
				if len(tc.sims) == 0 {
					if out.Len() != 0 {
						t.Errorf("sem simulações nada é impresso:\n%s", out.String())
					}
					return
				}
				if !containsAll(out.String(), "origem: ref.md", "carga: ./carga.sh -n 10", `oculta: "echo \x1b[8mrm"`) {
					t.Errorf("os comandos devem aparecer, com os caracteres ocultos escapados:\n%s", out.String())
				}
			})
		}
	}
}

// CS-E2 (critério 6): "## Simulações" dentro de comentário HTML não conta; fora dele, conta.
func TestSimulationsSectionIgnoresHTMLComments(t *testing.T) {
	const section = "## Simulações\n\n- carga: ./carga.sh\n"
	for name, tc := range map[string]struct {
		text    string
		visible bool
	}{
		"visível":                       {"# T\n\n" + section, true},
		"em bloco":                      {"# T\n\n<!--\n" + section + "-->\n", false},
		"bloco nunca fechado":           {"# T\n\n<!--\n" + section, false},
		"título comentado na linha":     {"# T\n\n<!-- ## Simulações -->\n\n- carga: ./carga.sh\n", false},
		"comentada e depois a de baixo": {"# T\n\n<!--\n## Simulações\n\n- outra: ./x.sh\n-->\n\n" + section, true},
	} {
		t.Run(name, func(t *testing.T) {
			body, origin := simulationsSection([]Source{{Name: "ref.md", Text: tc.text}})
			sims, err := ParseSimulations(nil, body, 5)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.visible {
				if body != "" || origin != "" || len(sims) != 0 {
					t.Errorf("a seção escondida contou: %q de %q, %+v", body, origin, sims)
				}
				return
			}
			if origin != "ref.md" || len(sims) != 1 || sims[0].Name != "carga" || sims[0].Command != "./carga.sh" {
				t.Errorf("= %q de %q, %+v; want só carga", body, origin, sims)
			}
		})
	}
}

// CS-X2: no fluxo completo, a simulação da referência não aceita impede qualquer ciclo; a comentada é ignorada.
func TestStartSimulationsFromReference(t *testing.T) {
	const ref = "docs/references/sim.md"
	withRef := func(in *Input) { in.Refs = []string{ref}; in.Flags.CompareOnly = true; in.Yes = true }
	for name, tc := range map[string]struct {
		text        string
		interactive bool
		fails       bool
		code        int
		ran         string
	}{
		"visível, sem terminal":   {"## Simulações\n\n- fumaca: true\n", false, true, 1, ""},
		"visível, recusada":       {"## Simulações\n\n- fumaca: true\n", true, false, exitAbort, ""},
		"comentada, sem terminal": {"<!--\n## Simulações\n\n- fumaca: true\n-->\n", false, false, 0, "A,B,C"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, tc.interactive, "n\n")
			testutil.WriteFiles(t, r.repo, map[string]string{ref: tc.text})
			o, err := Start(context.Background(), r.input(withRef), r.deps)
			if (err != nil) != tc.fails || o.Code != tc.code || r.ran() != tc.ran {
				t.Fatalf("= %+v, %v, ciclos %q; want código %d, ciclos %q\n%s", o, err, r.ran(), tc.code, tc.ran, r.out.String())
			}
			if tc.ran != "" && len(r.state().Simulations) != 0 {
				t.Errorf("simulação comentada foi declarada: %+v", r.state().Simulations)
			}
		})
	}
}
