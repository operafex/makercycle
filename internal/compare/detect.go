package compare

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const nameMaxRunes = 60

var (
	headingRe = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*$`)
	// itemRe casa "A: nome", "Alternativa A: nome", "A) texto" (depois do marcador de título ou de lista).
	itemRe     = regexp.MustCompile(`^(?:(?i:alternativa|alternative|opção|opcao|option|cenário|cenario|scenario|abordagem|approach)\s+)?([A-Z]|\d{1,2})(?:\s*[:)]|\s+[-—–]|\s*$)\s*(.*)$`)
	listItemRe = regexp.MustCompile(`^[-*+]\s+(.*)$`)
	inlineRe   = regexp.MustCompile(`(?:^|[^\p{L}\p{N}])((?i:alternativa|alternative|opção|opcao|option|cenário|cenario|scenario|abordagem|approach)\s+([A-Z]|\d{1,2})(?:\s*[:)]|\s+[-—–]\s))`)
	labelRe    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,16}$`)
)

var alternativeTitles = []string{"alternativas", "alternatives", "opções", "opcoes", "options", "abordagens", "approaches", "cenários", "cenarios", "scenarios"}

// reservedLabels são os nomes dos arquivos de saída da comparação.
var reservedLabels = map[string]bool{"resumo.md": true, "matriz.md": true, "matriz.csv": true, "relatorio.md": true, "compare.json": true, "comparison.md": true}

// mdLine é uma linha do Markdown; level > 0 é um título fora de cerca de código.
type mdLine struct {
	text, title string
	level       int
	fenced      bool
}

func parseLines(md string) []mdLine {
	md = strings.ReplaceAll(strings.ReplaceAll(md, "\r\n", "\n"), "\r", "\n")
	var out []mdLine
	fence, comment := "", false
	for _, text := range strings.Split(md, "\n") {
		if fence == "" {
			text, comment = stripComments(text, comment)
		}
		l := mdLine{text: text, fenced: fence != ""}
		trimmed := strings.TrimSpace(text)
		switch {
		case fence == "" && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")):
			fence, l.fenced = trimmed[:3], true
		case fence != "" && strings.HasPrefix(trimmed, fence):
			fence = ""
		case fence == "":
			if m := headingRe.FindStringSubmatch(text); m != nil {
				l.level, l.title = len(m[1]), m[2]
			}
		}
		out = append(out, l)
	}
	return out
}

var inlineCommentRe = regexp.MustCompile(`<!--.*?-->`)

// stripComments apaga o que o Markdown renderizado esconde em comentários HTML: ali não se declara nada. Um bloco só
// abre no começo da linha; "<!--" sem fechamento no meio do texto não esconde os títulos seguintes.
func stripComments(line string, open bool) (string, bool) {
	trimmed := strings.TrimSpace(line)
	switch {
	case open:
		i := strings.LastIndex(line, "-->")
		return "", i < 0 || strings.Contains(line[i:], "<!--")
	case strings.HasPrefix(trimmed, "<!--"):
		i := strings.LastIndex(trimmed, "-->")
		return "", i < 0 || strings.Contains(trimmed[i:], "<!--")
	}
	return inlineCommentRe.ReplaceAllString(line, ""), false
}

// sectionEnd devolve o índice do primeiro título de nível igual ou superior depois de start.
func sectionEnd(lines []mdLine, start int) int {
	for i := start + 1; i < len(lines); i++ {
		if lines[i].level > 0 && lines[i].level <= lines[start].level {
			return i
		}
	}
	return len(lines)
}

func joinLines(lines []mdLine) string {
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.text
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}

func normalizeTitle(s string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s), ":")))
}

// Section devolve o corpo da primeira seção cujo título é um dos informados.
func Section(md string, titles ...string) (string, bool) {
	lines := parseLines(md)
	for i, l := range lines {
		if l.level == 0 {
			continue
		}
		for _, t := range titles {
			if normalizeTitle(l.title) == normalizeTitle(t) {
				return joinLines(lines[i+1 : sectionEnd(lines, i)]), true
			}
		}
	}
	return "", false
}

type item struct {
	label, name string
	body        []string
}

func shortName(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > nameMaxRunes {
		return strings.TrimSpace(string(r[:nameMaxRunes])) + "…"
	}
	return s
}

// headingItems lê itens declarados como subtítulos da seção.
func headingItems(lines []mdLine) []item {
	var items []item
	level, open := 0, false
	for _, l := range lines {
		if l.level > 0 && (level == 0 || l.level <= level) {
			if m := itemRe.FindStringSubmatch(strings.Trim(l.title, "* ")); m != nil {
				level, open = l.level, true
				items = append(items, item{label: m[1], name: strings.Trim(m[2], "* ")})
				continue
			}
			open = false
			continue
		}
		if open {
			items[len(items)-1].body = append(items[len(items)-1].body, l.text)
		}
	}
	return items
}

// listItems lê itens declarados como lista de primeiro nível; linhas indentadas continuam o item.
func listItems(lines []mdLine) []item {
	var items []item
	open := false
	for _, l := range lines {
		if !l.fenced {
			if m := listItemRe.FindStringSubmatch(l.text); m != nil {
				text := strings.TrimSpace(strings.ReplaceAll(m[1], "**", ""))
				if im := itemRe.FindStringSubmatch(text); im != nil {
					items, open = append(items, item{label: im[1], name: strings.TrimSpace(im[2])}), true
					continue
				}
				open = false
				continue
			}
		}
		switch {
		case !open:
		case strings.TrimSpace(l.text) == "" || strings.HasPrefix(l.text, " ") || strings.HasPrefix(l.text, "\t"):
			items[len(items)-1].body = append(items[len(items)-1].body, l.text)
		default:
			open = false
		}
	}
	return items
}

// validLabels exige rótulos consecutivos a partir de "A" ou de "1", dentro do limite.
func validLabels(alts []Alternative, max int) bool {
	if len(alts) < 2 || len(alts) > max {
		return false
	}
	for i, a := range alts {
		letter := len(a.Label) == 1 && alts[0].Label == "A" && a.Label[0] == byte('A'+i)
		number := alts[0].Label == "1" && a.Label == strconv.Itoa(i+1)
		if (!letter && !number) || a.Description == "" {
			return false
		}
	}
	return true
}

// DetectSection procura alternativas rotuladas numa seção "Alternativas", "Opções" etc.
func DetectSection(text string, max int) []Alternative {
	lines := parseLines(text)
	for i, l := range lines {
		if l.level == 0 || !isOneOf(normalizeTitle(l.title), alternativeTitles) {
			continue
		}
		body := lines[i+1 : sectionEnd(lines, i)]
		items := headingItems(body)
		if len(items) == 0 {
			items = listItems(body)
		}
		alts := make([]Alternative, 0, len(items))
		for _, it := range items {
			desc := strings.TrimSpace(strings.Join(it.body, "\n"))
			switch {
			case desc == "":
				desc = it.name
			case it.name != "":
				desc = it.name + "\n\n" + desc
			}
			name := it.name
			if name == "" {
				name = desc
			}
			alts = append(alts, Alternative{Label: it.label, Name: shortName(name), Description: desc})
		}
		if validLabels(alts, max) {
			return alts
		}
	}
	return nil
}

func isOneOf(s string, set []string) bool {
	for _, x := range set {
		if s == x {
			return true
		}
	}
	return false
}

// trimSeparators tira conectores e pontuação que sobram entre duas alternativas do texto corrido.
func trimSeparators(s string) string {
	s = strings.TrimSpace(s)
	for {
		before := s
		s = strings.TrimRight(s, " \t\n;,-—–(")
		for _, c := range []string{" ou", " e", " or", " and"} {
			s = strings.TrimSuffix(s, c)
		}
		if s == before {
			return s
		}
	}
}

// DetectInline procura "Alternativa A: ... Alternativa B: ..." em texto corrido.
func DetectInline(text string, max int) []Alternative {
	var lines []string
	for _, l := range parseLines(text) {
		if !l.fenced {
			lines = append(lines, l.text)
		}
	}
	text = strings.Join(lines, "\n")
	marks := inlineRe.FindAllStringSubmatchIndex(text, -1)
	alts := make([]Alternative, 0, len(marks))
	for i, m := range marks {
		end := len(text)
		if i+1 < len(marks) {
			end = marks[i+1][2]
		}
		desc := text[m[3]:end]
		if i+1 == len(marks) {
			desc, _, _ = strings.Cut(strings.TrimSpace(desc), "\n\n")
		}
		desc = trimSeparators(desc)
		alts = append(alts, Alternative{Label: text[m[4]:m[5]], Name: shortName(strings.TrimRight(desc, ".")), Description: desc})
	}
	if !validLabels(alts, max) {
		return nil
	}
	return alts
}

// BaseTask devolve a tarefa sem as alternativas escritas no próprio texto.
func BaseTask(task string, max int) string {
	task = strings.TrimSpace(task)
	if DetectInline(task, max) == nil {
		return task
	}
	m := inlineRe.FindStringSubmatchIndex(task)
	if m == nil {
		return task
	}
	if base := strings.TrimRight(trimSeparators(task[:m[2]]), ":"); base != "" {
		return base
	}
	return "Implementar a alternativa descrita"
}

// ParseAlternatives lê os valores de -alt ("<rótulo>: <descrição>").
func ParseAlternatives(values []string, max int) ([]Alternative, error) {
	if len(values) < 2 || len(values) > max {
		return nil, fmt.Errorf("a comparação exige de 2 a %d alternativas (recebidas: %d)", max, len(values))
	}
	seen := map[string]bool{}
	var out []Alternative
	for _, v := range values {
		label, desc, ok := strings.Cut(v, ":")
		label, desc = strings.TrimSpace(label), strings.TrimSpace(desc)
		lower := strings.ToLower(label)
		switch {
		case !ok:
			return nil, fmt.Errorf("-alt %q: use \"<rótulo>: <descrição>\"", v)
		case !labelRe.MatchString(label) || label == "." || label == ".." || reservedLabels[lower]:
			return nil, fmt.Errorf("-alt: rótulo inválido %q (até 16 caracteres entre letras, números, '.', '_' e '-')", label)
		case seen[lower]:
			return nil, fmt.Errorf("-alt: rótulo repetido %q", label)
		case desc == "":
			return nil, errors.New("-alt " + label + ": descrição vazia")
		}
		seen[lower] = true
		out = append(out, Alternative{Label: label, Name: shortName(desc), Description: desc})
	}
	return out, nil
}

func sameAlternatives(a, b []Alternative) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Label != b[i].Label || a[i].Name != b[i].Name {
			return false
		}
	}
	return true
}

// ResolveAlternatives aplica a precedência: -alt e, depois, as fontes na ordem recebida.
func ResolveAlternatives(flags []Alternative, sources []Source, max int) Detection {
	var d Detection
	if len(flags) > 0 {
		d.Source, d.Alternatives = "-alt", flags
	}
	var diverging []string
	for _, s := range sources {
		alts := DetectSection(s.Text, max)
		if alts == nil {
			alts = DetectInline(s.Inline, max)
		}
		switch {
		case alts == nil:
		case d.Alternatives == nil:
			d.Source, d.Alternatives = s.Name, alts
		case !sameAlternatives(d.Alternatives, alts):
			diverging = append(diverging, s.Name)
		}
	}
	if len(diverging) > 0 {
		d.Warning = fmt.Sprintf("as alternativas de %s divergem das de %s; vale %s", strings.Join(diverging, ", "), d.Source, d.Source)
	}
	return d
}

// DemandSource monta a fonte de um arquivo de demanda: no texto corrido só vale a descrição original.
func DemandSource(name, content string) Source {
	inline, ok := Section(content, "Descrição Original")
	if !ok {
		inline = content
	}
	return Source{Name: name, Text: content, Inline: inline}
}

var derivedRe = regexp.MustCompile(`(?m)^COMPARE_ID:\s*\S+`)

// IsDerivedDemand informa se a demanda foi gerada por uma comparação.
func IsDerivedDemand(content string) bool { return derivedRe.MatchString(content) }
