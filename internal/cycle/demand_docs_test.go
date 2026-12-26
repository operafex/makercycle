package cycle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

func TestUpdateIndexStatusMissingIndexIsNoop(t *testing.T) {
	// U-X1: sem demands/INDEX.md → não cria arquivo nem entra em pânico.
	docs := filepath.Join(t.TempDir(), "docs")
	if err := core.EnsureDocsDirs(docs); err != nil {
		t.Fatal(err)
	}
	UpdateIndexStatus(filepath.Join(docs, "demands", "x.md"), "APPROVED")
	if _, err := os.Stat(filepath.Join(docs, "demands", "INDEX.md")); !os.IsNotExist(err) {
		t.Errorf("índice não deveria ser criado: %v", err)
	}
}

func TestRegisterDemandLinksLog(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	logName := "2026-11-15_163000-criar-x.log"
	demandPath := RegisterDemandInDocs(dir, "Go", "Criar x", "F1:opus", logName, nil)

	b, err := os.ReadFile(demandPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "- **Log de Execução:** [`" + logName + "`](../logs/" + logName + ")"
	if !strings.Contains(string(b), want) {
		t.Errorf("vínculo do log ausente em %s:\n%s", demandPath, b)
	}
	if strings.Contains(string(b), "Detalhamento por") || !strings.Contains(string(b), "## Descrição Original") {
		t.Errorf("estrutura da demanda alterada:\n%s", b)
	}

	idx, _ := os.ReadFile(filepath.Join(dir, "demands", "INDEX.md"))
	lines := strings.Split(strings.TrimSpace(string(idx)), "\n")
	if !strings.HasPrefix(lines[2], "| Data | Stack | Demanda | Arquivo | Status |") {
		t.Errorf("cabeçalho do índice alterado: %q", lines[2])
	}
	row := lines[len(lines)-1]
	if n := strings.Count(row, "|"); n != 6 { // 5 colunas
		t.Errorf("linha do índice deve ter 5 colunas, tem %d separadores: %q", n, row)
	}
	if strings.Contains(row, "logs/") {
		t.Errorf("índice não deve citar o log: %q", row)
	}

	// Status da demanda continua sincronizado com o índice.
	UpdateDemandStatus(demandPath, "APPROVED", 1, core.TokenStats{Total: 1})
	idx, _ = os.ReadFile(filepath.Join(dir, "demands", "INDEX.md"))
	if !strings.Contains(string(idx), "`APPROVED`") {
		t.Errorf("índice não sincronizado:\n%s", idx)
	}
}

func TestRegisterDemandExistingFileGetsNewLogLink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	p := RegisterDemandInDocs(dir, "Go", "Mesma demanda", "m", "log-a.log", nil)
	RegisterDemandInDocs(dir, "Go", "Mesma demanda", "m", "log-b.log", nil)
	RegisterDemandInDocs(dir, "Go", "Mesma demanda", "m", "log-b.log", nil) // idempotente
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "(../logs/log-a.log)") || strings.Count(string(b), "(../logs/log-b.log)") != 1 {
		t.Errorf("vínculos de log incorretos:\n%s", b)
	}
}

func TestRegisterDemandWithoutLogOmitsField(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	p := RegisterDemandInDocs(dir, "Go", "Sem log", "m", "", nil)
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "Log de Execução") {
		t.Errorf("campo de log não deveria existir:\n%s", b)
	}
}

func TestUpdateDemandStatusHasNoBreakdownLine(t *testing.T) {
	dir := t.TempDir()
	p := RegisterDemandInDocs(dir, "Go", "Criar y", "F1:opus", "", nil)
	UpdateDemandStatus(p, "APPROVED", 2, core.TokenStats{Input: 1, Output: 2, Total: 3})
	got := testutil.ReadString(t, p)
	for _, w := range []string{"- **Status:** `APPROVED`", "- **Tentativas:** `2`", "- **Tokens Totais:** `1 in / 2 out (3 total)`"} {
		if !strings.Contains(got, w) {
			t.Errorf("faltou %q:\n%s", w, got)
		}
	}
	if strings.Contains(got, "Detalhamento") {
		t.Errorf("linha de detalhamento não deveria existir:\n%s", got)
	}
}

func TestResolveReferences(t *testing.T) {
	testutil.ChdirTemp(t)
	if err := os.MkdirAll(filepath.Join("docs", "references"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"docs/references/auth.md", "notas.txt"} {
		if err := os.WriteFile(f, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ResolveReferences([]string{"auth.md", "./docs/references/auth.md", "notas.txt"}, "docs")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"docs/references/auth.md", "notas.txt"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %v; want %v (nome curto em references/, duplicata removida, caminho direto)", got, want)
	}
	if got, err := ResolveReferences(nil, "docs"); err != nil || len(got) != 0 {
		t.Errorf("sem refs: got %v err=%v", got, err)
	}
}

func TestResolveReferencesErrors(t *testing.T) {
	testutil.ChdirTemp(t)
	if err := os.MkdirAll(filepath.Join("docs", "references"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, in string }{{"inexistente", "nao-existe.md"}, {"vazio", "  "}, {"diretorio", "docs/references"}} {
		if _, err := ResolveReferences([]string{c.in}, "docs"); err == nil {
			t.Errorf("%s: esperava erro para %q", c.name, c.in)
		}
	}
}

func TestReferencesPrompt(t *testing.T) {
	if referencesPrompt(nil) != "" {
		t.Error("sem refs, o prompt não deve mudar")
	}
	got := referencesPrompt([]string{"docs/references/a.md", "b.md"})
	if !strings.Contains(got, "@docs/references/a.md, @b.md.") {
		t.Errorf("prompt sem as referências: %q", got)
	}
}

func TestRegisterDemandListsReferences(t *testing.T) {
	dir := t.TempDir()
	refs := []string{"docs/references/auth.md", "openapi.yaml"}
	p := RegisterDemandInDocs(dir, "Go", "Com refs", "m", "log-a.log", refs)
	got := testutil.ReadString(t, p)
	if !strings.Contains(got, "- **Referências:** `docs/references/auth.md`, `openapi.yaml`\n") {
		t.Errorf("linha de referências ausente:\n%s", got)
	}
	if strings.Index(got, "- **Referências:**") > strings.Index(got, "## Descrição Original") {
		t.Errorf("referências devem ficar no cabeçalho da demanda:\n%s", got)
	}

	// Nova execução no mesmo dia: só as referências inéditas são acrescentadas; idempotente.
	RegisterDemandInDocs(dir, "Go", "Com refs", "m", "log-a.log", append(refs, "extra.md"))
	RegisterDemandInDocs(dir, "Go", "Com refs", "m", "log-a.log", append(refs, "extra.md"))
	got = testutil.ReadString(t, p)
	if n := strings.Count(got, "`extra.md`"); n != 1 {
		t.Errorf("extra.md deveria aparecer 1 vez, apareceu %d:\n%s", n, got)
	}
	if n := strings.Count(got, "`openapi.yaml`"); n != 1 {
		t.Errorf("openapi.yaml duplicado:\n%s", got)
	}
}

func TestRegisterDemandWithoutReferencesOmitsField(t *testing.T) {
	p := RegisterDemandInDocs(t.TempDir(), "Go", "Sem refs", "m", "", nil)
	if got := testutil.ReadString(t, p); strings.Contains(got, "Referências") {
		t.Errorf("campo não deveria existir:\n%s", got)
	}
}

func TestUpdateDemandStatusKeepsReferencesLine(t *testing.T) {
	p := RegisterDemandInDocs(t.TempDir(), "Go", "Refs status", "m", "", []string{"a.md"})
	UpdateDemandStatus(p, "APPROVED", 1, core.TokenStats{Total: 1})
	if got := testutil.ReadString(t, p); !strings.Contains(got, "- **Referências:** `a.md`") || !strings.Contains(got, "`APPROVED`") {
		t.Errorf("got:\n%s", got)
	}
}
