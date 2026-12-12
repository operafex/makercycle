package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// Tasks 1 e 2: skill oficial skills/makercycle/SKILL.md, //go:embed e provisionamento no -init
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: AS-*)
// Referência: docs/references/prd-4-assistant-skill-and-preflight.md (A1, A2; critério 1)
// ---------------------------------------------------------------------------

const testSkillOK = "---\nname: makercycle\ndescription: \"Use ao rodar o makercycle\"\nlicense: Apache-2.0\n---\n\n# makercycle\n\nCorpo.\n"

// AS-H1: o arquivo versionado tem frontmatter válido (name: makercycle + description ativável).
func TestAssistantSkillFileFrontmatter(t *testing.T) {
	if assistantSkillSourcePath != "skills/makercycle/SKILL.md" {
		t.Fatalf("assistantSkillSourcePath = %q", assistantSkillSourcePath)
	}
	c := readRepoFile(t, assistantSkillSourcePath)
	if !strings.HasPrefix(c, "---\n") {
		t.Fatal("SKILL.md deve começar com o frontmatter YAML (---)")
	}
	fm, err := parseSkillFrontmatter(c)
	if err != nil {
		t.Fatalf("parseSkillFrontmatter: %v", err)
	}
	if fm["name"] != "makercycle" {
		t.Errorf("name = %q; want makercycle", fm["name"])
	}
	d := fm["description"]
	if d == "" || utf8.RuneCountInString(d) > 1024 {
		t.Errorf("description vazia ou acima de 1024 caracteres (%d)", utf8.RuneCountInString(d))
	}
	if !strings.Contains(strings.ToLower(d), "makercycle") {
		t.Errorf("description deve citar makercycle para a ativação automática: %q", d)
	}
	if err := validateAssistantSkill([]byte(c)); err != nil {
		t.Errorf("validateAssistantSkill(repo) = %v", err)
	}
	if n := strings.Count(c, "\n"); n > 500 {
		t.Errorf("SKILL.md com %d linhas; o limite do projeto é 500", n)
	}
}

// AS-H2: o binário embute a skill byte a byte igual ao arquivo do repositório (critério 1).
func TestEmbeddedAssistantSkillMatchesRepo(t *testing.T) {
	if !strings.Contains(readRepoFile(t, "embed.go"), "//go:embed skills/makercycle/SKILL.md\n") {
		t.Error("embed.go deve conter //go:embed skills/makercycle/SKILL.md")
	}
	if len(embeddedAssistantSkill) == 0 {
		t.Fatal("embeddedAssistantSkill vazio")
	}
	if string(embeddedAssistantSkill) != readRepoFile(t, "skills/makercycle/SKILL.md") {
		t.Error("embeddedAssistantSkill difere de skills/makercycle/SKILL.md")
	}
}

// AS-H3: os protocolos operacionais do A2 estão na skill (triagem, -ref, esforço, polling, pós-falha).
func TestAssistantSkillDocumentsProtocols(t *testing.T) {
	c := readRepoFile(t, "skills/makercycle/SKILL.md")
	for _, want := range []string{
		// A2.1 triagem de pré-ciclo
		"git status", "secrets.env", ".gitignore", "makercycle -init",
		// A2.2 co-criação da referência
		"docs/references/", "## Objetivo", "## Escopo / Arquivos prováveis", "## Fora de escopo", "## Critérios de aceite",
		"-ref <slug>.md", "makercycle -task",
		// A2.3 esforço e flags
		"MC_PLAN_EFFORT=low", "MC_PLAN_EFFORT=medium", "MC_PLAN_EFFORT=high", "-graph", "-knowledge-graph", "-manual",
		// A2.4 proibição de polling e progresso sem tokens
		"polling", "sleep", "PROGRESS.json", "makercycle -watch", "MC_NOTIFY",
		// A2.5 recuperação e diagnóstico
		"DECISION.md", "SECURITY_REPORT.md", "-stage 4", "-resume", ".makercycle/telemetry/TELEMETRY.md",
		// A4 alternativa no terminal
		"-refine",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("SKILL.md deve conter %q", want)
		}
	}
	// Os códigos de saída documentados são os reais do binário (o PRD cita 3 = MAX_ATTEMPTS, mas 3 é AMEND_TEST).
	for code, verdict := range map[string]string{"`2`": "SPEC_REVISION_REQUIRED", "`3`": "AMEND_TEST", "`4`": "ESCALATE_PLANNER", "`5`": "RESUME.env"} {
		found := false
		for _, line := range strings.Split(c, "\n") {
			if strings.Contains(line, code) && strings.Contains(line, verdict) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("SKILL.md deve ter uma linha com o código %s e %q", code, verdict)
		}
	}
}

// AS-H4: o .gitignore versiona a skill oficial, mas continua ignorando as skills de terceiros em skills/.
func TestGitignoreKeepsOfficialSkillVersioned(t *testing.T) {
	lines := strings.Split(readRepoFile(t, ".gitignore"), "\n")
	has := func(s string) bool {
		for _, l := range lines {
			if strings.TrimSpace(l) == s {
				return true
			}
		}
		return false
	}
	if !has("!skills/makercycle/") {
		t.Error(".gitignore deve conter a negação !skills/makercycle/")
	}
	if has("skills") {
		t.Error(".gitignore não pode ignorar a pasta skills inteira (a negação de subpasta não funcionaria); use skills/*")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git ausente")
	}
	check := func(p string) int {
		err := exec.Command("git", "check-ignore", "-q", p).Run()
		var ee *exec.ExitError
		switch {
		case err == nil:
			return 0
		case errors.As(err, &ee):
			return ee.ExitCode()
		}
		return -1
	}
	switch code := check("skills/makercycle/SKILL.md"); code {
	case 0:
		t.Error("skills/makercycle/SKILL.md está ignorado pelo git (o go install @latest não a encontraria)")
	case 1:
	default:
		t.Skipf("git check-ignore indisponível (código %d)", code)
	}
	if check("skills/terceiro/SKILL.md") != 0 {
		t.Error("skills de terceiros (skills/terceiro/) devem continuar ignoradas")
	}
}

// AS-H5/AS-X1: parser do frontmatter.
func TestParseSkillFrontmatter(t *testing.T) {
	fm, err := parseSkillFrontmatter(testSkillOK)
	if err != nil {
		t.Fatal(err)
	}
	if fm["name"] != "makercycle" || fm["description"] != "Use ao rodar o makercycle" || fm["license"] != "Apache-2.0" {
		t.Errorf("frontmatter = %v", fm)
	}
	for name, bad := range map[string]string{
		"sem abertura":    "name: makercycle\ndescription: x\n---\n",
		"sem fechamento":  "---\nname: makercycle\ndescription: x\n",
		"vazio":           "",
		"abertura tardia": "\n---\nname: makercycle\ndescription: x\n---\n",
	} {
		if _, err := parseSkillFrontmatter(bad); err == nil {
			t.Errorf("%s: esperado erro", name)
		}
	}
}

// AS-X2: validateAssistantSkill recusa skill sem name/description corretos ou sem corpo.
func TestValidateAssistantSkill(t *testing.T) {
	if err := validateAssistantSkill([]byte(testSkillOK)); err != nil {
		t.Fatalf("skill válida recusada: %v", err)
	}
	for name, bad := range map[string]string{
		"nome errado":     strings.Replace(testSkillOK, "name: makercycle", "name: outra", 1),
		"sem name":        strings.Replace(testSkillOK, "name: makercycle\n", "", 1),
		"sem description": strings.Replace(testSkillOK, "description: \"Use ao rodar o makercycle\"\n", "", 1),
		"description longa": strings.Replace(testSkillOK, "Use ao rodar o makercycle",
			strings.Repeat("a", 1025), 1),
		"sem corpo": "---\nname: makercycle\ndescription: x\n---\n  \n",
	} {
		if err := validateAssistantSkill([]byte(bad)); err == nil {
			t.Errorf("%s: esperado erro", name)
		}
	}
}

// AS-H6/AS-E1: destinos só para as ferramentas cujas pastas existem; all=true (-init-skills) cobre as três.
func TestAssistantSkillDestinations(t *testing.T) {
	root := t.TempDir()
	if got := assistantSkillDestinations(root, false); len(got) != 0 {
		t.Errorf("sem pastas de ferramenta: %v; want vazio", got)
	}
	if err := os.Mkdir(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, ".gemini"), "arquivo, não pasta") // não conta como ferramenta
	got := assistantSkillDestinations(root, false)
	want := []string{filepath.Join(root, ".claude", "skills", "makercycle", "SKILL.md")}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("destinos = %v; want %v", got, want)
	}
	all := assistantSkillDestinations(root, true)
	wantAll := []string{
		filepath.Join(root, ".claude", "skills", "makercycle", "SKILL.md"),
		filepath.Join(root, ".gemini", "skills", "makercycle", "SKILL.md"),
		filepath.Join(root, ".agents", "skills", "makercycle", "SKILL.md"),
	}
	if strings.Join(all, "|") != strings.Join(wantAll, "|") {
		t.Errorf("destinos (all) = %v; want %v", all, wantAll)
	}
}

// AS-H7: cria, mantém quando idêntica e atualiza quando difere (cópia sempre atualizada no -init).
func TestProvisionAssistantSkillCreateKeepUpdate(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(root, ".claude", "skills", "makercycle", "SKILL.md")
	content := []byte(testSkillOK)

	res, err := provisionAssistantSkill(root, content, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Path != dest || res[0].Action != initActionCreated {
		t.Fatalf("1ª execução = %+v; want [%s %s]", res, dest, initActionCreated)
	}
	if got := readString(t, dest); got != testSkillOK {
		t.Errorf("conteúdo gravado difere: %q", got)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(dest); fi.Mode().Perm() != 0o644 {
			t.Errorf("permissão = %v; want 0644", fi.Mode().Perm())
		}
	}

	res, err = provisionAssistantSkill(root, content, false)
	if err != nil || len(res) != 1 || res[0].Action != initActionKept {
		t.Fatalf("2ª execução = %+v, %v; want %s", res, err, initActionKept)
	}

	writeTestFile(t, dest, "versão antiga\n")
	res, err = provisionAssistantSkill(root, content, false)
	if err != nil || len(res) != 1 || res[0].Action != initActionUpdated {
		t.Fatalf("3ª execução = %+v, %v; want %s", res, err, initActionUpdated)
	}
	if got := readString(t, dest); got != testSkillOK {
		t.Error("cópia desatualizada não foi substituída")
	}
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(dest), ".makercycle-*.tmp"))
	if len(matches) != 0 {
		t.Errorf("arquivos temporários esquecidos: %v", matches)
	}
}

// AS-H8/AS-E2: com all=true, cria as três cópias mesmo sem as pastas; sem pastas e sem all, não faz nada.
func TestProvisionAssistantSkillAllAndNone(t *testing.T) {
	root := t.TempDir()
	res, err := provisionAssistantSkill(root, []byte(testSkillOK), false)
	if err != nil || len(res) != 0 {
		t.Fatalf("sem pastas: %+v, %v; want nada", res, err)
	}
	if isDir(filepath.Join(root, ".claude")) || isDir(filepath.Join(root, ".agents")) {
		t.Error("não deve criar pastas de ferramenta sem -init-skills")
	}
	res, err = provisionAssistantSkill(root, []byte(testSkillOK), true)
	if err != nil || len(res) != 3 {
		t.Fatalf("all: %+v, %v; want 3 resultados", res, err)
	}
	for _, tool := range []string{".claude", ".gemini", ".agents"} {
		if got := readString(t, filepath.Join(root, tool, "skills", "makercycle", "SKILL.md")); got != testSkillOK {
			t.Errorf("%s: conteúdo = %q", tool, got)
		}
	}
}

// AS-X3: conteúdo inválido não grava nada.
func TestProvisionAssistantSkillRejectsInvalidContent(t *testing.T) {
	root := t.TempDir()
	if _, err := provisionAssistantSkill(root, []byte("sem frontmatter"), true); err == nil {
		t.Fatal("esperado erro para skill inválida")
	}
	if isFile(filepath.Join(root, ".claude", "skills", "makercycle", "SKILL.md")) {
		t.Error("skill inválida não pode ser gravada")
	}
}

// AS-X4: recusa symlink no arquivo de destino ou nas pastas skills/ e skills/makercycle/ (escrita fora do projeto).
func TestProvisionAssistantSkillRefusesSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks exigem privilégio no Windows")
	}
	t.Run("arquivo", func(t *testing.T) {
		root, outside := t.TempDir(), t.TempDir()
		victim := filepath.Join(outside, "alvo.md")
		writeTestFile(t, victim, "intocado\n")
		dir := filepath.Join(root, ".claude", "skills", "makercycle")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(victim, filepath.Join(dir, "SKILL.md")); err != nil {
			t.Skipf("symlink indisponível: %v", err)
		}
		if _, err := provisionAssistantSkill(root, []byte(testSkillOK), false); err == nil {
			t.Error("esperado erro com SKILL.md simbólico")
		}
		if got := readString(t, victim); got != "intocado\n" {
			t.Errorf("arquivo fora do projeto alterado: %q", got)
		}
	})
	t.Run("pasta", func(t *testing.T) {
		root, outside := t.TempDir(), t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root, ".claude", "skills")); err != nil {
			t.Skipf("symlink indisponível: %v", err)
		}
		if _, err := provisionAssistantSkill(root, []byte(testSkillOK), false); err == nil {
			t.Error("esperado erro com .claude/skills simbólico")
		}
		if isDir(filepath.Join(outside, "makercycle")) {
			t.Error("gravou fora do projeto através do symlink")
		}
	})
}
