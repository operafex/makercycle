package main

import (
	"path/filepath"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 7: detecção da stack PHP sem suíte unitária (OpenCart) em stack.go
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: PH-*)
// Referência: docs/references/prd-2-makercycle-v2.1.md (L9)
// ---------------------------------------------------------------------------

// PH-H1: comando determinístico de sintaxe sobre os PHP alterados (HEAD + não rastreados, sem removidos).
func TestPHPSyntaxCheckCmd(t *testing.T) {
	want := "{ git diff --name-only --diff-filter=d HEAD -- '*.php'; git ls-files --others --exclude-standard -- '*.php'; } | sort -u | xargs -r -n1 php -l"
	if phpSyntaxCheckCmd != want {
		t.Errorf("phpSyntaxCheckCmd = %q; want %q", phpSyntaxCheckCmd, want)
	}
}

// PH-H2: composer.json sem phpunit/phpstan (caso OpenCart) usa a checagem de sintaxe.
func TestDetectStackPHPWithoutUnitSuite(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteTestFile(t, filepath.Join(dir, "composer.json"), `{"name": "opencart/opencart"}`)
	got, ok := detectStack(dir)
	want := core.StackConfig{Name: "PHP", TestCmd: phpSyntaxCheckCmd, TypeCmd: "", LintCmd: ""}
	if !ok || got != want {
		t.Errorf("detectStack = %+v, %v; want %+v", got, ok, want)
	}
}

// PH-H3: com phpunit.xml(.dist) e phpstan.neon(.dist), usa PHPUnit e PHPStan.
func TestDetectStackPHPWithPHPUnitAndPHPStan(t *testing.T) {
	for _, files := range [][2]string{{"phpunit.xml", "phpstan.neon"}, {"phpunit.xml.dist", "phpstan.neon.dist"}} {
		dir := t.TempDir()
		testutil.WriteTestFile(t, filepath.Join(dir, "composer.json"), `{}`)
		testutil.WriteTestFile(t, filepath.Join(dir, files[0]), "<phpunit/>")
		testutil.WriteTestFile(t, filepath.Join(dir, files[1]), "parameters:\n")
		got, ok := detectStack(dir)
		want := core.StackConfig{Name: "PHP", TestCmd: "vendor/bin/phpunit", TypeCmd: "", LintCmd: "vendor/bin/phpstan analyse --no-progress"}
		if !ok || got != want {
			t.Errorf("%v: detectStack = %+v, %v; want %+v", files, got, ok, want)
		}
	}
}

// PH-E1: prioridade: Go e Rails vencem PHP; PHP vence Node (composer.json + package.json).
func TestDetectStackPHPPriority(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteTestFile(t, filepath.Join(dir, "composer.json"), `{}`)
	testutil.WriteTestFile(t, filepath.Join(dir, "package.json"), `{"scripts": {"lint": "eslint ."}}`)
	if got, _ := detectStack(dir); got.Name != "PHP" {
		t.Errorf("composer.json + package.json: %q; want PHP", got.Name)
	}
	testutil.WriteTestFile(t, filepath.Join(dir, "go.mod"), "module x\n")
	if got, _ := detectStack(dir); got.Name != "Go" {
		t.Errorf("go.mod vence: %q", got.Name)
	}
	rails := t.TempDir()
	testutil.WriteTestFile(t, filepath.Join(rails, "composer.json"), `{}`)
	testutil.WriteTestFile(t, filepath.Join(rails, "Gemfile"), "gem 'rails'\n")
	if got, _ := detectStack(rails); got.Name != "Ruby on Rails" {
		t.Errorf("Rails vence PHP: %q", got.Name)
	}
}

// PH-E2: diretório composer.json (não arquivo) não é detectado.
func TestDetectStackPHPIgnoresComposerDirectory(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteTestFile(t, filepath.Join(dir, "composer.json", "x"), "")
	if _, ok := detectStack(dir); ok {
		t.Error("composer.json como diretório não indica projeto PHP")
	}
}
