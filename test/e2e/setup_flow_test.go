package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6 — chaves globais, roteiro do -setup/-init, projeto novo e retomada, pelo binário real (SF-*)
// ---------------------------------------------------------------------------

const (
	sfSecretA = "sk-test-AAAA"
	sfSecretB = "sk-test-BBBB"
	sfEnv     = ".makercycle/config/project.env"
)

// sfNoLeak confere que nenhum valor de chave saiu na tela, nos logs ou na telemetria do projeto.
func sfNoLeak(t *testing.T, proj, out string) {
	t.Helper()
	text := out
	for _, dir := range []string{"docs", ".makercycle/telemetry", ".makercycle/state"} {
		_ = filepath.WalkDir(filepath.Join(proj, dir), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				text += string(b)
			}
			return nil
		})
	}
	for _, s := range []string{sfSecretA, sfSecretB} {
		if strings.Contains(text, s) {
			t.Errorf("o valor %s vazou", s)
		}
	}
}

// sfInitHarness prepara o -init num projeto do harness: a home fornece um models.env sem skills e com agentes
// falsos, para o código de saída refletir só o roteiro. O diretório do projeto começa vazio e sem git.
func sfInitHarness(t *testing.T) *cycleHarness {
	t.Helper()
	h := newCycleHarness(t)
	entries, err := os.ReadDir(h.Proj)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(h.Proj, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
	testutil.WriteFiles(t, h.Home, map[string]string{".makercycle/config/models.env": strings.Join(h.mEnv, "\n") + "\n"})
	h.setup = true // não grava project.env nem models.env: quem provisiona é o -init
	return h
}

func sfGit(t *testing.T, h *cycleHarness, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", h.Proj}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// SF-H1 (critérios 1, 2, 3): -save-global-keys cria, mescla e, com -force, sobrescreve, sem mostrar valores.
func TestE2ESaveGlobalKeys(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	proj, home := t.TempDir(), t.TempDir()
	testutil.WriteFiles(t, proj, map[string]string{".makercycle/config/secrets.env": "ANTHROPIC_API_KEY=" + sfSecretA + "\nOPENAI_API_KEY=" + sfSecretB + "\n"})
	global := filepath.Join(home, ".makercycle/config/secrets.env")

	r := runE2E(t, bin, proj, home, "", "-save-global-keys")
	if r.Code != 0 || !strings.Contains(r.Out, "adicionadas: ANTHROPIC_API_KEY, OPENAI_API_KEY") {
		t.Fatalf("código %d\n%s", r.Code, r.Out)
	}
	if fi, err := os.Stat(global); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("arquivo global: %v %v", fi, err)
	}
	if fi, err := os.Stat(filepath.Dir(global)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("pasta global: %v %v", fi, err)
	}
	sfNoLeak(t, proj, r.Out)

	testutil.WriteFiles(t, home, map[string]string{".makercycle/config/secrets.env": "OPENAI_API_KEY=a\n"})
	r = runE2E(t, bin, proj, home, "", "-save-global-keys")
	env := projectsetup.ParseEnvContent(testutil.ReadString(t, global))
	if r.Code != 0 || env["OPENAI_API_KEY"] != "a" || env["ANTHROPIC_API_KEY"] != sfSecretA || !strings.Contains(r.Out, "conflito (home preservada): OPENAI_API_KEY") {
		t.Errorf("mescla: código %d env=%v\n%s", r.Code, env, r.Out)
	}
	r = runE2E(t, bin, proj, home, "", "-save-global-keys", "-force")
	if env = projectsetup.ParseEnvContent(testutil.ReadString(t, global)); r.Code != 0 || env["OPENAI_API_KEY"] != sfSecretB {
		t.Errorf("-force: código %d\n%s", r.Code, r.Out)
	}
	sfNoLeak(t, proj, r.Out)
}

// SF-X1 (critérios 4, 5): sem chaves, com HOME vazio ou com destino em link simbólico, sai com 1 e não grava nada.
func TestE2ESaveGlobalKeysFailures(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	keys := map[string]string{".makercycle/config/secrets.env": "OPENAI_API_KEY=" + sfSecretB + "\n"}

	proj, home := t.TempDir(), t.TempDir()
	testutil.WriteFiles(t, proj, map[string]string{".makercycle/config/secrets.env": "# vazio\nOUTRA=1\n"})
	r := runE2E(t, bin, proj, home, "", "-save-global-keys")
	if r.Code != 1 || !strings.Contains(r.Out, ".makercycle/config/secrets.env") || projectsetup.IsFile(filepath.Join(home, ".makercycle/config/secrets.env")) {
		t.Errorf("sem chaves: código %d\n%s", r.Code, r.Out)
	}

	proj = t.TempDir()
	testutil.WriteFiles(t, proj, keys)
	r = runE2E(t, bin, proj, "", "", "-save-global-keys")
	if r.Code != 1 || strings.Contains(r.Out, "flag provided but not defined") || strings.Contains(r.Out, sfSecretB) {
		t.Errorf("HOME vazio: código %d\n%s", r.Code, r.Out)
	}

	home = t.TempDir()
	testutil.WriteFiles(t, home, map[string]string{"alvo": "intacto\n", ".makercycle/config/x": ""})
	if err := os.Symlink(filepath.Join(home, "alvo"), filepath.Join(home, ".makercycle/config/secrets.env")); err != nil {
		t.Fatal(err)
	}
	r = runE2E(t, bin, proj, home, "", "-save-global-keys", "-force")
	if r.Code != 1 || testutil.ReadString(t, filepath.Join(home, "alvo")) != "intacto\n" || !strings.Contains(r.Out, "link simbólico") || strings.Contains(r.Out, sfSecretB) {
		t.Errorf("link simbólico: código %d\n%s", r.Code, r.Out)
	}
}

// SF-H2 (critério 7): -save-global continua igual e dá a dica com os nomes, sem copiar as chaves.
func TestE2ESaveGlobalHintsAboutKeys(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	proj, home := t.TempDir(), t.TempDir()
	testutil.WriteFiles(t, proj, map[string]string{".makercycle/config/models.env": "MC_X=1\n", ".makercycle/config/secrets.env": "OPENAI_API_KEY=" + sfSecretB + "\n"})
	r := runE2E(t, bin, proj, home, "", "-save-global")
	if r.Code != 0 || !strings.Contains(r.Out, "[DICA] As chaves OPENAI_API_KEY não foram copiadas") || projectsetup.IsFile(filepath.Join(home, ".makercycle/config/secrets.env")) {
		t.Errorf("código %d\n%s", r.Code, r.Out)
	}
	sfNoLeak(t, proj, r.Out)
}

// SF-X2 (critério 32): valor inválido ou uso fora do -setup/-init sai com 1, mostra a lista e não grava nada.
func TestE2ESetupFlagUsageErrors(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	for _, tc := range []struct {
		want string
		args []string
	}{
		{"go, node-api, node-front, python, rust", []string{"-init", "-yes", "-stack", "cobol"}},
		{"postgres, sqlite, mysql, mongodb, none", []string{"-setup", "-yes", "-db", "oracle"}},
		{"-setup ou -init", []string{"-task", "x", "-stack", "go"}},
		{"postgres, sqlite, mysql, mongodb, none", []string{"-db", "sqlite"}},
		{"-setup ou -init", []string{"-task", "x", "-yes"}},
	} {
		proj := t.TempDir()
		r := runE2E(t, bin, proj, t.TempDir(), "", tc.args...)
		if r.Code != 1 || !strings.Contains(r.Out, tc.want) {
			t.Errorf("%v: código %d\n%s", tc.args, r.Code, r.Out)
		}
		if entries, _ := os.ReadDir(proj); len(entries) != 0 {
			t.Errorf("%v gravou %v", tc.args, entries)
		}
	}
}

// SF-H3 (critério 31): -init -yes -stack go -db sqlite num diretório vazio, com stdin fechado, sai com 0 e deixa tudo pronto.
func TestCycleInitYesGreenfield(t *testing.T) {
	h := sfInitHarness(t)
	h.WriteFile("notas.txt", "do usuário\n")
	r := h.Run("-init", "-yes", "-stack", "go", "-db", "sqlite")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	env := projectsetup.ParseEnvContent(h.ReadFile(sfEnv))
	if env["MC_STACK_NAME"] != "Go" || env["MC_DATABASE"] != "sqlite" {
		t.Errorf("project.env = %v", env)
	}
	files := strings.Fields(sfGit(t, h, "ls-tree", "-r", "--name-only", "HEAD"))
	sort.Strings(files)
	// [REGRESSÃO JUSTIFICADA] PRD 7 (R4.1, R7.3): o primeiro commit leva também o .gitkeep de comparisons/.
	if got := strings.Join(files, " "); got != ".gitignore "+sfEnv+" docs/comparisons/.gitkeep docs/demands/.gitkeep docs/logs/.gitkeep docs/references/.gitkeep" {
		t.Errorf("primeiro commit = %s", got)
	}
	if !strings.Contains(h.ReadFile("docs/PROJECT_CONTEXT.md"), "<!-- makercycle:context=inicial -->") {
		t.Error("contexto inicial ausente")
	}
	if len(h.Calls()) != 0 {
		t.Errorf("nenhum agente pode rodar em projeto novo: %v", h.Roles())
	}
	indexAll(t, r.Out, "[1/5] Stack", "[2/5] Banco de dados", "[3/5] Git e execução", "[4/5] Chaves globais", "[5/5] Resumo",
		`makercycle -task "Criar a estrutura inicial em Go com SQLite: um exemplo funcional e um teste de fumaça"`)
}

// SF-H4 (critério 27): -init interativo em diretório vazio pergunta só stack, banco e git.
func TestCycleInitInteractiveGreenfield(t *testing.T) {
	h := sfInitHarness(t)
	r := h.RunWithStdin("1\n2\n\n", "-init")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if strings.Contains(r.Out, "Aceitar? [S/n/e]") || strings.Contains(r.Out, "[GRAFOS]") || len(h.Calls()) != 0 {
		t.Errorf("agentes=%v\n%s", h.Roles(), r.Out)
	}
	if !strings.Contains(r.Out, "[EXECUÇÃO] Projeto novo:") || sfGit(t, h, "rev-list", "--count", "HEAD") != "1" {
		t.Errorf("saída:\n%s", r.Out)
	}
}

// SF-H5 (critérios 21, 25): -init em projeto Go pequeno: `zzz` não derruba; com -yes e stdin fechado não bloqueia nem cria a home.
// [REGRESSÃO JUSTIFICADA] EO-X1: em `zzz`, três respostas inválidas na proposta valem como `n` e nada dela é gravado.
func TestCycleInitSmallProject(t *testing.T) {
	for name, tc := range map[string]struct {
		stdin string
		args  []string
		saved bool // opções de execução gravadas
	}{"yes": {"", []string{"-init", "-yes"}, true}, "zzz": {strings.Repeat("zzz\n", 12), []string{"-init"}, false}} {
		t.Run(name, func(t *testing.T) {
			h := sfInitHarness(t)
			h.WriteFile("go.mod", "module demo\n\ngo 1.22\n")
			h.WriteFile("main.go", "package main\n\nfunc main() {}\n")
			h.WriteFile(".makercycle/config/secrets.env", "OPENAI_API_KEY="+sfSecretB+"\n")
			h.Hook("scout", `mkdir -p docs && printf '# contexto\n' > docs/PROJECT_CONTEXT.md`)
			r := h.RunWithStdin(tc.stdin, tc.args...)
			if r.Code != 0 {
				t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
			}
			env := projectsetup.ParseEnvContent(h.ReadFile(sfEnv))
			if env["MC_STACK_NAME"] != "Go" || env["MC_DATABASE"] == "" {
				t.Errorf("project.env = %v", env)
			}
			for _, k := range []string{"MC_ISOLATE_WORKTREE", "MC_GRAPH_ENABLED"} {
				if v, ok := env[k]; ok != tc.saved || tc.saved && v != "false" {
					t.Errorf("%s = %q (gravada=%v); want gravada=%v, com \"false\"", k, v, ok, tc.saved)
				}
			}
			if got := strings.Contains(r.Out, "[AVISO] Sem resposta válida: nada foi gravado nem instalado"); got == tc.saved {
				t.Errorf("aviso de proposta recusada = %v; want %v\n%s", got, !tc.saved, r.Out)
			}
			if projectsetup.IsFile(filepath.Join(h.Home, ".makercycle/config/secrets.env")) {
				t.Error("as chaves não podem ir para a home sem um `s` explícito")
			}
			if joinRoles(h.Roles()) != "scout" {
				t.Errorf("com código, o SCAN roda depois do roteiro: %v", h.Roles())
			}
			sfNoLeak(t, h.Proj, r.Out)
		})
	}
}

// SF-H6 (critério 29): -setup em projeto novo não chama o SCOUT e não exige chave de API.
func TestCycleSetupGreenfieldNeedsNoAPIKey(t *testing.T) {
	h := newCycleHarness(t)
	h.Setenv("ANTHROPIC_API_KEY", "")
	r := h.Run("-setup", "-yes")
	if r.Code != 0 || len(h.Calls()) != 0 {
		t.Fatalf("código = %d agentes=%v\n%s", r.Code, h.Roles(), r.Out)
	}
	if !strings.Contains(h.ReadFile("docs/PROJECT_CONTEXT.md"), "makercycle:context=inicial") {
		t.Error("contexto inicial ausente")
	}
}

// SF-H7 (critérios 15, 24): flags de execução são gravadas; a segunda execução com stdin vazio não muda o project.env.
func TestCycleSetupFlagsAndRerun(t *testing.T) {
	h := newCycleHarness(t)
	h.WriteFile("main.go", "package main\n")
	h.Hook("scout", `mkdir -p docs && printf '# contexto\n' > docs/PROJECT_CONTEXT.md`)
	r := h.Run("-setup", "-yes", "-worktree", "-graph=false")
	if r.Code != 0 || !strings.Contains(r.Out, "(definida por flag)") {
		t.Fatalf("código = %d\n%s", r.Code, r.Out)
	}
	before := h.ReadFile(sfEnv)
	if env := projectsetup.ParseEnvContent(before); env["MC_ISOLATE_WORKTREE"] != "true" || env["MC_GRAPH_ENABLED"] != "false" {
		t.Errorf("project.env = %v", env)
	}
	r = h.Run("-setup")
	if r.Code != 0 || h.ReadFile(sfEnv) != before || strings.Contains(r.Out, "Qual banco de dados o projeto deve usar?") {
		t.Errorf("segunda execução: código %d\n%s\nproject.env:\n%s", r.Code, r.Out, h.ReadFile(sfEnv))
	}
	if len(h.CallsOf("scout")) != 2 {
		t.Errorf("com código o SCOUT roda nas duas: %v", h.Roles())
	}
}

// SF-H8 (critério 17): cota esgotada com -graph/-knowledge-graph; -resume sem as flags mantém os grafos ligados,
// uma flag explícita na retomada vence, e nada disso é gravado no project.env.
func TestCycleResumeKeepsGraphFlags(t *testing.T) {
	// A cota falha em toda chamada (inclusive a que extrai alvos para os grafos) até o teste liberar a retomada.
	quota := `if [ ! -f "$FAKE_STATE/cota_ok" ]; then echo '429 too many requests'; exit 1; fi
` + cgPlannerSnapshot
	for name, tc := range map[string]struct {
		task, resume  []string
		impact, knows bool
	}{
		"herda os dois":        {[]string{"-graph", "-knowledge-graph"}, nil, true, true},
		"flag explícita vence": {[]string{"-graph", "-knowledge-graph"}, []string{"-graph=false"}, false, true},
		"sem grafos":           {nil, nil, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := cgNewHarness(t)
			cgWithCodeGraph(t, h)
			cgWithKnowledgeGraph(t, h)
			h.Hook("planner", quota)
			r := h.Run(append([]string{"-task", "alterar pkg/a.go"}, tc.task...)...)
			if r.Code != cycle.ExitQuota {
				t.Fatalf("código = %d; want %d; agentes=%v\n%s", r.Code, cycle.ExitQuota, h.Roles(), r.Out)
			}
			// Os mapas da primeira rodada são apagados: só a retomada pode recriá-los.
			for _, f := range []string{"IMPACT.md", "KNOWLEDGE_IMPACT.md"} {
				_ = os.Remove(filepath.Join(h.Proj, ".makercycle/state", f))
			}
			testutil.WriteFiles(t, h.Fake, map[string]string{"cota_ok": ""})
			before := h.ReadFile(sfEnv)
			cgRequireOK(t, h.Run(append([]string{"-resume"}, tc.resume...)...))
			for f, want := range map[string]bool{"IMPACT": tc.impact, "KNOWLEDGE_IMPACT": tc.knows} {
				if got := projectsetup.IsFile(filepath.Join(h.Fake, f+".at_planner.md")); got != want {
					t.Errorf("%s.md na retomada = %v; want %v", f, got, want)
				}
			}
			if h.ReadFile(sfEnv) != before {
				t.Error("uma tarefa não grava opções no project.env")
			}
		})
	}
}

// SF-E1 (critério 30): sem terminal, o -task não imprime dica nem cria o marcador.
func TestCycleTaskHintsNeedTerminal(t *testing.T) {
	h := newCycleHarness(t)
	big := strings.Repeat("x\n", 1001)
	for _, f := range []string{"a.go", "b.go", "c.go"} {
		h.WriteFile(f, big)
	}
	r := h.Run("-task", "demo sem dica")
	if r.Code != 0 || strings.Contains(r.Out, "[DICA]") || projectsetup.IsFile(filepath.Join(h.Proj, ".makercycle/state/HINTS")) {
		t.Errorf("código %d\n%s", r.Code, r.Out)
	}
}
