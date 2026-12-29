package cycle

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
)

const (
	ResumeEnvPath = ".makercycle/state/RESUME.env"
	ExitQuota     = 5
)

// shouldRunStage determina se uma determinada etapa deve ser executada na rodada/tentativa atual.
func ShouldRunStage(stage, startStage, attempt, firstAttempt int) bool {
	if stage <= 2 {
		return startStage <= stage
	}
	return attempt > firstAttempt || stage >= startStage
}

// ResumeState representa o estado salvo de uma execução interrompida.
type ResumeState struct {
	Stage   int
	Demand  string
	Stack   string
	Attempt int
	Manual  bool

	// Estado efetivo de -graph e -knowledge-graph: "true", "false" ou "" (arquivo de versão anterior).
	Graph          string
	KnowledgeGraph string

	Worktree     string // raiz do worktree isolado ("" = sem isolamento)
	WorktreeBase string // árvore git do ponto de partida do worktree
}

// writeResumeState valida e salva o estado de retomada em RESUME.env.
// Nenhum arquivo é criado se houver erro de validação.
func WriteResumeState(path string, st ResumeState) error {
	if st.Stage < 1 || st.Stage > 5 {
		return fmt.Errorf("etapa inválida: %d (deve ser entre 1 e 5)", st.Stage)
	}
	if st.Attempt < 1 {
		return fmt.Errorf("tentativa inválida: %d (deve ser >= 1)", st.Attempt)
	}
	if strings.ContainsAny(st.Demand, "\n\r\"") {
		return fmt.Errorf("valor de demanda contém caracteres inválidos")
	}
	if strings.ContainsAny(st.Stack, "\n\r\"") {
		return fmt.Errorf("valor de stack contém caracteres inválidos")
	}

	if strings.ContainsAny(st.Worktree, "\n\r\"") || strings.ContainsAny(st.WorktreeBase, "\n\r\"") {
		return fmt.Errorf("valor de worktree contém caracteres inválidos")
	}

	updates := map[string]string{
		"MC_RESUME_STAGE":   strconv.Itoa(st.Stage),
		"MC_RESUME_DEMAND":  st.Demand,
		"MC_RESUME_STACK":   st.Stack,
		"MC_RESUME_ATTEMPT": strconv.Itoa(st.Attempt),
		"MC_RESUME_MANUAL":  strconv.FormatBool(st.Manual),
		// Gravadas mesmo vazias: o merge do arquivo manteria o worktree de uma pausa anterior.
		"MC_RESUME_WORKTREE":        st.Worktree,
		"MC_RESUME_WORKTREE_BASE":   st.WorktreeBase,
		"MC_RESUME_GRAPH":           st.Graph,
		"MC_RESUME_KNOWLEDGE_GRAPH": st.KnowledgeGraph,
	}
	return projectsetup.WriteProjectEnv(path, updates)
}

// loadResumeState carrega o estado de retomada de um arquivo .env.
func LoadResumeState(path string) (ResumeState, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return ResumeState{}, fmt.Errorf("arquivo de retomada %s ausente (use ./makercycle -stage <N> -demand <arquivo>)", path)
		}
		return ResumeState{}, fmt.Errorf("lendo arquivo de retomada %s: %w", path, err)
	}

	env := projectsetup.ParseEnvContent(string(data))
	rawStage, ok := env["MC_RESUME_STAGE"]
	if !ok || strings.TrimSpace(rawStage) == "" {
		return ResumeState{}, fmt.Errorf("MC_RESUME_STAGE ausente em %s", path)
	}
	stage, err := strconv.Atoi(strings.TrimSpace(rawStage))
	if err != nil || stage < 1 || stage > 5 {
		return ResumeState{}, fmt.Errorf("MC_RESUME_STAGE inválido em %s: %q", path, rawStage)
	}

	attempt := 1
	if rawAttempt, hasAttempt := env["MC_RESUME_ATTEMPT"]; hasAttempt && strings.TrimSpace(rawAttempt) != "" {
		att, err := strconv.Atoi(strings.TrimSpace(rawAttempt))
		if err != nil || att < 1 {
			return ResumeState{}, fmt.Errorf("MC_RESUME_ATTEMPT inválido em %s: %q", path, rawAttempt)
		}
		attempt = att
	}

	manual := false
	if rawManual, hasManual := env["MC_RESUME_MANUAL"]; hasManual && strings.TrimSpace(rawManual) != "" {
		m, err := strconv.ParseBool(strings.TrimSpace(rawManual))
		if err != nil {
			return ResumeState{}, fmt.Errorf("MC_RESUME_MANUAL inválido em %s: %q", path, rawManual)
		}
		manual = m
	}

	for _, key := range []string{"MC_RESUME_GRAPH", "MC_RESUME_KNOWLEDGE_GRAPH"} {
		if v := env[key]; v != "" && v != "true" && v != "false" {
			return ResumeState{}, fmt.Errorf("%s inválido em %s: %q", key, path, v)
		}
	}

	return ResumeState{
		Stage:   stage,
		Demand:  env["MC_RESUME_DEMAND"],
		Stack:   env["MC_RESUME_STACK"],
		Attempt: attempt,
		Manual:  manual,

		Graph:          env["MC_RESUME_GRAPH"],
		KnowledgeGraph: env["MC_RESUME_KNOWLEDGE_GRAPH"],

		Worktree:     env["MC_RESUME_WORKTREE"],
		WorktreeBase: env["MC_RESUME_WORKTREE_BASE"],
	}, nil
}

// ResumeFlag resolve uma opção na retomada: flag explícita, depois o valor salvo, depois "sem opinião"
// (vale o ambiente).
func ResumeFlag(saved string, flagSet, flagValue bool) (set, value bool) {
	if flagSet {
		return true, flagValue
	}
	return saved != "", saved == "true"
}

// clearResumeState remove o arquivo de estado de retomada se existir.
func ClearResumeState(path string) error {
	err := os.Remove(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return nil
}

// resumeStack resolve a configuração da stack para a retomada a partir do nome salvo.
func ResumeStack(name, envPath, root string) (core.StackConfig, error) {
	if strings.TrimSpace(name) == "" {
		return core.StackConfig{}, errors.New("nome da stack vazio")
	}
	if proj, err := projectsetup.LoadProjectStack(envPath); err == nil && proj.Name == name {
		return proj, nil
	}
	candidates := []core.StackConfig{
		projectsetup.GoStack(root),
		projectsetup.RailsStack(root),
		projectsetup.TsStack(root),
		projectsetup.NodeStack(root),
	}
	for _, c := range candidates {
		if c.Name == name && c.TestCmd != "" {
			return c, nil
		}
	}
	return core.StackConfig{}, fmt.Errorf("stack %q não encontrada; selecione uma stack manualmente usando -stage N -demand <arquivo>", name)
}

// quotaInterruptionReport gera o relatório de interrupção por cota em português.
func QuotaInterruptionReport(st ResumeState, stageLabel, eta string) string {
	var cmd string
	if st.Demand != "" {
		cmd = fmt.Sprintf("./makercycle -stage %d -demand %s", st.Stage, st.Demand)
	} else {
		cmd = fmt.Sprintf("./makercycle -stage %d", st.Stage)
	}
	if st.Worktree != "" {
		// -stage/-demand rodaria fora do worktree e perderia o trabalho feito nele.
		cmd = "Worktree mantido em: " + st.Worktree
	}
	return fmt.Sprintf("Etapa interrompida: %s\nTentativa atual: %d\nMotivo: bloqueio por limite de tokens/cota\nTempo para continuar: %s\n\nComandos prontos para continuar:\n  ./makercycle -resume\n  %s\n",
		stageLabel, st.Attempt, eta, cmd)
}

// validateRunFlags valida a combinação de flags passadas na linha de comando.
func ValidateRunFlags(task, demand string, resume, stageSet bool) error {
	if task != "" && demand != "" {
		return errors.New("as flags -task e -demand são mutuamente exclusivas")
	}
	if resume && (task != "" || demand != "" || stageSet) {
		return errors.New("a flag -resume não pode ser combinada com -task, -demand ou -stage")
	}
	return nil
}

// parseWorktreeBool lê um booleano das chaves MC_*; vazio é falso.
func parseWorktreeBool(key, raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes", "on":
		return true, nil
	case "false", "0", "no", "off", "":
		return false, nil
	}
	return false, fmt.Errorf("%s inválido: %q (use true ou false)", key, raw)
}

func ResolveWorktreeConfig(flagSet, flagValue bool, dir string, resume bool, getenv func(string) string) (WorktreeConfig, error) {
	var cfg WorktreeConfig
	for _, k := range []struct {
		key string
		dst *bool
	}{
		{"MC_ISOLATE_WORKTREE", &cfg.Enabled},
		{"MC_WORKTREE_KEEP_ON_FAILURE", &cfg.KeepOnFailure},
		{"MC_WORKTREE_APPLY_ON_APPROVE", &cfg.ApplyOnApprove},
	} {
		v, err := parseWorktreeBool(k.key, getenv(k.key))
		if err != nil {
			return WorktreeConfig{}, err
		}
		*k.dst = v
	}
	if flagSet {
		cfg.Enabled = flagValue
	}
	cfg.Dir = strings.TrimSpace(dir)
	if cfg.Dir != "" && resume {
		return WorktreeConfig{}, errors.New("-worktree-dir não pode ser usado com -resume: a retomada volta ao worktree salvo")
	}
	if cfg.Dir != "" && !cfg.Enabled {
		return WorktreeConfig{}, errors.New("-worktree-dir exige -worktree (ou MC_ISOLATE_WORKTREE=true)")
	}
	return cfg, nil
}

// resolveDemandFlag valida e normaliza o caminho do arquivo de demanda.
// Garante que o arquivo exista, seja regular e resida diretamente em <docsDir>/demands/.
func ResolveDemandFlag(path, docsDir string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", errors.New("caminho de demanda vazio")
	}
	if docsDir == "" {
		docsDir = "docs"
	}
	demandsDir := filepath.Join(docsDir, "demands")

	if !strings.Contains(trimmed, "/") && !strings.Contains(trimmed, string(filepath.Separator)) {
		trimmed = filepath.Join(demandsDir, trimmed)
	}

	cleanPath := filepath.Clean(trimmed)
	rel, err := filepath.Rel(demandsDir, cleanPath)
	if err != nil {
		return "", fmt.Errorf("erro ao calcular caminho relativo para %s: %w", cleanPath, err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || strings.Contains(rel, string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("caminho %q fora do diretório de demandas %s", path, demandsDir)
	}

	if filepath.Ext(cleanPath) != ".md" {
		return "", fmt.Errorf("demanda deve ter extensão .md: %s", cleanPath)
	}
	if filepath.Base(cleanPath) == "INDEX.md" {
		return "", fmt.Errorf("INDEX.md não é uma demanda: %s", cleanPath)
	}

	fi, err := os.Stat(cleanPath)
	if err != nil {
		return "", fmt.Errorf("demanda %s não encontrada: %w", cleanPath, err)
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s não é um arquivo regular", cleanPath)
	}

	return filepath.ToSlash(cleanPath), nil
}

// demandTitle lê a primeira linha que inicia com '# Demanda:' no arquivo indicado.
func DemandTitle(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("lendo demanda %s: %w", path, err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "# Demanda:") {
			title := strings.TrimSpace(strings.TrimPrefix(line, "# Demanda:"))
			return title, nil
		}
	}
	return "", fmt.Errorf("título da demanda ausente em %s (esperado '# Demanda: ...')", path)
}

func AttachWorktree(cfg WorktreeConfig, mainDir, docsDir string, st ResumeState) (*WorktreeSession, error) {
	s, err := newWorktreeSession(cfg, mainDir, docsDir)
	if err != nil {
		return nil, fmt.Errorf("retomando o worktree %s: %w", st.Worktree, err)
	}
	wtInfo, err := os.Stat(st.Worktree)
	if err != nil || !wtInfo.IsDir() {
		return nil, fmt.Errorf("o worktree salvo não existe mais: %s", st.Worktree)
	}
	if topInfo, err := os.Stat(s.TopLevel); err == nil && os.SameFile(wtInfo, topInfo) {
		return nil, fmt.Errorf("o worktree salvo é o próprio repositório principal: %s", st.Worktree)
	}
	list, err := worktreeGit(s.TopLevel, nil, nil, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("retomando o worktree %s: %w", st.Worktree, err)
	}
	registered := false
	for _, line := range strings.Split(string(list), "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			if fi, err := os.Stat(p); err == nil && os.SameFile(fi, wtInfo) {
				registered = true
			}
		}
	}
	if !registered {
		return nil, fmt.Errorf("a pasta salva não é um worktree deste repositório: %s", st.Worktree)
	}
	if st.WorktreeBase == "" {
		return nil, fmt.Errorf("MC_RESUME_WORKTREE_BASE ausente para o worktree %s", st.Worktree)
	}
	s.Path, s.BaseTree = st.Worktree, st.WorktreeBase
	s.WorkDir = filepath.Join(s.Path, filepath.FromSlash(s.prefix))
	return s, nil
}

func (s *WorktreeSession) WithResume(st ResumeState) ResumeState {
	if s != nil {
		st.Worktree, st.WorktreeBase = s.Path, s.BaseTree
	}
	return st
}

// clearOwnResume apaga o RESUME.env da main somente se ele apontar para este worktree.
func (s *WorktreeSession) clearOwnResume() {
	p := s.MainPath(ResumeEnvPath)
	if content, err := core.ReadFile(p); err == nil && projectsetup.ParseEnvContent(content)["MC_RESUME_WORKTREE"] == s.Path {
		_ = ClearResumeState(p)
	}
}
