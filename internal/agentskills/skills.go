package agentskills

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/runlog"
)

var skillEnvRe = regexp.MustCompile(`^MC_[A-Z0-9]+_SKILL$`)

// collectConfiguredSkills retorna as skills únicas (ordenadas) definidas em variáveis MC_*_SKILL.
func CollectConfiguredSkills(environ []string) []string {
	seen := map[string]bool{}
	var skills []string
	for _, kv := range environ {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) != 2 || !skillEnvRe.MatchString(parts[0]) {
			continue
		}
		for _, v := range splitSkills(parts[1]) {
			if seen[v] {
				continue
			}
			seen[v] = true
			skills = append(skills, v)
		}
	}
	sort.Strings(skills)
	return skills
}

// skillShortName extrai o nome da skill de um identificador "dono/repositório[@versão]".
func skillShortName(id string) string {
	id = strings.TrimSpace(id)
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	if i := strings.Index(id, "@"); i >= 0 {
		id = id[:i]
	}
	return strings.TrimSuffix(id, ".git")
}

// skillSearchRoots lista as pastas onde uma skill pode estar instalada (locais e globais).
func skillSearchRoots(baseDir, home string) []string {
	roots := []string{filepath.Join(baseDir, "skills"), filepath.Join(baseDir, ".agents", "skills")}
	if home != "" {
		roots = append(roots, filepath.Join(home, ".claude", "skills"), filepath.Join(home, ".antigravity", "skills"))
	}
	return roots
}

// skillAliases mapeia o nome curto de uma skill configurada para o nome com que o
// `npx skills add` a registra/instala (a pasta ou a chave do lock diferem do nome do repositório).
var skillAliases = map[string]string{
	"security-audit-skill":    "security-audit",
	"superpowers":             "writing-plans",
	"elephant-goldfish-model": "egm-review",
}

// skillInstalled considera a skill presente se existir uma pasta com o seu nome (ou alias) em alguma
// raiz, ou se algum lock registrar o identificador como origem ou o nome (ou alias) como chave.
// lockPaths aceita vários arquivos separados por os.PathListSeparator
// (ex.: skills-lock.json local e ~/.agents/.skill-lock.json global).
func skillInstalled(skill string, roots []string, lockPaths string) bool {
	name := skillShortName(skill)
	if name == "" {
		return false
	}
	names := []string{name}
	if alias, ok := skillAliases[strings.ToLower(name)]; ok {
		names = append(names, alias)
	}
	for _, r := range roots {
		for _, n := range names {
			if fi, err := os.Stat(filepath.Join(r, n)); err == nil && fi.IsDir() {
				return true
			}
		}
	}
	for _, lockPath := range filepath.SplitList(lockPaths) {
		b, err := os.ReadFile(lockPath)
		if err != nil {
			continue
		}
		var lock struct {
			Skills map[string]struct {
				Source string `json:"source"`
			} `json:"skills"`
		}
		if json.Unmarshal(b, &lock) != nil {
			continue
		}
		for k, v := range lock.Skills {
			if strings.EqualFold(v.Source, skill) {
				return true
			}
			for _, n := range names {
				if strings.EqualFold(k, n) {
					return true
				}
			}
		}
	}
	return false
}

func missingSkills(skills, roots []string, lockPath string) []string {
	var missing []string
	for _, sk := range skills {
		if !skillInstalled(sk, roots, lockPath) {
			missing = append(missing, sk)
		}
	}
	return missing
}

type SkillResult struct {
	Skill  string
	Action string // "presente", "instalada" ou "falha"
	Output string
	Err    error
}

// ensureSkills instala (via install) as skills ausentes, ou todas quando force=true.
func EnsureSkills(skills, roots []string, lockPath string, force bool, install func(string) (string, error)) []SkillResult {
	var res []SkillResult
	for _, sk := range skills {
		if !force && skillInstalled(sk, roots, lockPath) {
			res = append(res, SkillResult{Skill: sk, Action: "presente"})
			continue
		}
		out, err := install(sk)
		r := SkillResult{Skill: sk, Action: "instalada", Output: out, Err: err}
		if err != nil {
			r.Action = "falha"
		}
		res = append(res, r)
	}
	return res
}

func SkillInstallArgs(skill string) []string {
	return []string{"skills", "add", skill, "-g", "-y"}
}

// stageSkills devolve as skills realmente necessárias a partir da etapa inicial.
func StageSkills(startStage int, planner, critic, auditor core.AgentBinding) []string {
	var list []string
	if startStage <= 1 {
		list = append(list, planner.Skill)
	}
	if startStage <= 2 {
		list = append(list, critic.Skill)
	}
	list = append(list, auditor.Skill)
	seen := map[string]bool{}
	var out []string
	for _, sk := range list {
		sk = strings.TrimSpace(sk)
		if sk != "" && !seen[sk] {
			seen[sk] = true
			out = append(out, sk)
		}
	}
	return out
}

func CurrentSkillRoots() ([]string, string) {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	locks := "skills-lock.json"
	if home != "" {
		locks += string(os.PathListSeparator) + filepath.Join(home, ".agents", ".skill-lock.json")
	}
	return skillSearchRoots(cwd, home), locks
}

// preflightSkills avisa (sem bloquear) se alguma skill configurada não está instalada.
func PreflightSkills(skills []string) {
	roots, lock := CurrentSkillRoots()
	missing := missingSkills(skills, roots, lock)
	if len(missing) == 0 {
		return
	}
	msg := fmt.Sprintf("Skills configuradas e não instaladas: %s. Rode `./makercycle -init` para instalá-las.", strings.Join(missing, ", "))
	fmt.Printf("\n[AVISO] %s\n", msg)
	runlog.LogEvent("AVISO (pre-flight): %s", msg)
}
