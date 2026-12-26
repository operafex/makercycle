package runlog

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestRunLogFileCreationAndContent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	l, err := InitRunLog(dir, "minha-demanda")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}_\d{6}-minha-demanda\.log$`).MatchString(l.Name) {
		t.Errorf("nome de log inesperado: %s", l.Name)
	}
	if want := filepath.ToSlash(filepath.Join(dir, "logs", l.Name)); want != l.Path {
		t.Errorf("Path = %s; want %s", l.Path, want)
	}

	prev := Current
	Current = l
	defer func() { Current = prev }()

	full := strings.Repeat("linha longa de resposta\n", 500)
	LogEvent("evento %d", 42)
	LogBlock("RESPOSTA", full)
	LogBlock("SEM-NEWLINE", "abc")
	l.Close()

	b, err := os.ReadFile(filepath.Join(dir, "logs", l.Name))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if !regexp.MustCompile(`(?m)^\[\d{2}:\d{2}:\d{2}\] evento 42$`).MatchString(got) {
		t.Errorf("evento sem timestamp:\n%s", got)
	}
	if !strings.Contains(got, full) {
		t.Error("resposta completa deveria estar no log sem cortes")
	}
	if !strings.Contains(got, "INÍCIO: SEM-NEWLINE") || !strings.Contains(got, "FIM: SEM-NEWLINE") {
		t.Errorf("delimitadores ausentes:\n%s", got)
	}
	if strings.Contains(got, "\033") {
		t.Error("log não deve conter códigos ANSI")
	}
}

func TestLogFunctionsNoopWithoutActiveLog(t *testing.T) {
	prev := Current
	Current = nil
	defer func() { Current = prev }()
	LogEvent("nada")
	LogBlock("nada", "nada")
}

func TestRunLogStripsANSI(t *testing.T) {
	l, err := InitRunLog(t.TempDir(), "ansi")
	if err != nil {
		t.Fatal(err)
	}
	l.write("\x1b[32mverde\x1b[0m \x1b[?25l\x1b[2K sem cor\n")
	l.Close()
	b, _ := os.ReadFile(l.Path)
	if got, want := string(b), "verde  sem cor\n"; got != want {
		t.Errorf("log = %q; want %q", got, want)
	}
}
