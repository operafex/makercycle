package setupflow

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/projectsetup"
)

// Sinais de "projeto grande": basta um deles. Ajuste aqui para mudar a proposta.
const (
	largeProjectFiles     = 200   // mais que isso de arquivos de código
	largeProjectLines     = 20000 // mais que isso de linhas
	longFileLines         = 1000  // arquivo "longo" tem mais que isso
	largeProjectLongFiles = 3     // arquivos longos a partir desta quantidade
)

// MetricsLimits é o orçamento da varredura.
type MetricsLimits struct {
	MaxFiles    int
	MaxDuration time.Duration
	MaxFileSize int64
}

// DefaultMetricsLimits é o orçamento usado pelo setup e pelas dicas.
var DefaultMetricsLimits = MetricsLimits{MaxFiles: 20000, MaxDuration: 2 * time.Second, MaxFileSize: 2 << 20}

// ProjectMetrics resume o código do projeto. Truncated indica que o orçamento acabou.
type ProjectMetrics struct {
	Files, Lines, LongFiles int
	LargestFile             string
	LargestLines            int
	Truncated               bool
}

var metricsSkipDirs = map[string]bool{"node_modules": true, "vendor": true, "dist": true, "build": true, "coverage": true, "target": true}

// MeasureProject conta arquivos e linhas de código de root, sem dependências, artefatos e bundles.
func MeasureProject(root string, lim MetricsLimits, now func() time.Time) ProjectMetrics {
	exts := map[string]bool{}
	for _, e := range projectsetup.CodeFileExtensions {
		exts[e] = true
	}
	var m ProjectMetrics
	deadline := now().Add(lim.MaxDuration)
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		// O prazo vale para toda entrada: uma árvore grande sem código também é cortada.
		if now().After(deadline) {
			m.Truncated = true
			return fs.SkipAll
		}
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || metricsSkipDirs[name]) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !exts[strings.ToLower(filepath.Ext(name))] || strings.Contains(name, ".min.") {
			return nil
		}
		if m.Files >= lim.MaxFiles {
			m.Truncated = true
			return fs.SkipAll
		}
		if info, infoErr := d.Info(); infoErr != nil || info.Size() > lim.MaxFileSize {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		lines := bytes.Count(data, []byte{'\n'})
		if len(data) > 0 && data[len(data)-1] != '\n' {
			lines++
		}
		m.Files++
		m.Lines += lines
		if lines > longFileLines {
			m.LongFiles++
		}
		if lines > m.LargestLines {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				rel = path
			}
			m.LargestFile, m.LargestLines = filepath.ToSlash(rel), lines
		}
		return nil
	})
	return m
}

// IsLarge informa se algum dos três sinais de "grande" disparou.
func (m ProjectMetrics) IsLarge() bool {
	return m.Files > largeProjectFiles || m.Lines > largeProjectLines || m.LongFiles >= largeProjectLongFiles
}

// SizeReason diz qual sinal disparou.
func (m ProjectMetrics) SizeReason() string {
	switch {
	case m.Files > largeProjectFiles:
		return fmt.Sprintf("projeto grande (%s arquivos)", formatCount(m.Files))
	case m.LongFiles >= largeProjectLongFiles:
		return fmt.Sprintf("poucos arquivos (%s), mas %s passam de %s linhas (maior: %s, %s)",
			formatCount(m.Files), formatCount(m.LongFiles), formatCount(longFileLines), m.LargestFile, formatCount(m.LargestLines))
	case m.Lines > largeProjectLines:
		return fmt.Sprintf("projeto grande (%s linhas)", formatLines(m.Lines))
	}
	return "projeto pequeno"
}

// Describe resume os números em uma linha; com o orçamento esgotado eles aparecem com "+".
func (m ProjectMetrics) Describe() string {
	plus := ""
	if m.Truncated {
		plus = "+"
	}
	noun := func(n int, one, many string) string {
		if n == 1 && !m.Truncated {
			return one
		}
		return many
	}
	s := fmt.Sprintf("%s%s %s, %s%s %s", formatCount(m.Files), plus, noun(m.Files, "arquivo", "arquivos"),
		formatLines(m.Lines), plus, noun(m.Lines, "linha", "linhas"))
	switch {
	case m.LongFiles == 1:
		s += fmt.Sprintf(", 1 passa de %s linhas", formatCount(longFileLines))
	case m.LongFiles > 1:
		s += fmt.Sprintf(", %s passam de %s linhas", formatCount(m.LongFiles), formatCount(longFileLines))
	}
	return s
}

// formatCount escreve o número com "." como separador de milhar.
func formatCount(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

func formatLines(n int) string {
	if n >= 1000 {
		return formatCount(n/1000) + " mil"
	}
	return formatCount(n)
}
