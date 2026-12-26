package projectsetup

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/core"
)

// assistantSkillSourcePath é a cópia versionada da skill oficial (origem do `npx skills add operafex/makercycle`).
const assistantSkillSourcePath = "skills/makercycle/SKILL.md"

// assistantSkillMaxDescription é o limite de runas da description do frontmatter.
const assistantSkillMaxDescription = 1024

// assistantSkillTools são as pastas das ferramentas que recebem a skill, em ordem fixa.
var assistantSkillTools = []string{".claude", ".gemini", ".agents"}

// splitSkillFrontmatter separa o frontmatter YAML simples (chave: valor) do corpo do SKILL.md.
func splitSkillFrontmatter(content string) (map[string]string, string, error) {
	const open, closing = "---\n", "\n---\n"
	if !strings.HasPrefix(content, open) {
		return nil, "", errors.New("SKILL.md deve começar com o frontmatter YAML (---)")
	}
	rest := content[len(open):]
	end := strings.Index(rest, closing)
	if end < 0 {
		return nil, "", errors.New("frontmatter do SKILL.md sem o fechamento (---)")
	}
	fm := map[string]string{}
	for _, line := range strings.Split(rest[:end], "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fm[strings.TrimSpace(key)] = unquoteSkillValue(strings.TrimSpace(val))
	}
	return fm, rest[end+len(closing):], nil
}

// unquoteSkillValue remove um par de aspas simples ou duplas ao redor do valor.
func unquoteSkillValue(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

// parseSkillFrontmatter lê as chaves do frontmatter do SKILL.md.
func parseSkillFrontmatter(content string) (map[string]string, error) {
	fm, _, err := splitSkillFrontmatter(content)
	return fm, err
}

// validateAssistantSkill confere name, description e corpo da skill antes de qualquer gravação.
func validateAssistantSkill(content []byte) error {
	fm, body, err := splitSkillFrontmatter(string(content))
	if err != nil {
		return err
	}
	if fm["name"] != "makercycle" {
		return fmt.Errorf("SKILL.md: name deve ser \"makercycle\" (veio %q)", fm["name"])
	}
	desc := fm["description"]
	if desc == "" {
		return errors.New("SKILL.md: description ausente")
	}
	if n := utf8.RuneCountInString(desc); n > assistantSkillMaxDescription {
		return fmt.Errorf("SKILL.md: description com %d caracteres (limite %d)", n, assistantSkillMaxDescription)
	}
	if strings.TrimSpace(body) == "" {
		return errors.New("SKILL.md: corpo vazio")
	}
	return nil
}

// assistantSkillDestinations lista os SKILL.md de destino: as ferramentas cuja pasta existe em root, ou todas com all.
func assistantSkillDestinations(root string, all bool) []string {
	var dests []string
	for _, tool := range assistantSkillTools {
		if all || IsDir(filepath.Join(root, tool)) {
			dests = append(dests, filepath.Join(root, tool, "skills", "makercycle", "SKILL.md"))
		}
	}
	return dests
}

// refuseSymlink devolve erro se path existir e for link simbólico.
func refuseSymlink(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("recusado: %s é um link simbólico", path)
	}
	return nil
}

// provisionAssistantSkill grava a skill oficial em cada destino: criada, mantida (idêntica) ou atualizada.
// A skill pertence ao makercycle, então uma cópia diferente é sempre substituída (sem exigir -force).
func ProvisionAssistantSkill(root string, content []byte, all bool) ([]InitFileResult, error) {
	if err := validateAssistantSkill(content); err != nil {
		return nil, err
	}
	var res []InitFileResult
	for _, dest := range assistantSkillDestinations(root, all) {
		dir := filepath.Dir(dest)
		for _, p := range []string{filepath.Dir(dir), dir, dest} {
			if err := refuseSymlink(p); err != nil {
				return res, err
			}
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return res, err
		}
		action := InitActionCreated
		if cur, err := os.ReadFile(dest); err == nil {
			if bytes.Equal(cur, content) {
				res = append(res, InitFileResult{Path: dest, Action: InitActionKept})
				continue
			}
			action = initActionUpdated
		} else if !errors.Is(err, os.ErrNotExist) {
			return res, err
		}
		if err := core.WriteFileAtomic(dest, content, 0o644); err != nil {
			return res, err
		}
		res = append(res, InitFileResult{Path: dest, Action: action})
	}
	return res, nil
}
