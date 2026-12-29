package setupflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	keyWorktree  = "MC_ISOLATE_WORKTREE"
	keyApply     = "MC_WORKTREE_APPLY_ON_APPROVE"
	keyGraph     = "MC_GRAPH_ENABLED"
	keyKnowledge = "MC_KNOWLEDGE_GRAPH_ENABLED"
	keyForbidden = "MC_FORBIDDEN_PATHS"
)

const codeGraphInstallCmd = "npm install -g @colbymchenry/codegraph"

// ExecInputs é o que a proposta de execução observa no projeto.
type ExecInputs struct {
	Metrics       ProjectMetrics
	Git           GitStatus
	HasBinary     func(string) bool
	ForbiddenDirs []string
	Current       map[string]string // project.env atual
	Flags         map[string]bool   // opções dadas por flag, por chave MC_*
}

// ExecOption é uma linha da proposta.
type ExecOption struct {
	Key, Label, Value, Recommended, Reason, Install string
	FromProject, FromFlag                           bool
}

// ForbiddenDirsIn lista as pastas de terceiros ou geradas que existem em root.
func ForbiddenDirsIn(root string) []string {
	var out []string
	for _, d := range []string{"vendor", "node_modules", "dist", "build"} {
		if fi, err := os.Stat(filepath.Join(root, d)); err == nil && fi.IsDir() {
			out = append(out, d+"/")
		}
	}
	return out
}

// resolveOption aplica a precedência flag > valor do projeto > recomendação.
func resolveOption(in ExecInputs, o ExecOption) ExecOption {
	o.Value = o.Recommended
	if v, ok := in.Current[o.Key]; ok && (v != "" || o.Key == keyForbidden) {
		o.Value, o.FromProject = v, true
	}
	if v, ok := in.Flags[o.Key]; ok {
		o.Value, o.FromFlag, o.FromProject = fmt.Sprint(v), true, false
	}
	return o
}

func worktreeOption(in ExecInputs) ExecOption {
	o := ExecOption{Key: keyWorktree, Label: "Worktree isolado", Recommended: "false"}
	switch {
	case !in.Git.Available:
		o.Reason = "indisponível: git não está no PATH"
	case !in.Git.Repo:
		o.Reason = "indisponível: sem repositório git"
	case !in.Git.HasHead:
		o.Reason = "indisponível: o repositório não tem nenhum commit"
	case !in.Metrics.IsLarge():
		o.Reason = "projeto pequeno: execução direta é mais simples; use -worktree numa tarefa quando quiser isolar"
	default:
		o.Recommended = "true"
		o.Reason = "uma execução reprovada não deixa código pela metade no seu workspace"
	}
	return resolveOption(in, o)
}

func applyOption(in ExecInputs, worktree string) ExecOption {
	o := ExecOption{Key: keyApply, Label: "Aplicar entrega aprovada", Recommended: worktree,
		Reason: "a entrega aprovada chega aos seus arquivos; sem isso ela fica em WORKTREE.patch"}
	if worktree != "true" {
		o.Recommended, o.Value = "false", "false"
		o.Reason = "só vale com worktree isolado"
		return o
	}
	return resolveOption(in, o)
}

// graphOption recomenda um grafo quando o projeto é grande e a ferramenta está instalada ou é instalável.
// installers são os instaladores em ordem de preferência, com o comando de cada um.
func graphOption(in ExecInputs, key, label, bin string, installers []struct{ bin, command string }, missing string) ExecOption {
	o := ExecOption{Key: key, Label: label, Recommended: "false"}
	has := func(b string) bool { return in.HasBinary != nil && in.HasBinary(b) }
	command := ""
	for _, i := range installers {
		if has(i.bin) {
			command = i.command
			break
		}
	}
	installed := has(bin)
	switch {
	case !in.Metrics.IsLarge():
		o.Reason = "projeto pequeno"
	case !installed && command == "":
		o.Reason = "falta " + missing + " (instale e rode makercycle -setup de novo)"
	default:
		o.Recommended = "true"
		o.Reason = in.Metrics.SizeReason()
	}
	o = resolveOption(in, o)
	if o.Value == "true" && !installed && command != "" {
		o.Install = command
	}
	return o
}

// ProposeExecOptions monta a proposta: worktree, aplicar, CodeGraph, Graphify e caminhos proibidos.
func ProposeExecOptions(in ExecInputs) []ExecOption {
	worktree := worktreeOption(in)
	graph := graphOption(in, keyGraph, "CodeGraph (impacto)", "codegraph",
		[]struct{ bin, command string }{{"npm", codeGraphInstallCmd}}, "npm")
	var python []struct{ bin, command string }
	for _, m := range graphPythonInstallers {
		python = append(python, struct{ bin, command string }{m.bin, m.bin + " " + strings.Join(m.args, " ")})
	}
	knowledge := graphOption(in, keyKnowledge, "Graphify (conhecimento)", "graphify", python, "uv, pipx ou pip")
	forbidden := resolveOption(in, ExecOption{Key: keyForbidden, Label: "Caminhos proibidos",
		Recommended: strings.Join(in.ForbiddenDirs, ",")})
	if forbidden.Value != "" {
		forbidden.Reason = "o ciclo nunca altera esses caminhos"
	}
	return []ExecOption{worktree, applyOption(in, worktree.Value), graph, knowledge, forbidden}
}

func yesNo(value string) string {
	if strings.EqualFold(value, "true") {
		return "sim"
	}
	return "não"
}

func displayValue(o ExecOption) string {
	if o.Key != keyForbidden {
		return yesNo(o.Value)
	}
	if o.Value == "" {
		return "nenhum"
	}
	return strings.ReplaceAll(o.Value, ",", ", ")
}

func optionNotes(o ExecOption) string {
	var notes []string
	switch {
	case o.FromFlag:
		notes = append(notes, "(definida por flag)")
	case o.FromProject:
		notes = append(notes, "(atual)")
	}
	reason := o.Reason
	if o.Key != keyForbidden && o.Value != o.Recommended {
		reason = "recomendado: " + yesNo(o.Recommended) + " (" + reason + ")"
	}
	if o.Install != "" {
		reason += "; instala com " + o.Install
	}
	if o.Value == "true" && (o.Key == keyGraph || o.Key == keyKnowledge) {
		reason += "; usa mais tokens por demanda"
	}
	if reason != "" {
		notes = append(notes, reason)
	}
	return strings.Join(notes, " ")
}

// FormatExecProposal monta o texto da proposta, com valor, motivo e consequência de cada item.
func FormatExecProposal(in ExecInputs, opts []ExecOption) string {
	repo := "sem repositório git"
	if in.Git.Repo {
		repo = "repositório git"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[EXECUÇÃO] Configuração proposta para este projeto (%s; %s):\n", in.Metrics.Describe(), repo)
	for _, o := range opts {
		dots := 28 - utf8.RuneCountInString(o.Label)
		if dots < 2 {
			dots = 2
		}
		line := fmt.Sprintf("  %s %s %-5s %s", o.Label, strings.Repeat(".", dots), displayValue(o), optionNotes(o))
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	return b.String()
}
