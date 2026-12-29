package setupflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R2.3 — medição do projeto (PM-*)
// ---------------------------------------------------------------------------

func pmLines(n int) string { return strings.Repeat("x\n", n) }

// PM-H1: conta só código, ignora dependências, artefatos, minificados e bundles, e acha o maior arquivo.
func TestMeasureProjectCountsOnlySourceCode(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"a.go": pmLines(10), "src/grande.php": pmLines(1001), "src/limite.py": pmLines(1000),
		"sem_quebra_final.js": "a\nb", "README.md": pmLines(5000), "app.min.js": pmLines(3000),
		"src/bundle.js": strings.Repeat("y", 3<<20),
	}
	for _, d := range []string{".git", "node_modules", "vendor", "dist", "build", "coverage", ".makercycle", ".venv", "pkg/node_modules"} {
		files[d+"/x.go"] = pmLines(2000)
	}
	testutil.WriteFiles(t, root, files)
	m := MeasureProject(root, DefaultMetricsLimits, time.Now)
	want := ProjectMetrics{Files: 4, Lines: 10 + 1001 + 1000 + 2, LongFiles: 1, LargestFile: "src/grande.php", LargestLines: 1001}
	if m != want {
		t.Errorf("métricas = %+v; want %+v", m, want)
	}
}

// PM-E1: com o orçamento esgotado (arquivos ou relógio) devolve o que contou, marcado com `+`, sem travar.
func TestMeasureProjectBudget(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 30; i++ {
		testutil.WriteFiles(t, root, map[string]string{fmt.Sprintf("f%02d.go", i): "x\n"})
	}
	lim := DefaultMetricsLimits
	lim.MaxFiles = 5
	if m := MeasureProject(root, lim, time.Now); m.Files != 5 || !m.Truncated || !strings.Contains(m.Describe(), "5+ arquivos") {
		t.Errorf("limite de arquivos: %+v %q", m, m.Describe())
	}
	cur := time.Unix(0, 0)
	clock := func() time.Time { cur = cur.Add(500 * time.Millisecond); return cur }
	if m := MeasureProject(root, DefaultMetricsLimits, clock); !m.Truncated || m.Files >= 30 {
		t.Errorf("limite de tempo: %+v", m)
	}
	if DefaultMetricsLimits.MaxFiles != 20000 || DefaultMetricsLimits.MaxDuration != 2*time.Second || DefaultMetricsLimits.MaxFileSize != 2<<20 {
		t.Errorf("limites padrão = %+v", DefaultMetricsLimits)
	}
}

// PM-H2: os três sinais de "grande", nas bordas, e o texto que diz qual disparou.
func TestProjectMetricsIsLarge(t *testing.T) {
	cases := []struct {
		name   string
		m      ProjectMetrics
		large  bool
		reason string
	}{
		{"200 arquivos", ProjectMetrics{Files: 200, Lines: 20000, LongFiles: 2}, false, "projeto pequeno"},
		{"201 arquivos", ProjectMetrics{Files: 201, Lines: 900}, true, "projeto grande (201 arquivos)"},
		{"linhas", ProjectMetrics{Files: 150, Lines: 25000}, true, "projeto grande (25 mil linhas)"},
		{"poucos arquivos longos", ProjectMetrics{Files: 40, Lines: 15000, LongFiles: 6, LargestFile: "catalog/product.php", LargestLines: 5420}, true,
			"poucos arquivos (40), mas 6 passam de 1.000 linhas (maior: catalog/product.php, 5.420)"},
		{"um arquivo longo", ProjectMetrics{Files: 150, Lines: 5000, LongFiles: 1, LargestFile: "a.go", LargestLines: 1100}, false, "projeto pequeno"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.m.IsLarge(); got != tc.large {
				t.Errorf("IsLarge = %v; want %v", got, tc.large)
			}
			if got := tc.m.SizeReason(); got != tc.reason {
				t.Errorf("SizeReason = %q; want %q", got, tc.reason)
			}
		})
	}
	m := ProjectMetrics{Files: 1240, Lines: 186000, LongFiles: 14}
	if got, want := m.Describe(), "1.240 arquivos, 186 mil linhas, 14 passam de 1.000 linhas"; got != want {
		t.Errorf("Describe = %q; want %q", got, want)
	}
	if got, want := (ProjectMetrics{Files: 30, Lines: 900}).Describe(), "30 arquivos, 900 linhas"; got != want {
		t.Errorf("Describe = %q; want %q", got, want)
	}
}

// PM-E2 (critério 3): o prazo vale para toda entrada; uma árvore grande sem código não é percorrida inteira.
func TestMeasureProjectDeadlineCoversEveryEntry(t *testing.T) {
	const entries = 3000
	for name, create := range map[string]func(path string) error{
		"arquivos que não são código": func(p string) error { return os.WriteFile(p+".txt", nil, 0o644) },
		"pastas vazias":               func(p string) error { return os.Mkdir(p, 0o755) },
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for i := 0; i < entries; i++ {
				if err := create(filepath.Join(root, fmt.Sprintf("e%04d", i))); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			clock := func() time.Time { calls++; return time.Unix(0, 0).Add(time.Duration(calls) * 100 * time.Millisecond) }
			if m := MeasureProject(root, DefaultMetricsLimits, clock); !m.Truncated || m.Files != 0 {
				t.Errorf("prazo estourado: %+v; want Truncated sem arquivos", m)
			}
			// 2 s a 100 ms por consulta são cerca de 20 entradas.
			if calls < 10 || calls > 100 {
				t.Errorf("o relógio foi consultado %d vezes em %d entradas; want parar logo depois do prazo", calls, entries)
			}
			stopped := func() time.Time { return time.Unix(0, 0) }
			if m := MeasureProject(root, DefaultMetricsLimits, stopped); m.Truncated {
				t.Errorf("dentro do prazo não há corte: %+v", m)
			}
		})
	}
}

// PM-E3: o limite de arquivos continua contando só código; o que não é código depois do último não marca corte.
func TestMeasureProjectFileLimitIgnoresOtherFiles(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"a.go": "x\n", "b.go": "x\n", "z.txt": "x\n"})
	lim := DefaultMetricsLimits
	lim.MaxFiles = 2
	if m := MeasureProject(root, lim, time.Now); m.Files != 2 || m.Truncated {
		t.Errorf("métricas = %+v; want 2 arquivos, sem corte", m)
	}
}
