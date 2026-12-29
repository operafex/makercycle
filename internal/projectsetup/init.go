package projectsetup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/operafex/makercycle/internal/agentskills"
	"github.com/operafex/makercycle/internal/core"
)

// modelsEnvPath é o models.env do projeto (versionado, sem segredos).
const ModelsEnvPath = ".makercycle/config/models.env"

// Rótulos das ações do -init (aparecem no terminal e no log; são contrato de teste).
const (
	InitActionCreated      = "criado"
	InitActionKept         = "mantido"
	InitActionOverwritten  = "sobrescrito"
	initActionUpdated      = "atualizado"
	initActionFromGlobal   = "copiado da home"
	initActionFromEmbedded = "template embutido"
)

const gitignoreHeader = "# MakerCycle (gerado por makercycle -init)"

// gitignoreEntries são as entradas que o -init garante no .gitignore do projeto.
var gitignoreEntries = []string{".makercycle/state/", ".makercycle/telemetry/", ".makercycle/config/secrets.env"}

// codeFileExtensions são as extensões que indicam a existência de código-fonte (SCAN do -init).
var CodeFileExtensions = []string{".go", ".rb", ".py", ".js", ".jsx", ".ts", ".tsx", ".java", ".kt", ".rs", ".php", ".cs", ".swift", ".c", ".h", ".cpp", ".ex", ".exs", ".scala", ".dart"}

// codeScanSkipDirs são pastas (além das ocultas) ignoradas na detecção de código.
var codeScanSkipDirs = map[string]bool{"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true}

type InitFileResult struct {
	Path   string // caminho no disco (filepath.Join do destino informado)
	Action string // um dos initAction*
}

type InitPaths struct {
	Root             string // raiz do projeto ("." no CLI)
	DocsDir          string // relativo a Root
	GlobalModelsEnv  string // "" = sem home
	GlobalSecretsEnv string // "" = sem home
}

// extractEmbeddedAgents grava os *.md de nível superior de embeddedAgentsDir em destDir.
// Arquivos existentes são mantidos, salvo com force.
func ExtractEmbeddedAgents(agents fs.FS, destDir string, force bool) ([]InitFileResult, error) {
	entries, err := fs.ReadDir(agents, EmbeddedAgentsDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return nil, err
	}
	var res []InitFileResult
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		data, err := fs.ReadFile(agents, path.Join(EmbeddedAgentsDir, e.Name()))
		if err != nil {
			return res, err
		}
		dest := filepath.Join(destDir, e.Name())
		action := InitActionCreated
		if _, statErr := os.Stat(dest); statErr == nil {
			if !force {
				res = append(res, InitFileResult{Path: dest, Action: InitActionKept})
				continue
			}
			action = InitActionOverwritten
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return res, statErr
		}
		if err := core.WriteFileAtomic(dest, data, 0644); err != nil {
			return res, err
		}
		res = append(res, InitFileResult{Path: dest, Action: action})
	}
	return res, nil
}

// EnsureDocsGitkeeps cria <docs>/{demands,logs,references,comparisons} com .gitkeep vazio (existentes são preservados).
func EnsureDocsGitkeeps(docsDir string) ([]InitFileResult, error) {
	var res []InitFileResult
	for _, sub := range []string{"demands", "logs", "references", "comparisons"} {
		dir := filepath.Join(docsDir, sub)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return res, err
		}
		keep := filepath.Join(dir, ".gitkeep")
		_, statErr := os.Stat(keep)
		switch {
		case statErr == nil:
			res = append(res, InitFileResult{Path: keep, Action: InitActionKept})
		case errors.Is(statErr, fs.ErrNotExist):
			if err := os.WriteFile(keep, nil, 0644); err != nil {
				return res, err
			}
			res = append(res, InitFileResult{Path: keep, Action: InitActionCreated})
		default:
			return res, statErr
		}
	}
	return res, nil
}

// globalModelsEnvPath devolve <home>/.makercycle/config/models.env.
func GlobalModelsEnvPath(home string) (string, error) {
	if strings.TrimSpace(home) == "" {
		return "", errors.New("diretório home indisponível")
	}
	return filepath.Join(home, ".makercycle", "config", "models.env"), nil
}

// provisionModelsEnv garante o models.env do projeto: mantém o existente; senão copia o global
// (arquivo regular) ou, na ausência dele, grava o template embutido.
func provisionModelsEnv(projectPath, globalPath string, template []byte) (InitFileResult, error) {
	if IsFile(projectPath) {
		return InitFileResult{Path: projectPath, Action: InitActionKept}, nil
	}
	if err := os.MkdirAll(filepath.Dir(projectPath), 0755); err != nil {
		return InitFileResult{}, err
	}
	data, action := template, initActionFromEmbedded
	if globalPath != "" && IsFile(globalPath) {
		b, err := os.ReadFile(globalPath)
		if err != nil {
			return InitFileResult{}, err
		}
		data, action = b, initActionFromGlobal
	}
	if err := core.WriteFileAtomic(projectPath, data, 0644); err != nil {
		return InitFileResult{}, err
	}
	return InitFileResult{Path: projectPath, Action: action}, nil
}

// saveGlobalModelsEnv copia o models.env do projeto para o caminho global (sobrescreve; pasta 0700, arquivo 0600).
func SaveGlobalModelsEnv(projectPath, globalPath string) error {
	if strings.TrimSpace(globalPath) == "" {
		return errors.New("caminho global de models.env vazio")
	}
	b, err := os.ReadFile(projectPath)
	if err != nil {
		return fmt.Errorf("lendo %s: %w", projectPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(globalPath), 0700); err != nil {
		return err
	}
	return core.WriteFileAtomic(globalPath, b, 0600)
}

// normalizeGitignoreEntry descarta espaços, '\r' e uma barra inicial e uma final.
func normalizeGitignoreEntry(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r", ""))
	s = strings.TrimPrefix(s, "/")
	return strings.TrimSuffix(s, "/")
}

// ensureGitignoreEntries acrescenta (em bloco, após gitignoreHeader) as entradas ausentes e devolve as adicionadas.
// Linhas comentadas (#) ou negadas (!) não contam como presentes.
func ensureGitignoreEntries(path string, entries []string) ([]string, error) {
	data, err := os.ReadFile(path)
	existed := true
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		existed = false
	}

	present := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "!") {
			continue
		}
		present[normalizeGitignoreEntry(l)] = true
	}
	var added []string
	for _, e := range entries {
		if !present[normalizeGitignoreEntry(e)] {
			added = append(added, e)
		}
	}
	if len(added) == 0 {
		return nil, nil
	}

	var sb strings.Builder
	if existed && len(data) > 0 {
		sb.Write(data)
		if !strings.HasSuffix(sb.String(), "\n") {
			sb.WriteString("\n")
		}
		if !strings.HasSuffix(sb.String(), "\n\n") {
			sb.WriteString("\n")
		}
	}
	sb.WriteString(gitignoreHeader + "\n")
	for _, e := range added {
		sb.WriteString(e + "\n")
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0644); err != nil {
		return nil, err
	}
	return added, nil
}

// EnsureProjectGitignore garante no .gitignore de root as entradas do makercycle.
func EnsureProjectGitignore(root, docsDir string) error {
	path := filepath.Join(root, ".gitignore")
	if _, err := ensureGitignoreEntries(path, gitignoreEntries); err != nil {
		return err
	}
	_, err := ensureComparisonsGitignore(path, docsDir)
	return err
}

// ensureComparisonsGitignore ignora os resultados de <docs>/comparisons e mantém o .gitkeep versionável.
// A ordem importa: a negação precisa vir depois do padrão.
func ensureComparisonsGitignore(path, docsDir string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	dir := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(docsDir)), "/") + "/comparisons/"
	ignore, keep := dir+"*", "!"+dir+".gitkeep"
	present := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		present[strings.TrimSpace(line)] = true
	}
	var add []string
	switch {
	case !present[ignore]:
		add = []string{ignore, keep}
	case !present[keep]:
		add = []string{keep}
	default:
		return false, nil
	}
	content := string(data)
	switch {
	case content == "":
		content = gitignoreHeader + "\n"
	case !strings.HasSuffix(content, "\n"):
		content += "\n"
	}
	content += strings.Join(add, "\n") + "\n"
	return true, os.WriteFile(path, []byte(content), 0644)
}

// provisionInitAssets cria a estrutura .makercycle/ e provisiona agentes, .gitkeep, models.env e .gitignore.
func ProvisionInitAssets(p InitPaths, agents fs.FS, modelsTemplate []byte, force bool) ([]InitFileResult, error) {
	mcDir := filepath.Join(p.Root, ".makercycle")
	for _, sub := range []string{"agents", "config", "state", "telemetry"} {
		dir := filepath.Join(mcDir, sub)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
	}

	var all []InitFileResult

	agentsDir := filepath.Join(mcDir, "agents")
	res, err := ExtractEmbeddedAgents(agents, agentsDir, force)
	if err != nil {
		return all, fmt.Errorf("%s: %w", agentsDir, err)
	}
	all = append(all, res...)

	docsPath := filepath.Join(p.Root, p.DocsDir)
	res, err = EnsureDocsGitkeeps(docsPath)
	if err != nil {
		return all, fmt.Errorf("%s: %w", docsPath, err)
	}
	all = append(all, res...)

	modelsPath := filepath.Join(p.Root, ModelsEnvPath)
	mr, err := provisionModelsEnv(modelsPath, p.GlobalModelsEnv, modelsTemplate)
	if err != nil {
		return all, fmt.Errorf("%s: %w", modelsPath, err)
	}
	all = append(all, mr)

	secretsPath := filepath.Join(p.Root, SecretsEnvPath)
	sr, err := provisionSecretsEnv(secretsPath, p.GlobalSecretsEnv)
	if err != nil {
		return all, fmt.Errorf("%s: %w", secretsPath, err)
	}
	all = append(all, sr)

	giPath := filepath.Join(p.Root, ".gitignore")
	_, statErr := os.Stat(giPath)
	existed := statErr == nil
	added, err := ensureGitignoreEntries(giPath, gitignoreEntries)
	if err != nil {
		return all, fmt.Errorf("%s: %w", giPath, err)
	}
	comparisons, err := ensureComparisonsGitignore(giPath, p.DocsDir)
	if err != nil {
		return all, fmt.Errorf("%s: %w", giPath, err)
	}
	changed := len(added) > 0 || comparisons
	action := InitActionKept
	switch {
	case changed && !existed:
		action = InitActionCreated
	case changed:
		action = initActionUpdated
	}
	all = append(all, InitFileResult{Path: giPath, Action: action})
	return all, nil
}

// hasCodeFiles informa se root contém arquivos de código (ignora pastas ocultas e de dependências/build).
func HasCodeFiles(root string) bool {
	exts := map[string]bool{}
	for _, e := range CodeFileExtensions {
		exts[e] = true
	}
	found := false
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && p != root {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || codeScanSkipDirs[d.Name()]) {
				return fs.SkipDir
			}
			return nil
		}
		if exts[strings.ToLower(filepath.Ext(d.Name()))] {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// initSkillsToInstall devolve as skills declaradas em MC_*_SKILL (sem fallback para as flags).
func InitSkillsToInstall(environ []string) []string {
	return agentskills.CollectConfiguredSkills(environ)
}

// initRequiredBinaries lista os binários exigidos: os dos agentes (únicos), npx (só com skills) e git.
func InitRequiredBinaries(agents []core.AgentBinding, skills []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		n = strings.TrimSpace(n)
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, a := range agents {
		add(a.Bin)
	}
	if len(skills) > 0 {
		add("npx")
	}
	add("git")
	return out
}

// refreshBindingFromEnv aplica MC_<ALIAS>_{BIN,MODEL,ARGS,SKILL} não vazios sobre o binding,
// exceto os campos cujas flags (<alias>-bin|-model|-args|-skill) foram passadas explicitamente.
func RefreshBindingFromEnv(a core.AgentBinding, getenv func(string) string, setFlags map[string]bool) core.AgentBinding {
	prefix := "MC_" + strings.ToUpper(a.Alias) + "_"
	flagPrefix := strings.ToLower(a.Alias) + "-"
	apply := func(suffix string, field *string) {
		if setFlags[flagPrefix+strings.ToLower(suffix)] {
			return
		}
		if v := strings.TrimSpace(getenv(prefix + suffix)); v != "" {
			*field = v
		}
	}
	apply("BIN", &a.Bin)
	apply("MODEL", &a.Model)
	apply("ARGS", &a.Args)
	apply("SKILL", &a.Skill)
	return a
}

// SecretKeyNames são as variáveis que nunca vão para commit, relatório ou simulação.
func SecretKeyNames() []string {
	return append([]string{"MC_OMNIROUTE_API_KEY", "ANTHROPIC_AUTH_TOKEN", "LLM_API_KEY"}, ProviderAPIKeyNames...)
}
