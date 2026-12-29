package cycle

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/knowledge"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
)

const (
	WorktreePatchPath = ".makercycle/state/WORKTREE.patch"
	ExitInterrupted   = 130
)

type WorktreeConfig struct { // comparável com ==
	Enabled, KeepOnFailure, ApplyOnApprove bool
	Dir                                    string // valor cru de -worktree-dir, sem espaços nas pontas
	Commit                                 string // base do worktree; vazio = HEAD
}

type worktreeOutcome int

const (
	worktreeFailed worktreeOutcome = iota // valor zero: toda saída não marcada é falha
	WorktreePaused
	WorktreeApproved
)

type WorktreeSession struct {
	TopLevel string // raiz do repositório principal
	MainDir  string // diretório de onde o makercycle foi chamado
	Path     string // raiz do worktree
	WorkDir  string // Path + subpasta de MainDir dentro do repositório
	BaseTree string // árvore git do ponto de partida

	cfg        WorktreeConfig
	docsDir    string
	demandFile string
	prefix     string // subpasta de MainDir relativa à raiz, com "/" no fim (ou vazia)
	outcome    worktreeOutcome
	closed     bool
}

// worktreeGit executa o git em dir e devolve o stdout cru.
func worktreeGit(dir string, env []string, stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func worktreeGitLine(dir string, env []string, args ...string) (string, error) {
	out, err := worktreeGit(dir, env, nil, args...)
	return strings.TrimRight(string(out), "\r\n"), err
}

// newWorktreeSession localiza o repositório de mainDir e valida o diretório de docs.
func newWorktreeSession(cfg WorktreeConfig, mainDir, docsDir string) (*WorktreeSession, error) {
	mainDir, err := filepath.Abs(mainDir)
	if err != nil {
		return nil, err
	}
	top, err := worktreeGitLine(mainDir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("o isolamento por worktree exige um repositório git: %w", err)
	}
	prefix, err := worktreeGitLine(mainDir, nil, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	if !filepath.IsLocal(docsDir) {
		return nil, fmt.Errorf("com worktree, o diretório de docs deve ficar dentro do projeto: %s", docsDir)
	}
	return &WorktreeSession{
		TopLevel: filepath.FromSlash(top), MainDir: mainDir, prefix: prefix,
		cfg: cfg, docsDir: filepath.Clean(docsDir),
	}, nil
}

// WorktreeDirName é o nome da pasta do worktree de uma execução: <repositório saneado>-<RunID>.
func WorktreeDirName(topLevel, runID string) string {
	return knowledge.SanitizeRepoName(filepath.Base(topLevel)) + "-" + runID
}

func PlanWorktree(cfg WorktreeConfig, mainDir, home, docsDir, runID string) (*WorktreeSession, error) {
	s, err := newWorktreeSession(cfg, mainDir, docsDir)
	if err != nil {
		return nil, err
	}
	if _, err := worktreeGit(s.TopLevel, nil, nil, "rev-parse", "--verify", "HEAD"); err != nil {
		return nil, fmt.Errorf("o repositório ainda não tem nenhum commit; faça o primeiro commit antes de usar o worktree: %w", err)
	}

	dir := cfg.Dir
	tilde := dir == "~" || strings.HasPrefix(dir, "~/")
	if (dir == "" || tilde) && home == "" {
		return nil, errors.New("pasta home indisponível; informe -worktree-dir com um caminho completo")
	}
	switch {
	case dir == "":
		dir = filepath.Join(home, ".makercycle", "worktrees")
	case tilde:
		dir = filepath.Join(home, strings.TrimPrefix(dir, "~"))
	case !filepath.IsAbs(dir):
		dir = filepath.Join(s.MainDir, dir)
	}
	dir = filepath.Clean(dir)
	if knowledge.IsPathInside(dir, s.TopLevel) {
		return nil, fmt.Errorf("a pasta dos worktrees deve ficar fora do repositório: %s", dir)
	}
	s.Path = filepath.Join(dir, WorktreeDirName(s.TopLevel, runID))
	s.WorkDir = filepath.Join(s.Path, filepath.FromSlash(s.prefix))
	return s, nil
}

// copyRegularFile copia src para dst de forma atômica, criando as pastas.
func copyRegularFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return core.WriteFileAtomic(dst, data, info.Mode().Perm())
}

// copyTree copia os arquivos regulares de from/root para to/root, ignorando symlinks e os caminhos
// (relativos a from, com "/") marcados em skip.
func copyTree(from, to, root string, skip map[string]bool) error {
	return filepath.WalkDir(filepath.Join(from, root), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		if skip[filepath.ToSlash(rel)] || d.Name() == ".git" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyRegularFile(p, filepath.Join(to, rel))
	})
}

// seed copia .makercycle e docs para o worktree; extra são caminhos a mais que ficam de fora.
func (s *WorktreeSession) seed(extra ...string) error {
	docs := filepath.ToSlash(s.docsDir)
	skip := map[string]bool{
		".makercycle/config/secrets.env": true, // as chaves já estão no ambiente do processo
		".makercycle/telemetry":          true,
		ResumeEnvPath:                    true,
		ProgressPath:                     true,
		WorktreePatchPath:                true,
		path.Join(docs, "logs"):          true,
	}
	for _, p := range extra {
		skip[filepath.ToSlash(p)] = true
	}
	for _, root := range []string{".makercycle", s.docsDir} {
		if err := copyTree(s.MainDir, s.WorkDir, root, skip); err != nil {
			return fmt.Errorf("copiando %s para o worktree: %w", root, err)
		}
	}
	return nil
}

// syncMaps deixa os mapas do orquestrador do worktree iguais aos da main.
func (s *WorktreeSession) syncMaps() error {
	for _, p := range []string{knowledge.ImpactReportPath, knowledge.ImpactTargetsPath, knowledge.KnowledgeImpactPath, knowledge.RecentFailuresPath} {
		src, dst := filepath.Join(s.MainDir, p), filepath.Join(s.WorkDir, p)
		if projectsetup.IsFile(src) {
			if err := copyRegularFile(src, dst); err != nil {
				return err
			}
		} else if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// adoptReferences mantém as referências do PLANNER legíveis de dentro do worktree.
func (s *WorktreeSession) adoptReferences(refs []string) ([]string, error) {
	var out []string
	for _, ref := range refs {
		local := filepath.FromSlash(ref)
		src := local
		if !filepath.IsAbs(local) {
			src = filepath.Join(s.MainDir, local)
		}
		f, err := os.Open(src)
		if err != nil {
			return nil, fmt.Errorf("lendo a referência %s: %w", ref, err)
		}
		_ = f.Close()
		switch {
		case filepath.IsAbs(local):
		case filepath.IsLocal(local):
			if err := copyRegularFile(src, filepath.Join(s.WorkDir, local)); err != nil {
				return nil, fmt.Errorf("copiando a referência %s: %w", ref, err)
			}
		default:
			ref = filepath.ToSlash(src)
		}
		out = append(out, ref)
	}
	return out, nil
}

// snapshot grava a árvore git do worktree atual usando um índice temporário.
func (s *WorktreeSession) snapshot() (string, error) {
	tmp, err := os.MkdirTemp("", "makercycle-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	for _, args := range [][]string{{"read-tree", "HEAD"}, {"add", "-A"}} {
		if _, err := worktreeGit(s.Path, env, nil, args...); err != nil {
			return "", err
		}
	}
	return worktreeGitLine(s.Path, env, "write-tree")
}

func (s *WorktreeSession) prepare(refs []string, fresh bool) ([]string, error) {
	if fresh {
		if err := s.seed(); err != nil {
			return nil, err
		}
	}
	if err := s.makeDirs(); err != nil {
		return nil, err
	}
	if err := s.syncMaps(); err != nil {
		return nil, err
	}
	refs, err := s.adoptReferences(refs)
	if err != nil {
		return nil, err
	}
	if fresh {
		if s.BaseTree, err = s.snapshot(); err != nil {
			return nil, err
		}
	}
	return refs, nil
}

// makeDirs cria as pastas que o ciclo espera encontrar no worktree.
func (s *WorktreeSession) makeDirs() error {
	for _, sub := range []string{".makercycle/agents", ".makercycle/config", ".makercycle/state", ".makercycle/telemetry", filepath.Join(s.docsDir, "demands")} {
		if err := os.MkdirAll(filepath.Join(s.WorkDir, sub), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func (s *WorktreeSession) chdir(dir string) error {
	if err := os.Chdir(dir); err != nil {
		return err
	}
	return os.Setenv("PWD", dir)
}

// Enter cria (ou reaproveita, na retomada) o worktree e muda o diretório do processo para ele.
func (s *WorktreeSession) Enter(demandFile string, refs []string) ([]string, error) {
	if s == nil {
		return refs, nil
	}
	s.demandFile = demandFile
	fresh := s.BaseTree == ""
	if fresh {
		if err := s.add(); err != nil {
			return nil, err
		}
	}
	out, err := s.prepare(refs, fresh)
	if err == nil {
		if runlog.Current != nil && !filepath.IsAbs(runlog.Current.Path) {
			runlog.Current.Path = filepath.ToSlash(filepath.Join(s.MainDir, runlog.Current.Path))
		}
		err = s.chdir(s.WorkDir)
	}
	if err != nil {
		if fresh {
			s.BaseTree = ""
			if rmErr := s.remove(); rmErr != nil {
				err = errors.Join(err, rmErr)
			}
		}
		return nil, err
	}
	return out, nil
}

// add cria o worktree destacado no commit base.
func (s *WorktreeSession) add() error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	commit := s.cfg.Commit
	if commit == "" {
		commit = "HEAD"
	}
	_, err := worktreeGit(s.TopLevel, nil, nil, "worktree", "add", "--detach", s.Path, commit)
	return err
}

// MainPath devolve p no repositório principal.
func (s *WorktreeSession) MainPath(p string) string {
	if s == nil || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(s.MainDir, p)
}

func (s *WorktreeSession) SetOutcome(o worktreeOutcome) {
	if s != nil {
		s.outcome = o
	}
}

func (s *WorktreeSession) say(out io.Writer, tag, format string, args ...any) {
	msg := tag + " " + fmt.Sprintf(format, args...)
	fmt.Fprintln(out, msg)
	runlog.LogEvent("%s", msg)
}

// preserve copia o estado e a demanda do worktree para a main. O INDEX.md não é copiado, porque
// outra execução pode ter acrescentado linhas: só a linha desta demanda é atualizada.
func (s *WorktreeSession) preserve() error {
	skip := map[string]bool{ResumeEnvPath: true, ProgressPath: true, WorktreePatchPath: true}
	if err := copyTree(s.WorkDir, s.MainDir, ".makercycle/state", skip); err != nil {
		return err
	}
	if s.demandFile == "" {
		return nil
	}
	rel := filepath.FromSlash(s.demandFile)
	src, dst := filepath.Join(s.WorkDir, rel), s.MainPath(rel)
	if !projectsetup.IsFile(src) {
		return nil
	}
	if err := copyRegularFile(src, dst); err != nil {
		return err
	}
	content, err := core.ReadFile(dst)
	if err != nil {
		return err
	}
	if _, rest, ok := strings.Cut(content, "- **Status:** `"); ok {
		if status, _, ok := strings.Cut(rest, "`"); ok && status != "IN_PROGRESS" {
			UpdateIndexStatus(dst, status)
		}
	}
	return nil
}

// patch gera a diferença entre o ponto de partida e o estado atual, sem os artefatos da execução.
func (s *WorktreeSession) patch() ([]byte, error) {
	final, err := s.snapshot()
	if err != nil {
		return nil, err
	}
	args := []string{"diff-tree", "-r", "-p", "--binary", "--full-index", "--no-renames", "--no-ext-diff", "--no-textconv",
		s.BaseTree, final, "--", "."}
	docs := filepath.ToSlash(s.docsDir)
	for _, p := range []string{".makercycle/state", ".makercycle/telemetry", path.Join(docs, "demands"), path.Join(docs, "logs")} {
		args = append(args, ":(exclude,literal)"+s.prefix+p)
	}
	return worktreeGit(s.Path, nil, nil, args...)
}

func (s *WorktreeSession) savePatch(out io.Writer, patch []byte) error {
	dst := s.MainPath(WorktreePatchPath)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := core.WriteFileAtomic(dst, patch, 0o644); err != nil {
		return err
	}
	s.say(out, "[WORKTREE]", "Alterações salvas em %s. Para aplicar: git -C %q apply %q", dst, s.TopLevel, dst)
	return nil
}

func (s *WorktreeSession) remove() error {
	_, err := worktreeGit(s.TopLevel, nil, nil, "worktree", "remove", "--force", s.Path)
	return err
}

// deliver aplica a tabela de desfechos e informa se o worktree pode ser removido.
func (s *WorktreeSession) deliver(out io.Writer) bool {
	if err := os.Remove(s.MainPath(WorktreePatchPath)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.say(out, "[AVISO]", "Não foi possível remover o patch anterior: %v", err)
	}
	patch, err := s.patch()
	if err != nil {
		s.say(out, "[AVISO]", "Não foi possível gerar o patch: %v. Worktree mantido em %s", err, s.Path)
		return false
	}
	approved := s.outcome == WorktreeApproved
	if len(patch) > 0 {
		if approved && s.cfg.ApplyOnApprove {
			_, err := worktreeGit(s.TopLevel, nil, patch, "apply", "--binary", "--whitespace=nowarn", "-")
			if err == nil {
				s.say(out, "[WORKTREE]", "Entrega aplicada em %s, sem commit.", s.TopLevel)
				return true
			}
			s.say(out, "[AVISO]", "O patch não pôde ser aplicado e nada foi alterado: %v. Worktree mantido em %s", err, s.Path)
		}
		if err := s.savePatch(out, patch); err != nil {
			s.say(out, "[AVISO]", "Não foi possível salvar o patch: %v. Worktree mantido em %s", err, s.Path)
			return false
		}
		if approved {
			s.say(out, "[WORKTREE]", "Worktree mantido para revisão em %s", s.Path)
			return false
		}
	}
	if !approved && s.cfg.KeepOnFailure {
		s.say(out, "[WORKTREE]", "Worktree mantido em %s", s.Path)
		return false
	}
	return true
}

// Close volta para a main, preserva os artefatos e entrega ou descarta o worktree.
func (s *WorktreeSession) Close(out io.Writer) {
	if s == nil || s.closed {
		return
	}
	s.closed = true
	if err := s.chdir(s.MainDir); err != nil {
		s.say(out, "[AVISO]", "Não foi possível voltar para %s: %v. Worktree mantido em %s", s.MainDir, err, s.Path)
		return
	}
	if err := s.preserve(); err != nil {
		s.say(out, "[AVISO]", "Não foi possível copiar os artefatos: %v. Worktree mantido em %s", err, s.Path)
		return
	}
	if s.outcome == WorktreePaused {
		s.say(out, "[WORKTREE]", "Execução pausada; worktree mantido em %s", s.Path)
		return
	}
	if s.deliver(out) {
		if err := s.remove(); err != nil {
			s.say(out, "[AVISO]", "Não foi possível remover o worktree %s: %v", s.Path, err)
		} else {
			s.say(out, "[WORKTREE]", "Worktree removido: %s", s.Path)
			s.clearOwnResume()
			return
		}
	}
	if s.outcome == WorktreeApproved {
		s.clearOwnResume()
	}
}
