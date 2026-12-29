package compare

import (
	"errors"
	"flag"
	"strings"

	"github.com/operafex/makercycle/internal/core"
)

// Flags são as flags de linha de comando da comparação.
type Flags struct {
	Compare, CompareOnly, NoCompare bool
	Alts, Sims                      core.StringList
	Goal, Decide, CompareID         string
}

// Usage descreve as flags do ciclo relevantes para validar as da comparação.
type Usage struct {
	Resume, Task, Demand, StageSet, Refine bool
	Stage                                  int
	ABArm                                  string
}

// RegisterFlags declara as flags da comparação em fs.
func RegisterFlags(fs *flag.FlagSet) *Flags {
	f := &Flags{}
	fs.BoolVar(&f.Compare, "compare", false, "Compara alternativas: um ciclo completo por alternativa, matriz de decisão e ciclo final da vencedora")
	fs.BoolVar(&f.CompareOnly, "compare-only", false, "Compara e para no relatório; decida depois com -decide (sai com 0, ou com o código 8 quando nenhuma alternativa é aprovada)")
	fs.BoolVar(&f.NoCompare, "no-compare", false, "Desliga a detecção de alternativas e roda a demanda como está")
	fs.Var(&f.Alts, "alt", "Alternativa \"<rótulo>: <descrição>\" (repetível; implica -compare)")
	fs.Var(&f.Sims, "sim", "Simulação \"<nome>: <comando>\" rodada em cada alternativa aprovada (repetível; aceita \"(melhor: menor|maior)\")")
	fs.StringVar(&f.Goal, "goal", "", "Objetivo da comparação (o que se quer decidir)")
	fs.StringVar(&f.Decide, "decide", "", "Implementa a alternativa escolhida de uma comparação pendente (rótulo, ou A+B se esse foi o veredito)")
	fs.StringVar(&f.CompareID, "compare-id", "", "Com -decide: comparação específica (nome da pasta em <docs>/comparisons)")
	return f
}

// requested informa se as flags pedem uma comparação.
func (f Flags) requested() bool { return f.Compare || f.CompareOnly || len(f.Alts) > 0 }

// AcceptsYes informa se -yes vale aqui sem -setup/-init: só quando as flags pedem uma comparação ou uma decisão.
func (f *Flags) AcceptsYes() bool { return f.requested() || f.Decide != "" }

// Validate recusa combinações inválidas antes de qualquer trabalho.
func (f *Flags) Validate(u Usage) error {
	switch {
	case u.ABArm != "" && (f.requested() || f.Decide != ""):
		return errors.New("a comparação de alternativas não pode ser combinada com -ab-arm")
	case u.Resume && (f.requested() || f.Decide != "" || f.CompareID != "" || len(f.Sims) > 0 || f.Goal != ""):
		return errors.New("-resume não pode ser combinada com -compare, -alt, -sim, -goal nem -decide")
	case f.NoCompare && (f.requested() || len(f.Sims) > 0):
		return errors.New("-no-compare não pode ser combinada com -compare, -compare-only, -alt nem -sim")
	case f.requested() && u.StageSet && u.Stage > 1:
		return errors.New("a comparação começa na Etapa 1: remova -stage")
	case f.Decide != "" && (f.requested() || u.Task || u.Demand || u.StageSet || u.Refine || len(f.Sims) > 0 || f.Goal != ""):
		return errors.New("-decide age sobre uma comparação pendente: use-a apenas com -compare-id e -yes")
	case f.CompareID != "" && f.Decide == "":
		return errors.New("-compare-id só vale junto com -decide")
	}
	return nil
}

// skipForward são as flags que escolhem demanda, modo ou worktree e não vão para os ciclos filhos.
var skipForward = map[string]bool{
	"task": true, "demand": true, "ref": true, "stage": true, "resume": true, "refine": true, "manual": true, "yes": true, "y": true,
	"watch": true, "worktree": true, "worktree-dir": true, "compare": true, "compare-only": true, "no-compare": true, "alt": true,
	"sim": true, "goal": true, "decide": true, "compare-id": true, "version": true, "select-stack": true, "stack": true, "db": true,
	"force": true, "force-skills": true, "save-global": true, "save-global-keys": true, "graphify-adapter": true,
}

// ForwardArgs devolve, em ordem alfabética, as flags de configuração definidas pelo usuário.
func ForwardArgs(fs *flag.FlagSet) []string {
	var out []string
	fs.Visit(func(f *flag.Flag) {
		n := f.Name
		if !skipForward[n] && !strings.HasPrefix(n, "ab-") && !strings.HasPrefix(n, "init") && !strings.HasPrefix(n, "setup") {
			out = append(out, "-"+n+"="+f.Value.String())
		}
	})
	return out
}

// ResolveBinding monta o binding do COMPARATOR: sem MC_COMPARATOR_*, herda o GATEKEEPER, sem a skill.
func ResolveBinding(gatekeeper core.AgentBinding, getenv func(string) string) core.AgentBinding {
	b := core.AgentBinding{Label: "COMPARAÇÃO", Stage: "COMPARE", Alias: "COMPARATOR", Bin: gatekeeper.Bin, Model: gatekeeper.Model, Args: gatekeeper.Args}
	if bin := strings.TrimSpace(getenv("MC_COMPARATOR_BIN")); bin != "" && bin != b.Bin {
		b.Bin, b.Model, b.Args = bin, "", "" // modelo e argumentos de outro CLI não servem
	}
	for key, dst := range map[string]*string{"MC_COMPARATOR_MODEL": &b.Model, "MC_COMPARATOR_ARGS": &b.Args, "MC_COMPARATOR_SKILL": &b.Skill} {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			*dst = v
		}
	}
	return b
}
