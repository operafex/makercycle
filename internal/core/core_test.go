package core

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/testutil"
)

func TestSlugify(t *testing.T) {
	cases := []struct {
		id, in, want string
	}{
		{"S-H1", "Criar API de Usuários", "criar-api-de-usuários"},
		{"S-H2", "Etapa 2 do Loop", "etapa-2-do-loop"},
		{"S-H3", "já-existe", "já-existe"},
		{"S-E1", "  --Olá,   Mundo!!  ", "olá-mundo"},
		{"S-E2", "a___b...c", "a-b-c"},
		{"S-E3", "UPPER lower", "upper-lower"},
		{"S-E4", "tab\tnew\nline", "tab-new-line"},
		{"S-E5", "emoji 🚀 rocket", "emoji-rocket"},
		{"S-E6", "١٢٣ árabe", "١٢٣-árabe"},
		{"S-X1", "", "demanda"},
		{"S-X2", "!!!", "demanda"},
		{"S-X3", "   ", "demanda"},
		{"S-X4", "🚀🔥", "demanda"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			if got := Slugify(c.in); got != c.want {
				t.Errorf("slugify(%q) = %q; want %q", c.in, got, c.want)
			}
		})
	}
}

func TestSlugifyTruncatesAt45Runes(t *testing.T) {
	// S-E7: corte por runes (não por bytes) — nunca gera UTF-8 inválido.
	got := Slugify(strings.Repeat("ã", 100))
	if n := len([]rune(got)); n != 45 {
		t.Errorf("esperava 45 runes, obtive %d (%q)", n, got)
	}
	if !utf8.ValidString(got) {
		t.Errorf("slug com UTF-8 inválido: %q", got)
	}
}

func TestSlugifyTruncationDoesNotEndWithDash(t *testing.T) {
	// S-E8: rune 45 cai num separador → hífen final removido.
	in := strings.Repeat("a", 44) + " bbbb"
	got := Slugify(in)
	if got != strings.Repeat("a", 44) {
		t.Errorf("slugify(%q) = %q; want 44 'a' sem hífen final", in, got)
	}
}

func TestSlugifyExactly45RunesUnchanged(t *testing.T) {
	// S-E9: fronteira — 45 runes exatos não são cortados.
	in := strings.Repeat("b", 45)
	if got := Slugify(in); got != in {
		t.Errorf("slugify(45 runes) = %q; want inalterado", got)
	}
}

func TestSlugifyIsIdempotent(t *testing.T) {
	// S-E10
	for _, in := range []string{"Criar API de Usuários", "  --Olá,   Mundo!!  ", strings.Repeat("xy ", 40)} {
		once := Slugify(in)
		if twice := Slugify(once); twice != once {
			t.Errorf("não idempotente: slugify(%q)=%q, slugify(slugify)=%q", in, once, twice)
		}
	}
}

func TestSlugifyKeepsCombiningMarks(t *testing.T) {
	// S-R1 (RED): texto em NFD (comum em nomes de arquivo no macOS) não pode
	// quebrar a palavra no diacrítico combinante. "decisão" em NFD = "decisa"+U+0303+"o".
	cases := []struct{ in, want string }{
		{"decisão final", "decisão-final"},
		{"café com leite", "café-com-leite"},
	}
	for _, c := range cases {
		if got := Slugify(c.in); got != c.want {
			t.Errorf("slugify(%q) = %q; want %q (marca combinante deve ser preservada)", c.in, got, c.want)
		}
	}
}

func TestParseJSONUsage(t *testing.T) {
	cases := []struct {
		id       string
		raw      string
		text     string
		stats    TokenStats
		hasUsage bool
		ok       bool
	}{
		{"P-H1", `{"result":"oi","usage":{"input_tokens":10,"output_tokens":5}}`,
			"oi", TokenStats{Input: 10, Output: 5, Total: 15}, true, true},
		{"P-H2", `{"response":"oi","usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5,"totalTokenCount":15}}`,
			"oi", TokenStats{Input: 10, Output: 5, Total: 15}, true, true},
		{"P-H3", `{"content":"c","usage":{"prompt_tokens":7,"completion_tokens":3,"total_tokens":11}}`,
			"c", TokenStats{Input: 7, Output: 3, Total: 11}, true, true},
		{"P-H4", "banner da CLI\n{\"result\":\"ok\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}\n",
			"ok", TokenStats{Input: 1, Output: 1, Total: 2}, true, true},
		{"P-E1", `{"usage":{"input_tokens":1,"output_tokens":2},"usageMetadata":{"totalTokenCount":99}}`,
			"", TokenStats{Input: 1, Output: 2, Total: 3}, true, true},
		{"P-E2", `{"result":"","response":"segundo"}`,
			"segundo", TokenStats{}, false, true},
		{"P-E3", `{"result":42,"text":"t"}`,
			"t", TokenStats{}, false, true},
		{"P-E4", `{"result":"r","response":"s","content":"c","text":"t","message":"m"}`,
			"r", TokenStats{}, false, true},
		{"P-E5", `{"message":"m","usage":"não-é-mapa"}`,
			"m", TokenStats{}, false, true},
		{"P-E6", `{"result":"r","usage":{"input_tokens":0,"output_tokens":0}}`,
			"r", TokenStats{}, false, true},
		{"P-E7", `{"result":"r","usage":{"input_tokens":"10","output_tokens":"5"}}`,
			"r", TokenStats{}, false, true},
		{"P-E8", `{"usage":{"total_tokens":50}}`,
			"", TokenStats{Total: 50}, true, true},
		{"P-E9", `{}`, "", TokenStats{}, false, true},
		{"P-X1", "texto sem json", "", TokenStats{}, false, false},
		{"P-X2", "", "", TokenStats{}, false, false},
		{"P-X3", "} invertido {", "", TokenStats{}, false, false},
		{"P-X4", `{"result": "truncado"`, "", TokenStats{}, false, false},
		{"P-X5", `{not json}`, "", TokenStats{}, false, false},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			text, stats, has, ok := ParseJSONUsage(c.raw)
			if text != c.text || stats != c.stats || has != c.hasUsage || ok != c.ok {
				t.Errorf("parseJSONUsage(%q)\n got:  text=%q stats=%+v has=%v ok=%v\n want: text=%q stats=%+v has=%v ok=%v",
					c.raw, text, stats, has, ok, c.text, c.stats, c.hasUsage, c.ok)
			}
		})
	}
}

func TestParseJSONUsageNeverMarksEstimated(t *testing.T) {
	// P-E10: dados vindos do JSON são reais, nunca estimados.
	_, s, _, _ := ParseJSONUsage(`{"usage":{"input_tokens":3,"output_tokens":4}}`)
	if s.Estimated {
		t.Errorf("Estimated deveria ser false: %+v", s)
	}
}

func TestParseJSONUsageToleratesBraceNoise(t *testing.T) {
	// P-R1 (RED): execCapture mescla stdout+stderr; avisos com chaves antes ou
	// depois do payload não podem invalidar o JSON válido.
	payload := `{"result":"ok","usage":{"input_tokens":10,"output_tokens":5}}`
	cases := map[string]string{
		"P-R1a ruído antes":  "[warn] config {legacy} ignorada\n" + payload,
		"P-R1b ruído depois": payload + "\n[info] done {ok}",
		"P-R1c ambos":        "{x}\n" + payload + "\n{y}",

		"P-R1d log JSON sem chaves conhecidas antes": `{"level":"warn","msg":"slow"}` + "\n" + payload,
	}
	want := TokenStats{Input: 10, Output: 5, Total: 15}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			text, s, has, ok := ParseJSONUsage(raw)
			if !ok || !has || text != "ok" || s != want {
				t.Errorf("parseJSONUsage(%q) = text=%q stats=%+v has=%v ok=%v; want text=\"ok\" stats=%+v has=true ok=true",
					raw, text, s, has, ok, want)
			}
		})
	}
}

func TestExtractOrEstimateTokensParsesReportedUsage(t *testing.T) {
	cases := []struct {
		id, out  string
		in, outN int
	}{
		{"T-H1", `{"input_tokens": 12, "output_tokens": 34}`, 12, 34},
		{"T-H2", "prompt_tokens=7 completion_tokens=8", 7, 8},
		{"T-H3", "Input Tokens: 100\nOutput Tokens: 200", 100, 200},
		{"T-H4", "candidates-tokens: 5 input-tokens: 6", 6, 5},
		{"T-H5", "output_tokens: 9 ... input_tokens: 3", 3, 9},
		{"T-E1", `{"cache_creation_input_tokens": 9000, "input_tokens": 12, "output_tokens": 34}`, 12, 34},
		{"T-E2", `{"cache_read_input_tokens": 500, "max_output_tokens": 4096, "input_tokens": 1, "output_tokens": 2}`, 1, 2},
		{"T-E3", "input_tokens: 0 output_tokens: 0", 0, 0},
		{"T-E4", "INPUT_TOKENS='4' OUTPUT_TOKENS='6'", 4, 6},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			s := ExtractOrEstimateTokens("prompt qualquer", c.out)
			want := TokenStats{Input: c.in, Output: c.outN, Total: c.in + c.outN, Estimated: false}
			if s != want {
				t.Errorf("extractOrEstimateTokens(_, %q) = %+v; want %+v", c.out, s, want)
			}
		})
	}
}

func TestExtractOrEstimateTokensFallsBackToEstimate(t *testing.T) {
	prompt := strings.Repeat("p", 400) // 400/4 + 1200 = 1300
	output := strings.Repeat("o", 80)  // 80/4 = 20
	want := TokenStats{Input: 1300, Output: 20, Total: 1320, Estimated: true}
	cases := map[string]string{
		"T-X1 sem métricas":       output,
		"T-X2 só input":           "input_tokens: 5" + strings.Repeat("o", 80-len("input_tokens: 5")),
		"T-X3 só output":          "output_tokens: 5" + strings.Repeat("o", 80-len("output_tokens: 5")),
		"T-X4 overflow int":       "input_tokens: 99999999999999999999999 output_tokens: 1" + strings.Repeat("o", 80-len("input_tokens: 99999999999999999999999 output_tokens: 1")),
		"T-X5 número negativo":    "input_tokens: -5 output_tokens: -9" + strings.Repeat("o", 80-len("input_tokens: -5 output_tokens: -9")),
		"T-X6 prefixo colado (_)": "my_input_tokens: 5 my_output_tokens: 6" + strings.Repeat("o", 80-len("my_input_tokens: 5 my_output_tokens: 6")),
	}
	for name, out := range cases {
		t.Run(name, func(t *testing.T) {
			if len(out) != 80 {
				t.Fatalf("fixture inválida: len=%d", len(out))
			}
			if s := ExtractOrEstimateTokens(prompt, out); s != want {
				t.Errorf("extractOrEstimateTokens = %+v; want %+v", s, want)
			}
		})
	}
}

func TestExtractOrEstimateTokensEmptyInputs(t *testing.T) {
	// T-E5: prompt e saída vazios → apenas o overhead fixo de 1200.
	want := TokenStats{Input: 1200, Output: 0, Total: 1200, Estimated: true}
	if s := ExtractOrEstimateTokens("", ""); s != want {
		t.Errorf("got %+v; want %+v", s, want)
	}
}

func TestExtractOrEstimateTokensEstimateUsesBytes(t *testing.T) {
	// T-E6: estimativa é por bytes (len), não por runes — "ã" = 2 bytes.
	s := ExtractOrEstimateTokens(strings.Repeat("ã", 8), strings.Repeat("ã", 8))
	if s.Input != 1204 || s.Output != 4 || s.Total != 1208 || !s.Estimated {
		t.Errorf("got %+v; want {1204 4 1208 true}", s)
	}
}

func TestExtractOrEstimateTokensThousandsSeparator(t *testing.T) {
	// T-R1 (RED): resumos legíveis de CLIs usam separador de milhar.
	cases := []struct {
		out      string
		in, outN int
	}{
		{"Input tokens: 12,345\nOutput tokens: 1,002", 12345, 1002},
		{"input_tokens: 1,234,567 output_tokens: 89", 1234567, 89},
		{`{"input_tokens": 12,"output_tokens": 34}`, 12, 34}, // vírgula JSON NÃO é separador
	}
	for _, c := range cases {
		s := ExtractOrEstimateTokens("p", c.out)
		want := TokenStats{Input: c.in, Output: c.outN, Total: c.in + c.outN}
		if s != want {
			t.Errorf("extractOrEstimateTokens(_, %q) = %+v; want %+v", c.out, s, want)
		}
	}
}

func TestEnsureDocsDirs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	if err := EnsureDocsDirs(dir); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"demands", "logs"} {
		if fi, err := os.Stat(filepath.Join(dir, sub)); err != nil || !fi.IsDir() {
			t.Errorf("pasta %s não criada: %v", sub, err)
		}
	}
}

func TestEnsureDocsStructureSection(t *testing.T) {
	dir := t.TempDir()
	ctx := filepath.Join(dir, "PROJECT_CONTEXT.md")
	_ = os.WriteFile(ctx, []byte("# Contexto"), 0644)
	for i := 0; i < 2; i++ { // idempotente
		if err := EnsureDocsStructureSection(ctx, "docs"); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(ctx)
	got := string(b)
	if strings.Count(got, docsStructureMarker) != 1 {
		t.Errorf("seção deveria aparecer uma vez:\n%s", got)
	}
	for _, want := range []string{"docs/demands/", "docs/logs/", "docs/references/", "demands/INDEX.md", "Log de Execução"} {
		if !strings.Contains(got, want) {
			t.Errorf("seção sem %q:\n%s", want, got)
		}
	}
	if err := EnsureDocsStructureSection(filepath.Join(dir, "nao-existe.md"), "docs"); err == nil {
		t.Error("esperava erro para arquivo inexistente")
	}
}

func TestWithSpinnerTTY(t *testing.T) {
	var buf bytes.Buffer
	ran := false
	WithSpinnerTo(&buf, true, "ETAPA 1: PLAN — PLANNER | opus", func() {
		ran = true
		time.Sleep(250 * time.Millisecond)
	})
	out := buf.String()
	if !ran {
		t.Fatal("fn não executou")
	}
	if !strings.Contains(out, "[ETAPA 1: PLAN — PLANNER | opus] Processando... (00:0") {
		t.Errorf("linha do spinner ausente: %q", out)
	}
	if !strings.Contains(out, "\r\033[K") || !strings.HasSuffix(out, "\r\033[K") {
		t.Errorf("deveria redesenhar na mesma linha e limpar ao final: %q", out)
	}
	if !strings.Contains(out, spinnerFrames[0]) || !strings.Contains(out, spinnerFrames[1]) {
		t.Errorf("frames Braille ausentes: %q", out)
	}
}

func TestWithSpinnerNonTTY(t *testing.T) {
	var buf bytes.Buffer
	WithSpinnerTo(&buf, false, "ETAPA 3", func() { time.Sleep(150 * time.Millisecond) })
	out := buf.String()
	if out != "[AGUARDE] [ETAPA 3] Processando...\n" {
		t.Errorf("saída inesperada: %q", out)
	}
	if strings.Contains(out, "\033") || strings.Contains(out, "\r") {
		t.Error("fora de TTY não pode haver ANSI/CR")
	}
}

func TestFormatElapsed(t *testing.T) {
	if got := FormatElapsed(74 * time.Second); got != "01:14" {
		t.Errorf("got %s", got)
	}
	if got := FormatElapsed(0); got != "00:00" {
		t.Errorf("got %s", got)
	}
}

func TestCheckBinaries(t *testing.T) {
	lp := func(n string) (string, error) {
		if n == "agy" {
			return "", os.ErrNotExist
		}
		return "/bin/" + n, nil
	}
	got := CheckBinaries([]string{"claude", "agy", "claude", "", "npx", "git"}, lp)
	if len(got) != 4 {
		t.Fatalf("deveria deduplicar: %+v", got)
	}
	if !got[0].Found || got[0].Path != "/bin/claude" || got[1].Found || got[1].Name != "agy" {
		t.Errorf("status incorreto: %+v", got)
	}
}

func TestResolveStage(t *testing.T) {
	cases := []struct {
		stage   int
		want    int
		wantErr bool
	}{
		{1, 1, false},
		{3, 3, false},
		{4, 4, false}, // retomada na Etapa 4 (AUDITOR)
		{5, 5, false}, // retomada na Etapa 5 (GATEKEEPER)
		{6, 0, true},
		{0, 0, true},
	}
	for _, c := range cases {
		got, err := ResolveStage(c.stage)
		if (err != nil) != c.wantErr || (!c.wantErr && got != c.want) {
			t.Errorf("resolveStage(%+v) = %d, %v", c, got, err)
		}
	}
}

func TestParseJSONUsageSumsCacheTokens(t *testing.T) {
	_, s, has, ok := ParseJSONUsage(`{"result":"r","usage":{"input_tokens":10,"output_tokens":5,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000}}`)
	want := TokenStats{Input: 1110, Output: 5, Total: 1115}
	if !ok || !has || s != want {
		t.Errorf("got %+v has=%v ok=%v; want %+v", s, has, ok, want)
	}
	_, s, _, _ = ParseJSONUsage(`{"result":"r","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":null}}`)
	if s.Input != 10 {
		t.Errorf("cache nulo não deve alterar Input: %+v", s)
	}
}

func TestEnsureDocsDirsCreatesReferencesWithGitkeep(t *testing.T) {
	docs := filepath.Join(t.TempDir(), "docs")
	for i := 0; i < 2; i++ { // idempotente
		if err := EnsureDocsDirs(docs); err != nil {
			t.Fatal(err)
		}
	}
	if info, err := os.Stat(filepath.Join(docs, "references", ".gitkeep")); err != nil || info.IsDir() {
		t.Errorf("docs/references/.gitkeep ausente: %v", err)
	}
}

func TestEnsureMakerCycleDirs(t *testing.T) {
	testutil.ChdirTemp(t)
	if err := EnsureMakerCycleDirs(); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"agents", "config", "state", "telemetry"} {
		if info, err := os.Stat(filepath.Join(".makercycle", sub)); err != nil || !info.IsDir() {
			t.Errorf(".makercycle/%s ausente: %v", sub, err)
		}
	}
}

func TestStringListFlagIsRepeatable(t *testing.T) {
	var l StringList
	_ = l.Set("a")
	_ = l.Set("b")
	if len(l) != 2 || l.String() != "a,b" {
		t.Errorf("got %v", l)
	}
}
