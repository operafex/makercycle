package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// slugify — Task 1 (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: S-*)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// parseJSONUsage — Task 2 (P-*)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// extractOrEstimateTokens — Task 3 (T-*)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// updateIndexStatus — Task 4 (U-*)
// ---------------------------------------------------------------------------

const indexHeader = "# Índice\n\n| Data | Stack | Demanda | Arquivo | Status |\n| :--- | :--- | :--- | :--- | :--- |\n"

func indexRow(file, status string) string {
	return "| 2026-01-01 | Go | d | [`" + file + "`](" + file + ") | `" + status + "` |\n"
}

// setupIndex cria <tmp>/docs/{demands,logs,references} e demands/INDEX.md com o conteúdo dado.
func setupIndex(t *testing.T, content string) (docsDir, indexPath string) {
	t.Helper()
	docsDir = filepath.Join(t.TempDir(), "docs")
	if err := core.EnsureDocsDirs(docsDir); err != nil {
		t.Fatal(err)
	}
	indexPath = filepath.Join(docsDir, "demands", "INDEX.md")
	if err := os.WriteFile(indexPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return docsDir, indexPath
}

func TestUpdateIndexStatus(t *testing.T) {
	// U-H1: apenas a linha da demanda alvo muda.
	docs, index := setupIndex(t, indexHeader+indexRow("2026-01-01-x.md", "IN_PROGRESS")+indexRow("2026-01-01-y.md", "IN_PROGRESS"))
	updateIndexStatus(filepath.Join(docs, "demands", "2026-01-01-x.md"), "APPROVED")
	want := indexHeader + indexRow("2026-01-01-x.md", "APPROVED") + indexRow("2026-01-01-y.md", "IN_PROGRESS")
	if got := testutil.ReadString(t, index); got != want {
		t.Errorf("índice inesperado:\n got:\n%s\n want:\n%s", got, want)
	}
}

func TestUpdateIndexStatusUnicodeFileName(t *testing.T) {
	// U-H2: nome com acentos (como as demandas reais).
	file := "2026-11-15-criar-testes-unitários.md"
	docs, index := setupIndex(t, indexHeader+indexRow(file, "IN_PROGRESS"))
	updateIndexStatus(filepath.Join(docs, "demands", file), "FAILED")
	if got := testutil.ReadString(t, index); got != indexHeader+indexRow(file, "FAILED") {
		t.Errorf("linha unicode não atualizada:\n%s", got)
	}
}

func TestUpdateIndexStatusUpdatesAllInProgressRowsOfSameDemand(t *testing.T) {
	// U-E1: demanda re-executada aparece 2x no índice → ambas atualizadas.
	f := "2026-01-01-x.md"
	docs, index := setupIndex(t, indexHeader+indexRow(f, "IN_PROGRESS")+indexRow(f, "IN_PROGRESS"))
	updateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	if got := testutil.ReadString(t, index); got != indexHeader+indexRow(f, "APPROVED")+indexRow(f, "APPROVED") {
		t.Errorf("todas as linhas IN_PROGRESS deveriam mudar:\n%s", got)
	}
}

func TestUpdateIndexStatusDoesNotTouchFinalizedRows(t *testing.T) {
	// U-E2: linhas já finalizadas (sem IN_PROGRESS) permanecem intactas.
	f := "2026-01-01-x.md"
	content := indexHeader + indexRow(f, "FAILED") + indexRow(f, "IN_PROGRESS")
	docs, index := setupIndex(t, content)
	updateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	if got := testutil.ReadString(t, index); got != indexHeader+indexRow(f, "FAILED")+indexRow(f, "APPROVED") {
		t.Errorf("linha finalizada foi alterada:\n%s", got)
	}
}

func TestUpdateIndexStatusNoSuffixCollision(t *testing.T) {
	// U-E3: "x.md" não pode casar com "2026-01-01-x.md".
	content := indexHeader + indexRow("2026-01-01-x.md", "IN_PROGRESS")
	docs, index := setupIndex(t, content)
	updateIndexStatus(filepath.Join(docs, "demands", "x.md"), "APPROVED")
	if got := testutil.ReadString(t, index); got != content {
		t.Errorf("demanda com sufixo igual foi alterada indevidamente:\n%s", got)
	}
}

func TestUpdateIndexStatusPreservesLayout(t *testing.T) {
	// U-E4: CRLF e ausência de newline final preservados byte a byte.
	f := "2026-01-01-x.md"
	content := "# Índice\r\n| a | [`" + f + "`](demands/" + f + ") | `IN_PROGRESS` |"
	docs, index := setupIndex(t, content)
	updateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	want := "# Índice\r\n| a | [`" + f + "`](demands/" + f + ") | `APPROVED` |"
	if got := testutil.ReadString(t, index); got != want {
		t.Errorf("layout alterado:\n got %q\nwant %q", got, want)
	}
}

func TestUpdateIndexStatusReplacesOnlyFirstStatusToken(t *testing.T) {
	// U-E5: se a descrição contiver `IN_PROGRESS`, só a 1ª ocorrência da linha muda (comportamento atual).
	f := "2026-01-01-x.md"
	row := "| d | [`" + f + "`](demands/" + f + ") | `IN_PROGRESS` | nota `IN_PROGRESS` |\n"
	docs, index := setupIndex(t, indexHeader+row)
	updateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	want := indexHeader + "| d | [`" + f + "`](demands/" + f + ") | `APPROVED` | nota `IN_PROGRESS` |\n"
	if got := testutil.ReadString(t, index); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestUpdateIndexStatusMissingIndexIsNoop(t *testing.T) {
	// U-X1: sem demands/INDEX.md → não cria arquivo nem entra em pânico.
	docs := filepath.Join(t.TempDir(), "docs")
	if err := core.EnsureDocsDirs(docs); err != nil {
		t.Fatal(err)
	}
	updateIndexStatus(filepath.Join(docs, "demands", "x.md"), "APPROVED")
	if _, err := os.Stat(filepath.Join(docs, "demands", "INDEX.md")); !os.IsNotExist(err) {
		t.Errorf("índice não deveria ser criado: %v", err)
	}
}

func TestUpdateIndexStatusNoMatchDoesNotRewrite(t *testing.T) {
	// U-X2: sem linha correspondente → arquivo não é regravado (mtime intacto).
	content := indexHeader + indexRow("2026-01-01-y.md", "IN_PROGRESS")
	docs, index := setupIndex(t, content)
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(index, old, old); err != nil {
		t.Fatal(err)
	}
	updateIndexStatus(filepath.Join(docs, "demands", "2026-01-01-x.md"), "APPROVED")
	fi, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(old) {
		t.Errorf("índice regravado sem necessidade (mtime %v != %v)", fi.ModTime(), old)
	}
	if got := testutil.ReadString(t, index); got != content {
		t.Errorf("conteúdo alterado:\n%s", got)
	}
}

func TestUpdateIndexStatusEmptyDemandPathIsNoop(t *testing.T) {
	// U-X3: demandPath vazio não pode alterar nada (nem um índice no cwd).
	content := indexHeader + indexRow("2026-01-01-x.md", "IN_PROGRESS")
	_, index := setupIndex(t, content)
	updateIndexStatus("", "APPROVED")
	if got := testutil.ReadString(t, index); got != content {
		t.Errorf("conteúdo alterado:\n%s", got)
	}
}

func TestUpdateIndexStatusRejectsBlankStatus(t *testing.T) {
	// U-R1 (RED): status vazio/só espaços corromperia a tabela com "``";
	// deve ser no-op e manter `IN_PROGRESS`.
	f := "2026-01-01-x.md"
	content := indexHeader + indexRow(f, "IN_PROGRESS")
	for _, status := range []string{"", "   "} {
		docs, index := setupIndex(t, content)
		updateIndexStatus(filepath.Join(docs, "demands", f), status)
		if got := testutil.ReadString(t, index); got != content {
			t.Errorf("status %q alterou o índice:\n%s", status, got)
		}
	}
}

func TestRunLogFileCreationAndContent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	l, err := initRunLog(dir, "minha-demanda")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}_\d{6}-minha-demanda\.log$`).MatchString(l.Name) {
		t.Errorf("nome de log inesperado: %s", l.Name)
	}
	if want := filepath.ToSlash(filepath.Join(dir, "logs", l.Name)); want != l.Path {
		t.Errorf("Path = %s; want %s", l.Path, want)
	}

	prev := runLog
	runLog = l
	defer func() { runLog = prev }()

	full := strings.Repeat("linha longa de resposta\n", 500)
	logEvent("evento %d", 42)
	logBlock("RESPOSTA", full)
	logBlock("SEM-NEWLINE", "abc")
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
	prev := runLog
	runLog = nil
	defer func() { runLog = prev }()
	logEvent("nada")
	logBlock("nada", "nada")
}

func TestRegisterDemandLinksLog(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	logName := "2026-11-15_163000-criar-x.log"
	demandPath := registerDemandInDocs(dir, "Go", "Criar x", "F1:opus", logName, nil)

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
	updateDemandStatus(demandPath, "APPROVED", 1, core.TokenStats{Total: 1})
	idx, _ = os.ReadFile(filepath.Join(dir, "demands", "INDEX.md"))
	if !strings.Contains(string(idx), "`APPROVED`") {
		t.Errorf("índice não sincronizado:\n%s", idx)
	}
}

func TestRegisterDemandExistingFileGetsNewLogLink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	p := registerDemandInDocs(dir, "Go", "Mesma demanda", "m", "log-a.log", nil)
	registerDemandInDocs(dir, "Go", "Mesma demanda", "m", "log-b.log", nil)
	registerDemandInDocs(dir, "Go", "Mesma demanda", "m", "log-b.log", nil) // idempotente
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "(../logs/log-a.log)") || strings.Count(string(b), "(../logs/log-b.log)") != 1 {
		t.Errorf("vínculos de log incorretos:\n%s", b)
	}
}

func TestRegisterDemandWithoutLogOmitsField(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	p := registerDemandInDocs(dir, "Go", "Sem log", "m", "", nil)
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "Log de Execução") {
		t.Errorf("campo de log não deveria existir:\n%s", b)
	}
}

func TestSpinnerDoesNotInterfereWithCapture(t *testing.T) {
	var buf bytes.Buffer
	var out string
	core.WithSpinnerTo(&buf, true, "x", func() {
		out, _ = runShellCommand("echo olá")
	})
	if strings.TrimSpace(out) != "olá" || strings.Contains(out, "\033") {
		t.Errorf("captura contaminada: %q", out)
	}
}

func TestAgentLabelAndHeader(t *testing.T) {
	a := core.AgentBinding{Label: "ETAPA 1", Stage: "PLAN", Alias: "PLANNER", Bin: "claude", Model: "opus", Skill: "superpowers"}
	if got := agentLabel(a); got != "ETAPA 1: PLAN — PLANNER | opus" {
		t.Errorf("label = %q", got)
	}
	h := buildRunHeader(core.StackConfig{Name: "Go", TestCmd: "go test ./..."}, []core.AgentBinding{a}, "", "", 1, 3, "docs")
	for _, want := range []string{"Stack: Go", "go test ./...", `modelo="opus"`, `skill="superpowers"`, "Demanda: (sem demanda)"} {
		if !strings.Contains(h, want) {
			t.Errorf("cabeçalho sem %q:\n%s", want, h)
		}
	}
}

func TestRunAgentLogsPromptAndFullResponse(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	l, err := initRunLog(dir, "stage3")
	if err != nil {
		t.Fatal(err)
	}
	prev := runLog
	runLog = l
	defer func() { runLog = prev }()

	// "echo" faz o papel do binário do agente: devolve os argumentos (inclui o prompt) como resposta.
	a := core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Bin: "echo", Model: "m1"}
	stats, err := runAgent(a, "PROMPT-UNICO-123", false)
	l.Close()
	if err != nil || stats.Total <= 0 {
		t.Fatalf("stats=%+v err=%v", stats, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "logs", l.Name))
	got := string(b)
	for _, want := range []string{"PROMPT ENVIADO — ETAPA 3: MAKE — MAKER | m1", "RESPOSTA RECEBIDA", "--model m1 -p PROMPT-UNICO-123", "concluído em"} {
		if !strings.Contains(got, want) {
			t.Errorf("log sem %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\033") {
		t.Error("log com ANSI")
	}
}

func TestCollectConfiguredSkills(t *testing.T) {
	env := []string{
		"MC_PLANNER_SKILL=obra/superpowers",
		"MC_CRITIC_SKILL=google/elephant-goldfish-model",
		"MC_AUDITOR_SKILL=cloudflare/security-audit-skill",
		"MC_OTHER_SKILL=obra/superpowers", // duplicada
		"MC_MAKER_SKILL=  ",               // vazia
		"MC_MAKER_MODEL=Gemini",           // não é skill
		"SKILL=x",
		"MC_SKILL_EXTRA=y",
		"PATH=/usr/bin",
	}
	got := collectConfiguredSkills(env)
	want := []string{"cloudflare/security-audit-skill", "google/elephant-goldfish-model", "obra/superpowers"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %v; want %v", got, want)
	}
	if len(collectConfiguredSkills(nil)) != 0 {
		t.Error("sem env deveria retornar vazio")
	}
}

func TestSkillShortName(t *testing.T) {
	cases := map[string]string{
		"obra/superpowers":        "superpowers",
		"superpowers":             "superpowers",
		"a/b/c.git":               "c",
		"owner/repo@1.2.3":        "repo",
		"  cloudflare/sec-skill ": "sec-skill",
		"":                        "",
	}
	for in, want := range cases {
		if got := skillShortName(in); got != want {
			t.Errorf("skillShortName(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestSkillInstalledInRoots(t *testing.T) {
	base, home := t.TempDir(), t.TempDir()
	roots := skillSearchRoots(base, home)
	if len(roots) != 4 {
		t.Fatalf("esperava 4 raízes, veio %v", roots)
	}
	for _, want := range []string{
		filepath.Join(base, "skills"), filepath.Join(base, ".agents", "skills"),
		filepath.Join(home, ".claude", "skills"), filepath.Join(home, ".antigravity", "skills"),
	} {
		found := false
		for _, r := range roots {
			found = found || r == want
		}
		if !found {
			t.Errorf("raiz ausente: %s", want)
		}
	}

	if skillInstalled("obra/superpowers", roots, "") {
		t.Error("nada instalado ainda")
	}
	for i, r := range roots {
		name := []string{"superpowers", "elephant-goldfish-model", "security-audit-skill", "outra"}[i]
		if err := os.MkdirAll(filepath.Join(r, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, sk := range []string{"obra/superpowers", "google/elephant-goldfish-model", "cloudflare/security-audit-skill"} {
		if !skillInstalled(sk, roots, "") {
			t.Errorf("%s deveria estar instalada", sk)
		}
	}
	// arquivo com o mesmo nome (não pasta) não conta
	_ = os.WriteFile(filepath.Join(base, "skills", "so-arquivo"), []byte("x"), 0644)
	if skillInstalled("a/so-arquivo", roots, "") {
		t.Error("arquivo não deveria contar como skill")
	}
}

func TestSkillInstalledViaLockFile(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "skills-lock.json")
	_ = os.WriteFile(lock, []byte(`{"version":2,"skills":{"ponytail":{"source":"DietrichGebert/ponytail"}}}`), 0644)
	if !skillInstalled("dietrichgebert/ponytail", nil, lock) {
		t.Error("source do lock deveria casar (case-insensitive)")
	}
	if skillInstalled("obra/superpowers", nil, lock) {
		t.Error("skill fora do lock não deveria casar")
	}
	_ = os.WriteFile(lock, []byte("{quebrado"), 0644)
	if skillInstalled("obra/superpowers", nil, lock) {
		t.Error("lock inválido deve ser ignorado")
	}
}

func TestMissingSkills(t *testing.T) {
	base := t.TempDir()
	roots := skillSearchRoots(base, "")
	_ = os.MkdirAll(filepath.Join(base, "skills", "superpowers"), 0755)
	got := missingSkills([]string{"obra/superpowers", "google/elephant-goldfish-model"}, roots, "")
	if len(got) != 1 || got[0] != "google/elephant-goldfish-model" {
		t.Errorf("missing = %v", got)
	}
}

func TestEnsureSkillsInstallsOnlyMissing(t *testing.T) {
	base := t.TempDir()
	roots := skillSearchRoots(base, "")
	_ = os.MkdirAll(filepath.Join(base, "skills", "superpowers"), 0755)

	var called []string
	install := func(s string) (string, error) {
		called = append(called, s)
		if s == "x/falha" {
			return "boom", os.ErrInvalid
		}
		return "ok", nil
	}
	skills := []string{"obra/superpowers", "google/elephant-goldfish-model", "x/falha"}
	res := ensureSkills(skills, roots, "", false, install)
	if strings.Join(called, ",") != "google/elephant-goldfish-model,x/falha" {
		t.Errorf("instalou: %v", called)
	}
	actions := []string{res[0].Action, res[1].Action, res[2].Action}
	if strings.Join(actions, ",") != "presente,instalada,falha" || res[2].Err == nil {
		t.Errorf("ações: %v", actions)
	}

	called = nil
	ensureSkills(skills, roots, "", true, install) // -force-skills
	if len(called) != 3 {
		t.Errorf("force deveria reinstalar todas: %v", called)
	}
}

func TestSkillInstallArgs(t *testing.T) {
	if got := strings.Join(skillInstallArgs("obra/superpowers"), " "); got != "skills add obra/superpowers -g -y" {
		t.Errorf("args = %q", got)
	}
}

func TestStageSkills(t *testing.T) {
	a := core.AgentBinding{Skill: "obra/superpowers"}
	s := core.AgentBinding{Skill: "google/elephant-goldfish-model"}
	se := core.AgentBinding{Skill: "cloudflare/security-audit-skill"}
	if got := stageSkills(1, a, s, se); len(got) != 3 {
		t.Errorf("etapa 1: %v", got)
	}
	if got := stageSkills(2, a, s, se); len(got) != 2 || got[0] != "google/elephant-goldfish-model" {
		t.Errorf("etapa 2: %v", got)
	}
	if got := stageSkills(3, a, s, se); len(got) != 1 || got[0] != "cloudflare/security-audit-skill" {
		t.Errorf("etapa 3: %v", got)
	}
}

func TestPreflightSkillsWarnsAndLogs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	l, err := initRunLog(dir, "pre")
	if err != nil {
		t.Fatal(err)
	}
	prev := runLog
	runLog = l
	defer func() { runLog = prev }()
	preflightSkills([]string{"zzz/skill-que-nao-existe-xyz"})
	l.Close()
	b, _ := os.ReadFile(filepath.Join(dir, "logs", l.Name))
	if !strings.Contains(string(b), "./makercycle -init") || !strings.Contains(string(b), "zzz/skill-que-nao-existe-xyz") {
		t.Errorf("aviso não registrado:\n%s", b)
	}
}

func TestAgentLabelUsesEtapa(t *testing.T) {
	a := core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Model: "m"}
	if got := agentLabel(a); got != "ETAPA 3: MAKE — MAKER | m" {
		t.Errorf("label = %q", got)
	}
}

func TestSkillInstalledGlobalLockAndAliases(t *testing.T) {
	dir := t.TempDir()
	global := filepath.Join(dir, ".skill-lock.json")
	local := filepath.Join(dir, "skills-lock.json")
	_ = os.WriteFile(global, []byte(`{"version":3,"skills":{"writing-plans":{"source":"obra/superpowers"},"egm-review":{"source":"google/elephant-goldfish-model"}}}`), 0644)
	lockPaths := local + string(os.PathListSeparator) + global // local ausente, global presente

	for _, sk := range []string{"obra/superpowers", "google/elephant-goldfish-model"} {
		if !skillInstalled(sk, nil, lockPaths) {
			t.Errorf("%s deveria casar pelo lock global", sk)
		}
	}
	if skillInstalled("cloudflare/security-audit-skill", nil, lockPaths) {
		t.Error("skill fora do lock não deveria casar")
	}

	// alias por chave do lock (sem source casando)
	_ = os.WriteFile(global, []byte(`{"skills":{"security-audit":{"source":"outro/fork"}}}`), 0644)
	if !skillInstalled("cloudflare/security-audit-skill", nil, global) {
		t.Error("alias security-audit-skill -> security-audit deveria casar pela chave do lock")
	}

	// alias por pasta
	roots := []string{filepath.Join(dir, "skills")}
	_ = os.MkdirAll(filepath.Join(roots[0], "writing-plans"), 0755)
	if !skillInstalled("obra/superpowers", roots, "") {
		t.Error("alias superpowers -> writing-plans deveria casar pela pasta")
	}
	if skillInstalled("google/elephant-goldfish-model", roots, "") {
		t.Error("egm-review não está instalada")
	}
}

func TestRunLogStripsANSI(t *testing.T) {
	l, err := initRunLog(t.TempDir(), "ansi")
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

func TestUpdateIndexStatusLegacyDemandsLink(t *testing.T) {
	f := "2026-01-01-x.md"
	row := "| d | [`" + f + "`](demands/" + f + ") | `IN_PROGRESS` |\n"
	docs, index := setupIndex(t, indexHeader+row)
	updateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	if got := testutil.ReadString(t, index); !strings.Contains(got, "`APPROVED`") {
		t.Errorf("link legado não atualizado:\n%s", got)
	}
}

// ---------------------------------------------------------------------------
// Telemetria CSV relacional: runs.csv (1 linha por execução) e events.csv (1 linha por etapa)
// ---------------------------------------------------------------------------

func TestRecordRunTelemetryCreatesCSVWithHeaderAndRow(t *testing.T) {
	testutil.ChdirTemp(t)
	recordRunTelemetry("123", "Go", "docs/demands/a.md", 3, 2, core.TokenStats{Input: 10, Output: 5, Total: 15}, "APPROVED", "ok")
	recordRunTelemetry("456", "Go", "", 3, 3, core.TokenStats{Input: 1, Output: 2, Total: 3}, "CIRCUIT_BREAKER_TRIPPED", "limite")

	rows := testutil.ReadCSV(t, filepath.Join(".makercycle", "telemetry", "runs.csv"))
	// PRD 1 v2.2 (P5): as colunas do plano são acrescentadas NO FIM; as 11 legadas mantêm nome e posição.
	wantHeader := "RunID,Timestamp,Stack,DemandFile,MaxAttempts,TotalAttempts,TotalTokensIn,TotalTokensOut,TotalTokens,FinalStatus,Note," +
		"PlanEffort,PlanTasks,PlanTasksOverLimit,SpecRounds"
	if len(rows) != 3 {
		t.Fatalf("esperava cabeçalho + 2 linhas, got %d: %v", len(rows), rows)
	}
	if got := strings.Join(rows[0], ","); got != wantHeader {
		t.Errorf("cabeçalho = %q; want %q", got, wantHeader)
	}
	want := []string{"123", "", "Go", "docs/demands/a.md", "3", "2", "10", "5", "15", "APPROVED", "ok"}
	for i, w := range want {
		if i == 1 {
			if _, err := time.Parse(time.RFC3339, rows[1][1]); err != nil {
				t.Errorf("Timestamp não é RFC3339: %q", rows[1][1])
			}
			continue
		}
		if rows[1][i] != w {
			t.Errorf("coluna %s = %q; want %q", rows[0][i], rows[1][i], w)
		}
	}
	if rows[2][3] != "(via .makercycle/state/PLAN.md)" {
		t.Errorf("demanda vazia deveria usar o marcador: %q", rows[2][3])
	}
}

func TestRecordEventTelemetryCreatesCSVWithHeaderAndRow(t *testing.T) {
	testutil.ChdirTemp(t)
	recordEventTelemetry("123", "S3", "MAKER", "Gemini 3.8 Flash (High)", 2, core.TokenStats{Input: 7, Output: 3, Total: 10}, 12.3456)
	recordEventTelemetry("123", "S5", "GATEKEEPER", "m", 2, core.TokenStats{}, 0.5)

	rows := testutil.ReadCSV(t, filepath.Join(".makercycle", "telemetry", "events.csv"))
	wantHeader := "RunID,Timestamp,Stage,Agent,Model,Attempt,TokensIn,TokensOut,TotalTokens,DurationSeconds"
	if len(rows) != 3 {
		t.Fatalf("esperava cabeçalho + 2 linhas, got %d: %v", len(rows), rows)
	}
	if got := strings.Join(rows[0], ","); got != wantHeader {
		t.Errorf("cabeçalho = %q; want %q", got, wantHeader)
	}
	r := rows[1]
	for i, w := range map[int]string{0: "123", 2: "S3", 3: "MAKER", 4: "Gemini 3.8 Flash (High)", 5: "2", 6: "7", 7: "3", 8: "10", 9: "12.346"} {
		if r[i] != w {
			t.Errorf("coluna %s = %q; want %q", rows[0][i], r[i], w)
		}
	}
	if rows[2][9] != "0.500" {
		t.Errorf("duração = %q; want 0.500", rows[2][9])
	}
}

func TestTelemetryCSVEscapesSpecialCharsAndKeepsSingleHeader(t *testing.T) {
	testutil.ChdirTemp(t)
	note := "nota com, vírgula, \"aspas\" e\nquebra"
	for i := 0; i < 3; i++ {
		recordRunTelemetry("1", "Go,Lang", "d.md", 3, 1, core.TokenStats{Total: 1}, "APPROVED", note)
	}
	rows := testutil.ReadCSV(t, filepath.Join(".makercycle", "telemetry", "runs.csv"))
	if len(rows) != 4 {
		t.Fatalf("esperava 1 cabeçalho + 3 linhas, got %d", len(rows))
	}
	if rows[1][2] != "Go,Lang" || rows[1][10] != note {
		t.Errorf("round-trip CSV falhou: stack=%q note=%q", rows[1][2], rows[1][10])
	}
	for _, r := range rows[1:] {
		if r[0] == "RunID" {
			t.Error("cabeçalho duplicado")
		}
	}
}

func TestTelemetryCSVAppendsToExistingFileWithoutRewritingHeader(t *testing.T) {
	testutil.ChdirTemp(t)
	if err := os.MkdirAll(filepath.Join(".makercycle", "telemetry"), 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(".makercycle", "telemetry", "events.csv")
	if err := os.WriteFile(path, []byte(strings.Join(eventsCSVHeader, ",")+"\n"+"0,t,F1,A,m,1,1,1,2,0.1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	recordEventTelemetry("9", "S2", "CRITIC", "m", 1, core.TokenStats{Total: 1}, 1)
	rows := testutil.ReadCSV(t, path)
	if len(rows) != 3 || rows[2][0] != "9" {
		t.Errorf("append em arquivo existente falhou: %v", rows)
	}
}

func TestNewRunIDIsNumericAndUnique(t *testing.T) {
	a := newRunID()
	time.Sleep(time.Microsecond)
	b := newRunID()
	if !regexp.MustCompile(`^\d+$`).MatchString(a) || a == b {
		t.Errorf("RunID inválido ou repetido: %q %q", a, b)
	}
}

func TestRunAndEventShareRunIDForRelationalJoin(t *testing.T) {
	testutil.ChdirTemp(t)
	id := newRunID()
	recordEventTelemetry(id, "S1", "PLANNER", "m", 1, core.TokenStats{Total: 1}, 1)
	recordRunTelemetry(id, "Go", "d.md", 3, 1, core.TokenStats{Total: 1}, "APPROVED", "ok")
	runs := testutil.ReadCSV(t, filepath.Join(".makercycle", "telemetry", "runs.csv"))
	events := testutil.ReadCSV(t, filepath.Join(".makercycle", "telemetry", "events.csv"))
	if runs[1][0] != id || events[1][0] != id {
		t.Errorf("RunID divergente: runs=%q events=%q", runs[1][0], events[1][0])
	}
}

func TestUpdateDemandStatusHasNoBreakdownLine(t *testing.T) {
	dir := t.TempDir()
	p := registerDemandInDocs(dir, "Go", "Criar y", "F1:opus", "", nil)
	updateDemandStatus(p, "APPROVED", 2, core.TokenStats{Input: 1, Output: 2, Total: 3})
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

// ---------------------------------------------------------------------------
// -ref: arquivos de referência para enriquecer a demanda
// ---------------------------------------------------------------------------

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
	got, err := resolveReferences([]string{"auth.md", "./docs/references/auth.md", "notas.txt"}, "docs")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"docs/references/auth.md", "notas.txt"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %v; want %v (nome curto em references/, duplicata removida, caminho direto)", got, want)
	}
	if got, err := resolveReferences(nil, "docs"); err != nil || len(got) != 0 {
		t.Errorf("sem refs: got %v err=%v", got, err)
	}
}

func TestResolveReferencesErrors(t *testing.T) {
	testutil.ChdirTemp(t)
	if err := os.MkdirAll(filepath.Join("docs", "references"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, in string }{{"inexistente", "nao-existe.md"}, {"vazio", "  "}, {"diretorio", "docs/references"}} {
		if _, err := resolveReferences([]string{c.in}, "docs"); err == nil {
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
	p := registerDemandInDocs(dir, "Go", "Com refs", "m", "log-a.log", refs)
	got := testutil.ReadString(t, p)
	if !strings.Contains(got, "- **Referências:** `docs/references/auth.md`, `openapi.yaml`\n") {
		t.Errorf("linha de referências ausente:\n%s", got)
	}
	if strings.Index(got, "- **Referências:**") > strings.Index(got, "## Descrição Original") {
		t.Errorf("referências devem ficar no cabeçalho da demanda:\n%s", got)
	}

	// Nova execução no mesmo dia: só as referências inéditas são acrescentadas; idempotente.
	registerDemandInDocs(dir, "Go", "Com refs", "m", "log-a.log", append(refs, "extra.md"))
	registerDemandInDocs(dir, "Go", "Com refs", "m", "log-a.log", append(refs, "extra.md"))
	got = testutil.ReadString(t, p)
	if n := strings.Count(got, "`extra.md`"); n != 1 {
		t.Errorf("extra.md deveria aparecer 1 vez, apareceu %d:\n%s", n, got)
	}
	if n := strings.Count(got, "`openapi.yaml`"); n != 1 {
		t.Errorf("openapi.yaml duplicado:\n%s", got)
	}
}

func TestRegisterDemandWithoutReferencesOmitsField(t *testing.T) {
	p := registerDemandInDocs(t.TempDir(), "Go", "Sem refs", "m", "", nil)
	if got := testutil.ReadString(t, p); strings.Contains(got, "Referências") {
		t.Errorf("campo não deveria existir:\n%s", got)
	}
}

func TestUpdateDemandStatusKeepsReferencesLine(t *testing.T) {
	p := registerDemandInDocs(t.TempDir(), "Go", "Refs status", "m", "", []string{"a.md"})
	updateDemandStatus(p, "APPROVED", 1, core.TokenStats{Total: 1})
	if got := testutil.ReadString(t, p); !strings.Contains(got, "- **Referências:** `a.md`") || !strings.Contains(got, "`APPROVED`") {
		t.Errorf("got:\n%s", got)
	}
}
