package projectsetup

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/testutil"
)

const testSkillOK = "---\nname: makercycle\ndescription: \"Use ao rodar o makercycle\"\nlicense: Apache-2.0\n---\n\n# makercycle\n\nCorpo.\n"

// AS-H1: o arquivo versionado tem frontmatter válido (name: makercycle + description ativável).
func TestAssistantSkillFileFrontmatter(t *testing.T) {
	if assistantSkillSourcePath != "skills/makercycle/SKILL.md" {
		t.Fatalf("assistantSkillSourcePath = %q", assistantSkillSourcePath)
	}
	c := testutil.ReadRepoFile(t, assistantSkillSourcePath)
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
	testutil.WriteTestFile(t, filepath.Join(root, ".gemini"), "arquivo, não pasta") // não conta como ferramenta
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

	res, err := ProvisionAssistantSkill(root, content, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Path != dest || res[0].Action != InitActionCreated {
		t.Fatalf("1ª execução = %+v; want [%s %s]", res, dest, InitActionCreated)
	}
	if got := testutil.ReadString(t, dest); got != testSkillOK {
		t.Errorf("conteúdo gravado difere: %q", got)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(dest); fi.Mode().Perm() != 0o644 {
			t.Errorf("permissão = %v; want 0644", fi.Mode().Perm())
		}
	}

	res, err = ProvisionAssistantSkill(root, content, false)
	if err != nil || len(res) != 1 || res[0].Action != InitActionKept {
		t.Fatalf("2ª execução = %+v, %v; want %s", res, err, InitActionKept)
	}

	testutil.WriteTestFile(t, dest, "versão antiga\n")
	res, err = ProvisionAssistantSkill(root, content, false)
	if err != nil || len(res) != 1 || res[0].Action != initActionUpdated {
		t.Fatalf("3ª execução = %+v, %v; want %s", res, err, initActionUpdated)
	}
	if got := testutil.ReadString(t, dest); got != testSkillOK {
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
	res, err := ProvisionAssistantSkill(root, []byte(testSkillOK), false)
	if err != nil || len(res) != 0 {
		t.Fatalf("sem pastas: %+v, %v; want nada", res, err)
	}
	if IsDir(filepath.Join(root, ".claude")) || IsDir(filepath.Join(root, ".agents")) {
		t.Error("não deve criar pastas de ferramenta sem -init-skills")
	}
	res, err = ProvisionAssistantSkill(root, []byte(testSkillOK), true)
	if err != nil || len(res) != 3 {
		t.Fatalf("all: %+v, %v; want 3 resultados", res, err)
	}
	for _, tool := range []string{".claude", ".gemini", ".agents"} {
		if got := testutil.ReadString(t, filepath.Join(root, tool, "skills", "makercycle", "SKILL.md")); got != testSkillOK {
			t.Errorf("%s: conteúdo = %q", tool, got)
		}
	}
}

// AS-X3: conteúdo inválido não grava nada.
func TestProvisionAssistantSkillRejectsInvalidContent(t *testing.T) {
	root := t.TempDir()
	if _, err := ProvisionAssistantSkill(root, []byte("sem frontmatter"), true); err == nil {
		t.Fatal("esperado erro para skill inválida")
	}
	if IsFile(filepath.Join(root, ".claude", "skills", "makercycle", "SKILL.md")) {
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
		testutil.WriteTestFile(t, victim, "intocado\n")
		dir := filepath.Join(root, ".claude", "skills", "makercycle")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(victim, filepath.Join(dir, "SKILL.md")); err != nil {
			t.Skipf("symlink indisponível: %v", err)
		}
		if _, err := ProvisionAssistantSkill(root, []byte(testSkillOK), false); err == nil {
			t.Error("esperado erro com SKILL.md simbólico")
		}
		if got := testutil.ReadString(t, victim); got != "intocado\n" {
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
		if _, err := ProvisionAssistantSkill(root, []byte(testSkillOK), false); err == nil {
			t.Error("esperado erro com .claude/skills simbólico")
		}
		if IsDir(filepath.Join(outside, "makercycle")) {
			t.Error("gravou fora do projeto através do symlink")
		}
	})
}
