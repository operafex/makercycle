package main

// Isolamento da execução em um Git worktree: o ciclo roda num checkout destacado do HEAD e o
// repositório principal só recebe log, demanda, telemetria, estado e, se pedido, a entrega aprovada.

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
)

const (
	worktreePatchPath = ".makercycle/state/WORKTREE.patch"
	exitInterrupted   = 130
)

type worktreeConfig struct { // comparável com ==
	Enabled, KeepOnFailure, ApplyOnApprove bool
	Dir                                    string // valor cru de -worktree-dir, sem espaços nas pontas
}

type worktreeOutcome int

const (
	worktreeFailed worktreeOutcome = iota // valor zero: toda saída não marcada é falha
	worktreePaused
	worktreeApproved
)

type worktreeSession struct {
	TopLevel string // raiz do repositório principal
	MainDir  string // diretório de onde o makercycle foi chamado
	Path     string // raiz do worktree
	WorkDir  string // Path + subpasta de MainDir dentro do repositório
	BaseTree string // árvore git do ponto de partida

	cfg        worktreeConfig
	docsDir    string
	demandFile string
	prefix     string // subpasta de MainDir relativa à raiz, com "/" no fim (ou vazia)
	outcome    worktreeOutcome
	closed     bool
}

var activeWorktree *worktreeSession // nil = sem isolamento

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
func newWorktreeSession(cfg worktreeConfig, mainDir, docsDir string) (*worktreeSession, error) {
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
	return &worktreeSession{
		TopLevel: filepath.FromSlash(top), MainDir: mainDir, prefix: prefix,
		cfg: cfg, docsDir: filepath.Clean(docsDir),
	}, nil
}

// resolveExistingSymlinks resolve os symlinks do ancestral existente mais próximo de p.
func resolveExistingSymlinks(p string) string {
	rest := ""
	for cur := p; ; cur = filepath.Dir(cur) {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(real, rest)
		}
		if filepath.Dir(cur) == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
	}
}

func planWorktree(cfg worktreeConfig, mainDir, home, docsDir, runID string) (*worktreeSession, error) {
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
	if isPathInside(resolveExistingSymlinks(dir), resolveExistingSymlinks(s.TopLevel)) {
		return nil, fmt.Errorf("a pasta dos worktrees deve ficar fora do repositório: %s", dir)
	}
	s.Path = filepath.Join(dir, sanitizeRepoName(filepath.Base(s.TopLevel))+"-"+runID)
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
	return writeFileAtomic(dst, data, info.Mode().Perm())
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

func (s *worktreeSession) seed() error {
	docs := filepath.ToSlash(s.docsDir)
	skip := map[string]bool{
		".makercycle/config/secrets.env": true, // as chaves já estão no ambiente do processo
		".makercycle/telemetry":          true,
		resumeEnvPath:                    true,
		progressPath:                     true,
		worktreePatchPath:                true,
		path.Join(docs, "logs"):          true,
	}
	for _, root := range []string{".makercycle", s.docsDir} {
		if err := copyTree(s.MainDir, s.WorkDir, root, skip); err != nil {
			return fmt.Errorf("copiando %s para o worktree: %w", root, err)
		}
	}
	return nil
}

// syncMaps deixa os mapas do orquestrador do worktree iguais aos da main.
func (s *worktreeSession) syncMaps() error {
	for _, p := range []string{impactReportPath, impactTargetsPath, knowledgeImpactPath, recentFailuresPath} {
		src, dst := filepath.Join(s.MainDir, p), filepath.Join(s.WorkDir, p)
		if isFile(src) {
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
func (s *worktreeSession) adoptReferences(refs []string) ([]string, error) {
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
func (s *worktreeSession) snapshot() (string, error) {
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

func (s *worktreeSession) prepare(refs []string, fresh bool) ([]string, error) {
	if fresh {
		if err := s.seed(); err != nil {
			return nil, err
		}
	}
	for _, sub := range []string{".makercycle/agents", ".makercycle/config", ".makercycle/state", ".makercycle/telemetry", filepath.Join(s.docsDir, "demands")} {
		if err := os.MkdirAll(filepath.Join(s.WorkDir, sub), 0o755); err != nil {
			return nil, err
		}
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

func (s *worktreeSession) chdir(dir string) error {
	if err := os.Chdir(dir); err != nil {
		return err
	}
	return os.Setenv("PWD", dir)
}

// Enter cria (ou reaproveita, na retomada) o worktree e muda o diretório do processo para ele.
func (s *worktreeSession) Enter(demandFile string, refs []string) ([]string, error) {
	if s == nil {
		return refs, nil
	}
	s.demandFile = demandFile
	fresh := s.BaseTree == ""
	if fresh {
		if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
			return nil, err
		}
		if _, err := worktreeGit(s.TopLevel, nil, nil, "worktree", "add", "--detach", s.Path, "HEAD"); err != nil {
			return nil, err
		}
	}
	out, err := s.prepare(refs, fresh)
	if err == nil {
		if runLog != nil && !filepath.IsAbs(runLog.Path) {
			runLog.Path = filepath.ToSlash(filepath.Join(s.MainDir, runLog.Path))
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

// MainPath devolve p no repositório principal.
func (s *worktreeSession) MainPath(p string) string {
	if s == nil || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(s.MainDir, p)
}

func (s *worktreeSession) SetOutcome(o worktreeOutcome) {
	if s != nil {
		s.outcome = o
	}
}

func (s *worktreeSession) say(out io.Writer, tag, format string, args ...any) {
	msg := tag + " " + fmt.Sprintf(format, args...)
	fmt.Fprintln(out, msg)
	logEvent("%s", msg)
}

// preserve copia o estado e a demanda do worktree para a main. O INDEX.md não é copiado, porque
// outra execução pode ter acrescentado linhas: só a linha desta demanda é atualizada.
func (s *worktreeSession) preserve() error {
	skip := map[string]bool{resumeEnvPath: true, progressPath: true, worktreePatchPath: true}
	if err := copyTree(s.WorkDir, s.MainDir, ".makercycle/state", skip); err != nil {
		return err
	}
	if s.demandFile == "" {
		return nil
	}
	rel := filepath.FromSlash(s.demandFile)
	src, dst := filepath.Join(s.WorkDir, rel), s.MainPath(rel)
	if !isFile(src) {
		return nil
	}
	if err := copyRegularFile(src, dst); err != nil {
		return err
	}
	content, err := readFile(dst)
	if err != nil {
		return err
	}
	if _, rest, ok := strings.Cut(content, "- **Status:** `"); ok {
		if status, _, ok := strings.Cut(rest, "`"); ok && status != "IN_PROGRESS" {
			updateIndexStatus(dst, status)
		}
	}
	return nil
}

// patch gera a diferença entre o ponto de partida e o estado atual, sem os artefatos da execução.
func (s *worktreeSession) patch() ([]byte, error) {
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

func (s *worktreeSession) savePatch(out io.Writer, patch []byte) error {
	dst := s.MainPath(worktreePatchPath)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(dst, patch, 0o644); err != nil {
		return err
	}
	s.say(out, "[WORKTREE]", "Alterações salvas em %s. Para aplicar: git -C %q apply %q", dst, s.TopLevel, dst)
	return nil
}

func (s *worktreeSession) remove() error {
	_, err := worktreeGit(s.TopLevel, nil, nil, "worktree", "remove", "--force", s.Path)
	return err
}

// deliver aplica a tabela de desfechos e informa se o worktree pode ser removido.
func (s *worktreeSession) deliver(out io.Writer) bool {
	if err := os.Remove(s.MainPath(worktreePatchPath)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.say(out, "[AVISO]", "Não foi possível remover o patch anterior: %v", err)
	}
	patch, err := s.patch()
	if err != nil {
		s.say(out, "[AVISO]", "Não foi possível gerar o patch: %v. Worktree mantido em %s", err, s.Path)
		return false
	}
	approved := s.outcome == worktreeApproved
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
func (s *worktreeSession) Close(out io.Writer) {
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
	if s.outcome == worktreePaused {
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
	if s.outcome == worktreeApproved {
		s.clearOwnResume()
	}
}
