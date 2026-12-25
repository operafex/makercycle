package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 4: proteção de legado MC_FORBIDDEN_PATHS (forbidden_paths.go)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: FP-*)
// Referência: docs/references/prd-2-makercycle-v2.1.md (L7)
// ---------------------------------------------------------------------------

// FP-H1: lista separada por vírgulas, normalizada, sem vazios nem duplicatas.
func TestParseForbiddenPaths(t *testing.T) {
	got, err := parseForbiddenPaths(" vendor/, db/schema.rb ,,./legacy/billing/, vendor/ , config\\secrets ")
	if err != nil {
		t.Fatalf("parseForbiddenPaths: %v", err)
	}
	want := []string{"vendor/", "db/schema.rb", "legacy/billing/", "config/secrets"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseForbiddenPaths = %q; want %q", got, want)
	}
	for _, raw := range []string{"", "   ", " , ,"} {
		if got, err := parseForbiddenPaths(raw); err != nil || len(got) != 0 {
			t.Errorf("parseForbiddenPaths(%q) = %q, %v; want vazio sem erro", raw, got, err)
		}
	}
}

// FP-X1: caminhos absolutos, com "..", globs ou a raiz inteira são rejeitados.
func TestParseForbiddenPathsRejectsUnsafeEntries(t *testing.T) {
	for _, raw := range []string{"/etc/passwd", "C:/Windows", "../fora", "a/../../b", "vendor/*", "lib/?.rb", "app/[ab]", ".", "./"} {
		_, err := parseForbiddenPaths("ok/, " + raw)
		if err == nil {
			t.Errorf("parseForbiddenPaths(%q) deveria falhar", raw)
			continue
		}
		if !strings.Contains(err.Error(), "MC_FORBIDDEN_PATHS") {
			t.Errorf("erro deve citar MC_FORBIDDEN_PATHS: %v", err)
		}
	}
}

// FP-H2: resolveForbiddenPaths lê MC_FORBIDDEN_PATHS via getenv.
func TestResolveForbiddenPaths(t *testing.T) {
	got, err := resolveForbiddenPaths(func(k string) string {
		if k == "MC_FORBIDDEN_PATHS" {
			return "vendor/,db/schema.rb"
		}
		return ""
	})
	if err != nil || !reflect.DeepEqual(got, []string{"vendor/", "db/schema.rb"}) {
		t.Errorf("resolveForbiddenPaths = %q, %v", got, err)
	}
}

// FP-H3/FP-E1: "/" final = prefixo de pasta; sem "/" = arquivo exato ou pasta; sem falso positivo por prefixo de nome.
func TestMatchForbiddenPath(t *testing.T) {
	rules := []string{"vendor/", "db/schema.rb", "legacy/billing"}
	cases := []struct {
		file, rule string
		hit        bool
	}{
		{"vendor/rails/x.rb", "vendor/", true},
		{"./vendor/a.rb", "vendor/", true},
		{"db/schema.rb", "db/schema.rb", true},
		{"legacy/billing", "legacy/billing", true},
		{"legacy/billing/invoice.rb", "legacy/billing", true},
		{"legacy/billing_v2/x.rb", "", false},
		{"db/schema.rb.bak", "", false},
		{"vendored/x.rb", "", false},
		{"app/vendor/x.rb", "", false},
		{"Vendor/x.rb", "", false},
	}
	for _, c := range cases {
		rule, hit := matchForbiddenPath(c.file, rules)
		if hit != c.hit || rule != c.rule {
			t.Errorf("matchForbiddenPath(%q) = %q, %v; want %q, %v", c.file, rule, hit, c.rule, c.hit)
		}
	}
	if _, hit := matchForbiddenPath("vendor/x", nil); hit {
		t.Error("sem regras nada é proibido")
	}
}

// FP-H4: violações na ordem dos arquivos alterados, com a regra que casou.
func TestForbiddenPathViolations(t *testing.T) {
	got := forbiddenPathViolations([]string{"app/a.rb", "vendor/x.rb", "db/schema.rb"}, []string{"vendor/", "db/schema.rb"})
	want := []forbiddenViolation{{File: "vendor/x.rb", Rule: "vendor/"}, {File: "db/schema.rb", Rule: "db/schema.rb"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("forbiddenPathViolations = %+v; want %+v", got, want)
	}
	if got := forbiddenPathViolations([]string{"app/a.rb"}, []string{"vendor/"}); len(got) != 0 {
		t.Errorf("sem violações: %+v", got)
	}
}

// FP-H5/FP-E2: instrução por papel; vazia sem caminhos ou com papel desconhecido.
func TestForbiddenPathsInstruction(t *testing.T) {
	paths := []string{"vendor/", "db/schema.rb"}
	wants := map[string][]string{
		"PLANNER":    {"Arquivos:"},
		"CRITIC":     {"SPEC_STATUS: REVISION_REQUIRED"},
		"MAKER":      {"PROIBIDO"},
		"AUDITOR":    {"git diff --name-only", "SEC_STATUS: VULNERABILITY_FOUND", "HIGH"},
		"GATEKEEPER": {"git diff --name-only", "DECISION: RETRY_EXECUTION", "DECISION: ESCALATE_PLANNER"},
	}
	for role, extra := range wants {
		got := forbiddenPathsInstruction(role, paths)
		for _, want := range append([]string{"MC_FORBIDDEN_PATHS", "`vendor/`", "`db/schema.rb`"}, extra...) {
			if !strings.Contains(got, want) {
				t.Errorf("forbiddenPathsInstruction(%q) deve conter %q: %s", role, want, got)
			}
		}
		if !strings.HasPrefix(got, " ") {
			t.Errorf("instrução de %s deve começar com espaço (sufixo de prompt)", role)
		}
		if strings.Contains(got, "REJECT_RETRY") {
			t.Errorf("instrução de %s não pode usar o literal inexistente REJECT_RETRY", role)
		}
		if forbiddenPathsInstruction(role, nil) != "" {
			t.Errorf("sem MC_FORBIDDEN_PATHS a instrução de %s deve ser vazia", role)
		}
	}
	if forbiddenPathsInstruction("SCOUT", paths) != "" {
		t.Error("papel desconhecido deve devolver vazio")
	}
}

// FP-H6: na 4A, violação reprova o VERIFY_REPORT.md (ALL_CHECKS_PASSED: false) e lista os arquivos.
func TestApplyForbiddenPathsCheckFails(t *testing.T) {
	p := filepath.Join(t.TempDir(), "VERIFY_REPORT.md")
	testutil.WriteTestFile(t, p, "# Relatório de Verificação Determinística (Etapa 4A)\n\nALL_CHECKS_PASSED: true\nStack: Go\n\n## Suíte de Testes — PASSED\n")
	ok, err := applyForbiddenPathsCheck(p, []string{"vendor/"}, []string{"app/a.rb", "vendor/x.rb"})
	if err != nil || ok {
		t.Fatalf("applyForbiddenPathsCheck = %v, %v; want false, nil", ok, err)
	}
	b, _ := os.ReadFile(p)
	got := string(b)
	for _, want := range []string{"ALL_CHECKS_PASSED: false", "## Caminhos Proibidos (MC_FORBIDDEN_PATHS) — FAILED",
		"FORBIDDEN_PATHS_TOUCHED: true", "- `vendor/x.rb` (regra: `vendor/`)", "## Suíte de Testes — PASSED"} {
		if !strings.Contains(got, want) {
			t.Errorf("VERIFY_REPORT.md deve conter %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "ALL_CHECKS_PASSED: true") {
		t.Error("ALL_CHECKS_PASSED: true deve ser trocado por false")
	}
}

// FP-H7/FP-E3: sem violação acrescenta seção PASSED sem mexer no veredito; sem regras não toca no arquivo.
func TestApplyForbiddenPathsCheckPassesAndNoop(t *testing.T) {
	p := filepath.Join(t.TempDir(), "VERIFY_REPORT.md")
	orig := "ALL_CHECKS_PASSED: false\n"
	testutil.WriteTestFile(t, p, orig)
	ok, err := applyForbiddenPathsCheck(p, []string{"vendor/"}, []string{"app/a.rb"})
	if err != nil || !ok {
		t.Fatalf("sem violação: %v, %v", ok, err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "ALL_CHECKS_PASSED: false") || !strings.Contains(string(b), "FORBIDDEN_PATHS_TOUCHED: false") ||
		!strings.Contains(string(b), "— PASSED") {
		t.Errorf("seção PASSED sem alterar o veredito dos testes:\n%s", b)
	}

	q := filepath.Join(t.TempDir(), "VERIFY_REPORT.md")
	testutil.WriteTestFile(t, q, orig)
	if ok, err := applyForbiddenPathsCheck(q, nil, []string{"vendor/x.rb"}); err != nil || !ok {
		t.Errorf("sem MC_FORBIDDEN_PATHS: %v, %v", ok, err)
	}
	if b, _ := os.ReadFile(q); string(b) != orig {
		t.Errorf("sem regras o relatório não muda: %q", b)
	}
}

// FP-X2: relatório ausente com regras configuradas devolve erro e reprova.
func TestApplyForbiddenPathsCheckMissingReport(t *testing.T) {
	ok, err := applyForbiddenPathsCheck(filepath.Join(t.TempDir(), "nada.md"), []string{"vendor/"}, nil)
	if err == nil || ok {
		t.Errorf("relatório ausente: ok=%v err=%v; want false + erro", ok, err)
	}
}

// FP-H8/FP-X3: arquivos alterados = git diff --name-only HEAD + não rastreados, ordenados e sem duplicatas.
func TestGitChangedFilesWith(t *testing.T) {
	var calls [][]string
	run := func(args ...string) (string, error) {
		calls = append(calls, args)
		switch args[0] {
		case "diff":
			return "vendor/x.rb\napp/a.rb\n\n", nil
		case "ls-files":
			return "new/file.rb\napp/a.rb\n", nil
		}
		return "", errors.New("inesperado")
	}
	got, err := gitChangedFilesWith(run)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"app/a.rb", "new/file.rb", "vendor/x.rb"}; !reflect.DeepEqual(got, want) {
		t.Errorf("gitChangedFilesWith = %q; want %q", got, want)
	}
	wantCalls := [][]string{{"diff", "--name-only", "HEAD"}, {"ls-files", "--others", "--exclude-standard"}}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("chamadas = %q; want %q", calls, wantCalls)
	}

	_, err = gitChangedFilesWith(func(args ...string) (string, error) { return "", errors.New("fatal: bad revision 'HEAD'") })
	if err == nil {
		t.Error("falha do git deve devolver erro")
	}
}
