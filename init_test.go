package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// init.go — Task 3: primitivas de provisionamento do -init
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: IP-*)
// ---------------------------------------------------------------------------

func agentsMapFS() fstest.MapFS {
	return fstest.MapFS{
		".makercycle/agents/00_SCOUT.md":   {Data: []byte("# scout\n")},
		".makercycle/agents/01_PLANNER.md": {Data: []byte("# planner\n")},
		".makercycle/agents/README.txt":    {Data: []byte("ignorar\n")},
		".makercycle/agents/sub/x.md":      {Data: []byte("ignorar subpasta\n")},
	}
}

func listDirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("lendo %s: %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func actionsByBase(res []projectsetup.InitFileResult) map[string]string {
	m := map[string]string{}
	for _, r := range res {
		m[filepath.Base(r.Path)] = r.Action
	}
	return m
}

// IP-H1: extrai apenas os *.md do nível superior de .makercycle/agents.
func TestExtractEmbeddedAgentsWritesOnlyTopLevelMarkdown(t *testing.T) {
	dest := filepath.Join(t.TempDir(), ".makercycle", "agents")
	res, err := projectsetup.ExtractEmbeddedAgents(agentsMapFS(), dest, false)
	if err != nil {
		t.Fatalf("extractEmbeddedAgents: %v", err)
	}
	if got, want := listDirNames(t, dest), []string{"00_SCOUT.md", "01_PLANNER.md"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("arquivos extraídos = %v; want %v", got, want)
	}
	if got := testutil.ReadString(t, filepath.Join(dest, "01_PLANNER.md")); got != "# planner\n" {
		t.Errorf("conteúdo = %q; want %q", got, "# planner\n")
	}
	acts := actionsByBase(res)
	if len(res) != 2 || acts["00_SCOUT.md"] != projectsetup.InitActionCreated || acts["01_PLANNER.md"] != projectsetup.InitActionCreated {
		t.Errorf("resultados = %+v; want 2 itens %q", res, projectsetup.InitActionCreated)
	}
	if res[0].Path != filepath.Join(dest, "00_SCOUT.md") {
		t.Errorf("Path = %q; want %q (ordem alfabética, caminho de destino)", res[0].Path, filepath.Join(dest, "00_SCOUT.md"))
	}
}

// IP-E1: sem force, arquivos existentes não são sobrescritos.
func TestExtractEmbeddedAgentsKeepsExistingWithoutForce(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "agents")
	testutil.WriteFiles(t, dest, map[string]string{"00_SCOUT.md": "personalizado\n"})
	res, err := projectsetup.ExtractEmbeddedAgents(agentsMapFS(), dest, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.ReadString(t, filepath.Join(dest, "00_SCOUT.md")); got != "personalizado\n" {
		t.Errorf("arquivo existente alterado: %q", got)
	}
	acts := actionsByBase(res)
	if acts["00_SCOUT.md"] != projectsetup.InitActionKept || acts["01_PLANNER.md"] != projectsetup.InitActionCreated {
		t.Errorf("ações = %v; want 00_SCOUT=%q, 01_PLANNER=%q", acts, projectsetup.InitActionKept, projectsetup.InitActionCreated)
	}
}

// IP-E2: com force, arquivos existentes são sobrescritos pelo template.
func TestExtractEmbeddedAgentsOverwritesWithForce(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "agents")
	testutil.WriteFiles(t, dest, map[string]string{"00_SCOUT.md": "personalizado\n"})
	res, err := projectsetup.ExtractEmbeddedAgents(agentsMapFS(), dest, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.ReadString(t, filepath.Join(dest, "00_SCOUT.md")); got != "# scout\n" {
		t.Errorf("conteúdo = %q; want template", got)
	}
	if acts := actionsByBase(res); acts["00_SCOUT.md"] != projectsetup.InitActionOverwritten {
		t.Errorf("ação = %q; want %q", acts["00_SCOUT.md"], projectsetup.InitActionOverwritten)
	}
}

// IP-X2: destino bloqueado por um arquivo gera erro.
func TestExtractEmbeddedAgentsDestIsFileErrors(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"agents": "sou um arquivo"})
	if _, err := projectsetup.ExtractEmbeddedAgents(agentsMapFS(), filepath.Join(root, "agents"), false); err == nil {
		t.Fatal("esperava erro quando o destino é um arquivo")
	}
}

// IP-E6: -save-global sobrescreve um global existente (ação explícita do usuário).
func TestSaveGlobalModelsEnvOverwritesGlobal(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteFiles(t, dir, map[string]string{
		"proj/models.env":   "MC_NOVO=1\n",
		"global/models.env": "MC_VELHO=1\n",
	})
	global := filepath.Join(dir, "global", "models.env")
	if err := projectsetup.SaveGlobalModelsEnv(filepath.Join(dir, "proj", "models.env"), global); err != nil {
		t.Fatal(err)
	}
	if got := testutil.ReadString(t, global); got != "MC_NOVO=1\n" {
		t.Errorf("global = %q; want %q", got, "MC_NOVO=1\n")
	}
	if names := listDirNames(t, filepath.Join(dir, "global")); len(names) != 1 {
		t.Errorf("sobraram temporários na pasta global: %v", names)
	}
}

// IP-H9: writeFileAtomic grava com a permissão pedida e não deixa temporários.
func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := core.WriteFileAtomic(path, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileAtomic(path, []byte("v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := testutil.ReadString(t, path); got != "v2" {
		t.Errorf("conteúdo = %q; want v2", got)
	}
	if names := listDirNames(t, dir); len(names) != 1 {
		t.Errorf("arquivos na pasta = %v; want só a.txt", names)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(path)
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("permissão = %o; want 600", fi.Mode().Perm())
		}
	}
}
