package projectsetup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/operafex/makercycle/internal/core"
)

// GlobalKeysResult descreve o que aconteceu com cada chave ao exportar para a home. Só nomes, nunca valores.
type GlobalKeysResult struct {
	Path                                string
	Added, Kept, Conflicts, Overwritten []string // ordem de ProviderAPIKeyNames
}

// Summary devolve o resumo de uma linha da exportação.
func (r GlobalKeysResult) Summary() string {
	list := func(names []string) string {
		if len(names) == 0 {
			return "nenhuma"
		}
		return strings.Join(names, ", ")
	}
	s := "adicionadas: " + list(r.Added) + " | mantidas: " + list(r.Kept) + " | conflito (home preservada): " + list(r.Conflicts)
	if len(r.Overwritten) > 0 {
		s += " | sobrescritas: " + list(r.Overwritten)
	}
	return s
}

// ErrNoProjectAPIKeys indica que o projeto não tem chaves de API para exportar.
var ErrNoProjectAPIKeys = errors.New("nenhuma chave de API no projeto: configure ANTHROPIC_API_KEY, OPENAI_API_KEY, GEMINI_API_KEY ou MC_API_KEY em " + SecretsEnvPath)

// readAPIKeys lê as chaves reconhecidas e preenchidas de um arquivo (mesmas regras das camadas de ambiente).
func readAPIKeys(path string) (map[string]string, error) {
	all, err := MergeEnvLayers([]string{path}, nil)
	if err != nil {
		return nil, err
	}
	keys := map[string]string{}
	for _, name := range ProviderAPIKeyNames {
		if v := all[name]; v != "" {
			keys[name] = v
		}
	}
	return keys, nil
}

// checkGlobalDestination recusa destino que não seja arquivo regular (link simbólico incluído).
func checkGlobalDestination(path string) error {
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("verificando %s: %w", path, err)
	case !fi.Mode().IsRegular():
		return fmt.Errorf("%s não é um arquivo regular (link simbólico ou pasta): nada foi gravado", path)
	}
	return nil
}

// SaveGlobalAPIKeys mescla as chaves de API do projeto no secrets.env global. Em conflito a home vence,
// salvo com force. Comentários e linhas alheias são preservados.
func SaveGlobalAPIKeys(projectPath, globalPath string, force bool) (GlobalKeysResult, error) {
	res := GlobalKeysResult{Path: globalPath}
	project, err := readAPIKeys(projectPath)
	if err != nil {
		return res, err
	}
	if len(project) == 0 {
		return res, ErrNoProjectAPIKeys
	}
	if strings.TrimSpace(globalPath) == "" {
		return res, errors.New("caminho global de secrets.env vazio (diretório home indisponível)")
	}
	if err := checkGlobalDestination(globalPath); err != nil {
		return res, err
	}
	home, err := readAPIKeys(globalPath)
	if err != nil {
		return res, err
	}

	updates := map[string]string{}
	for _, name := range ProviderAPIKeyNames {
		v, ok := project[name]
		if !ok {
			continue
		}
		switch current, exists := home[name]; {
		case !exists:
			res.Added = append(res.Added, name)
			updates[name] = v
		case current == v:
			res.Kept = append(res.Kept, name)
		case force:
			res.Overwritten = append(res.Overwritten, name)
			updates[name] = v
		default:
			res.Conflicts = append(res.Conflicts, name)
		}
	}

	dir := filepath.Dir(globalPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return res, fmt.Errorf("criando %s: %w", dir, err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return res, fmt.Errorf("ajustando permissão de %s: %w", dir, err)
	}
	if len(updates) == 0 {
		if err := os.Chmod(globalPath, 0o600); err != nil {
			return res, fmt.Errorf("ajustando permissão de %s: %w", globalPath, err)
		}
		return res, nil
	}

	data, err := os.ReadFile(globalPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return res, fmt.Errorf("lendo %s: %w", globalPath, err)
	}
	if err := core.WriteFileAtomic(globalPath, mergeKeyLines(string(data), updates), 0o600); err != nil {
		return res, fmt.Errorf("gravando %s: %w", globalPath, err)
	}
	return res, nil
}

// mergeKeyLines troca as linhas que definem as chaves de updates (a primeira recebe o valor novo, as demais
// saem) e acrescenta no fim as chaves que não existiam.
func mergeKeyLines(content string, updates map[string]string) []byte {
	var out []string
	seen := map[string]bool{}
	if content = strings.TrimSuffix(content, "\n"); content != "" {
		for _, line := range strings.Split(content, "\n") {
			trimmed := strings.TrimSpace(line)
			k, _, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(trimmed, "export ")), "=")
			k = strings.TrimSpace(k)
			v, update := updates[k]
			if !ok || !update || strings.HasPrefix(trimmed, "#") {
				out = append(out, line)
				continue
			}
			if !seen[k] {
				seen[k] = true
				out = append(out, k+"="+v)
			}
		}
	}
	for _, name := range ProviderAPIKeyNames {
		if v, ok := updates[name]; ok && !seen[name] {
			out = append(out, name+"="+v)
		}
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

// CompareGlobalAPIKeys separa as chaves do projeto ausentes na home das que têm valor diferente.
func CompareGlobalAPIKeys(projectPath, globalPath string) (missing, different []string, err error) {
	project, err := readAPIKeys(projectPath)
	if err != nil {
		return nil, nil, err
	}
	home, err := readAPIKeys(globalPath)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range ProviderAPIKeyNames {
		v, ok := project[name]
		if !ok {
			continue
		}
		if current, exists := home[name]; !exists {
			missing = append(missing, name)
		} else if current != v {
			different = append(different, name)
		}
	}
	return missing, different, nil
}

// SaveGlobalKeysHint devolve a dica do -save-global sobre chaves que não foram copiadas ("" sem chaves).
func SaveGlobalKeysHint(missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	return "[DICA] As chaves " + strings.Join(missing, ", ") + " não foram copiadas. Para reutilizá-las em outros projetos: makercycle -save-global-keys"
}
