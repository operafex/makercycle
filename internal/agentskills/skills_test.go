package agentskills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/runlog"
)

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
	got := CollectConfiguredSkills(env)
	want := []string{"cloudflare/security-audit-skill", "google/elephant-goldfish-model", "obra/superpowers"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %v; want %v", got, want)
	}
	if len(CollectConfiguredSkills(nil)) != 0 {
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
	res := EnsureSkills(skills, roots, "", false, install)
	if strings.Join(called, ",") != "google/elephant-goldfish-model,x/falha" {
		t.Errorf("instalou: %v", called)
	}
	actions := []string{res[0].Action, res[1].Action, res[2].Action}
	if strings.Join(actions, ",") != "presente,instalada,falha" || res[2].Err == nil {
		t.Errorf("ações: %v", actions)
	}

	called = nil
	EnsureSkills(skills, roots, "", true, install) // -force-skills
	if len(called) != 3 {
		t.Errorf("force deveria reinstalar todas: %v", called)
	}
}

func TestSkillInstallArgs(t *testing.T) {
	if got := strings.Join(SkillInstallArgs("obra/superpowers"), " "); got != "skills add obra/superpowers -g -y" {
		t.Errorf("args = %q", got)
	}
}

func TestStageSkills(t *testing.T) {
	a := core.AgentBinding{Skill: "obra/superpowers"}
	s := core.AgentBinding{Skill: "google/elephant-goldfish-model"}
	se := core.AgentBinding{Skill: "cloudflare/security-audit-skill"}
	if got := StageSkills(1, a, s, se); len(got) != 3 {
		t.Errorf("etapa 1: %v", got)
	}
	if got := StageSkills(2, a, s, se); len(got) != 2 || got[0] != "google/elephant-goldfish-model" {
		t.Errorf("etapa 2: %v", got)
	}
	if got := StageSkills(3, a, s, se); len(got) != 1 || got[0] != "cloudflare/security-audit-skill" {
		t.Errorf("etapa 3: %v", got)
	}
}

func TestPreflightSkillsWarnsAndLogs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	l, err := runlog.InitRunLog(dir, "pre")
	if err != nil {
		t.Fatal(err)
	}
	prev := runlog.Current
	runlog.Current = l
	defer func() { runlog.Current = prev }()
	PreflightSkills([]string{"zzz/skill-que-nao-existe-xyz"})
	l.Close()
	b, _ := os.ReadFile(filepath.Join(dir, "logs", l.Name))
	if !strings.Contains(string(b), "./makercycle -init") || !strings.Contains(string(b), "zzz/skill-que-nao-existe-xyz") {
		t.Errorf("aviso não registrado:\n%s", b)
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
