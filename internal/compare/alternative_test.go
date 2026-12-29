package compare

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/cycle/cycletest"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Reaproveitamento do worktree registrado no COMPARE.json: a pasta precisa ter exatamente o nome que PlanWorktree
// daria a ela, <repositório saneado>-<RunID numérico>. Ver TEST_CASES.md: CF-*
// ---------------------------------------------------------------------------

// newNamedRepo cria um repositório com um commit numa pasta chamada name.
func newNamedRepo(t *testing.T, name string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, name)
	testutil.WriteFiles(t, repo, map[string]string{"app.txt": "v1\n"})
	cycletest.Git(t, repo, "init", "-q")
	cycletest.Commit(t, repo)
	return repo
}

// addWorktree cria em repo um worktree com um arquivo não commitado e devolve o caminho e a árvore base.
func addWorktree(t *testing.T, repo, path string) (string, string) {
	t.Helper()
	cycletest.Git(t, repo, "worktree", "add", "-q", "--detach", path)
	testutil.WriteFiles(t, path, map[string]string{"meu.txt": "não commitado\n"})
	return path, cycletest.Git(t, repo, "rev-parse", "HEAD^{tree}")
}

func sessionFor(repo string, a AltState) *session {
	var out bytes.Buffer
	return &session{ctx: context.Background(), redact: func(b []byte) []byte { return b },
		d:  Deps{MainDir: repo, DocsDir: "docs", Home: filepath.Dir(repo), Out: &out, Now: time.Now},
		st: State{CompareID: "c", Dir: "docs/comparisons/c", Config: map[string]string{}, Alternatives: []AltState{a}}}
}

// CF-H1, CF-X1 e CF-X2: só o nome exato é aceito; na recusa, a pasta e o que há nela continuam intactos.
func TestOpenWorktreeRequiresExactName(t *testing.T) {
	cycletest.IsolateGit(t)
	repo := newNamedRepo(t, "meu app") // saneado: meu-app
	for name, tc := range map[string]struct {
		folder string
		runIDs []string
		ok     bool
	}{
		"nome exato":                      {"meu-app-1700", []string{"1700"}, true},
		"nome exato, criado na 1ª de 2":   {"meu-app-1701", []string{"1701", "1702"}, true},
		"outro prefixo":                   {"hotfix-1703", []string{"1703"}, false},
		"prefixo que termina igual":       {"x-meu-app-1704", []string{"1704"}, false},
		"prefixo que começa igual":        {"meu-app-hotfix-1705", []string{"1705"}, false},
		"repositório sem sanear":          {"meu app-1706", []string{"1706"}, false},
		"RunID de outra execução":         {"meu-app-1707", []string{"9999"}, false},
		"RunID com letras":                {"meu-app-hotfix", []string{"hotfix"}, false},
		"RunID com hífen":                 {"meu-app-2-1708", []string{"2-1708"}, false},
		"RunID vazio":                     {"meu-app-", []string{""}, false},
		"RunID com barra":                 {"meu-app-1/1709", []string{"1/1709"}, false},
		"RunID com dígitos fora do ASCII": {"meu-app-１７", []string{"１７"}, false},
		"um RunID inválido na lista":      {"meu-app-1710", []string{"1710", "hotfix"}, false},
		"sem RunID":                       {"meu-app-1711", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			path, base := addWorktree(t, repo, filepath.Join(t.TempDir(), tc.folder))
			a := AltState{Alternative: Alternative{Label: "B"}, Worktree: path, WorktreeBase: base, RunIDs: tc.runIDs}
			if tc.ok {
				a.Reason = pausedReason // sem a pausa, um worktree próprio é descartado e recriado
			}
			wt, args, err := sessionFor(repo, a).openWorktree(0, "1999")
			if tc.ok {
				if err != nil || wt == nil || wt.Path != path || !strings.Contains(strings.Join(args, " "), "-resume") {
					t.Errorf("o worktree da alternativa deveria ser retomado: %+v, %v, %v", wt, args, err)
				}
			} else if err == nil || !containsAll(err.Error(), "COMPARE.json inválido", path, "não foi criado para a alternativa B") {
				t.Errorf("erro = %v; want recusa citando a pasta", err)
			}
			if _, err := os.Stat(filepath.Join(path, "meu.txt")); err != nil {
				t.Errorf("a pasta foi alterada: %v", err)
			}
		})
	}
}

// CF-X3: worktree de outro repositório, mesmo com nome idêntico ao esperado, falha com erro claro e não é removido.
func TestOpenWorktreeRefusesOtherRepository(t *testing.T) {
	cycletest.IsolateGit(t)
	repo, other := newNamedRepo(t, "app"), newNamedRepo(t, "outro")
	for _, folder := range []string{"outro-1700", "app-1700"} {
		path, base := addWorktree(t, other, filepath.Join(t.TempDir(), folder))
		a := AltState{Alternative: Alternative{Label: "B"}, Worktree: path, WorktreeBase: base, RunIDs: []string{"1700"}}
		if _, _, err := sessionFor(repo, a).openWorktree(0, "1999"); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: erro = %v; want recusa citando a pasta", folder, err)
		}
		if _, err := os.Stat(filepath.Join(path, "meu.txt")); err != nil {
			t.Errorf("%s: a pasta do outro repositório foi alterada: %v", folder, err)
		}
	}
}

// CF-X4: pelo -resume, um COMPARE.json que aponta para um worktree do usuário com o sufixo certo é recusado sem ciclo novo.
func TestResumeRefusesWorktreeWithSameSuffix(t *testing.T) {
	r := newRig(t, false, "")
	r.exit["B"] = exitQuota
	if o := r.start(nil); o.Code != exitQuota || r.ran() != "A,B" {
		t.Fatalf("preparo: %+v, ciclos %q", o, r.ran())
	}
	st := r.state()
	path, base := addWorktree(t, r.repo, filepath.Join(t.TempDir(), "hotfix-"+st.Alternatives[1].RunIDs[0]))
	st.Alternatives[1].Worktree, st.Alternatives[1].WorktreeBase, st.Alternatives[1].Reason = path, base, ""
	if err := SaveState(r.repo, st, func(b []byte) []byte { return b }); err != nil {
		t.Fatal(err)
	}
	_, err := Resume(context.Background(), Input{}, r.deps)
	if err == nil || !strings.Contains(err.Error(), "não foi criado para a alternativa B") || r.ran() != "A,B" {
		t.Errorf("erro = %v, ciclos %q; want recusa sem ciclo novo", err, r.ran())
	}
	if _, err := os.Stat(filepath.Join(path, "meu.txt")); err != nil {
		t.Errorf("o worktree do usuário foi alterado: %v", err)
	}
}
