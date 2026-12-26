package setupflow

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// GS-H1: texto exato da pergunta e links oficiais.
func TestGraphSetupConstants(t *testing.T) {
	if want := "[GRAFOS] Deseja habilitar CodeGraph (código/SQL) e Graphify (documentação e histórico)? (Recomendado) [S/n]: "; GraphSetupPrompt != want {
		t.Errorf("graphSetupPrompt = %q, want %q", GraphSetupPrompt, want)
	}
	if CodeGraphManualURL != "https://github.com/colbymchenry/codegraph" {
		t.Errorf("codeGraphManualURL = %q", CodeGraphManualURL)
	}
	if GraphifyManualURL != "https://github.com/Graphify-Labs/graphify" {
		t.Errorf("graphifyManualURL = %q", GraphifyManualURL)
	}
}

// GS-H3: as dependências padrão existem (produção usa exec.LookPath / exec.Command).
func TestDefaultGraphInstallerDepsAreWired(t *testing.T) {
	d := defaultGraphInstallerDeps()
	if d.LookPath == nil || d.Run == nil {
		t.Fatalf("defaultGraphInstallerDeps deve preencher LookPath e Run: %+v", d)
	}
	if SetupGraphDeps.LookPath == nil || SetupGraphDeps.Run == nil {
		t.Fatalf("setupGraphDeps deve nascer com as dependências padrão")
	}
}

func TestAskGraphSetupAnswers(t *testing.T) {
	cases := []struct {
		name, input      string
		accept, answered bool
	}{
		{"enter aceita", "\n", true, true},
		{"S aceita", "S\n", true, true},
		{"s aceita", "s\n", true, true},
		{"sim aceita", "sim\n", true, true},
		{"espaços + S", "  S  \n", true, true},
		{"n recusa", "n\n", false, true},
		{"N recusa", "N\n", false, true},
		{"nao recusa", "nao\n", false, true},
		{"EOF sem texto", "", false, false},
		{"resposta inválida", "talvez\n", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf strings.Builder
			accept, answered := askGraphSetup(bufio.NewReader(strings.NewReader(tc.input)), &buf, time.Second)
			if accept != tc.accept || answered != tc.answered {
				t.Errorf("askGraphSetup(%q) = (%v, %v), want (%v, %v)", tc.input, accept, answered, tc.accept, tc.answered)
			}
			if !strings.Contains(buf.String(), GraphSetupPrompt) {
				t.Errorf("a pergunta deve ser exibida, saída: %q", buf.String())
			}
		})
	}
}

// GS-E1: terminal sem resposta — timeout devolve (false, false) sem bloquear.
func TestAskGraphSetupTimeoutDoesNotBlock(t *testing.T) {
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close(); _ = r.Close() })
	start := time.Now()
	accept, answered := askGraphSetup(bufio.NewReader(r), io.Discard, 50*time.Millisecond)
	if accept || answered {
		t.Errorf("timeout deve devolver (false, false), veio (%v, %v)", accept, answered)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("askGraphSetup bloqueou além do timeout")
	}
}

// ---------------------------------------------------------------------------
// Setup guiado de grafos (CodeGraph + Graphify) no -setup.
// Referência: docs/references/setup-guided-graphs.md
// Todos os testes usam graphInstallerDeps falsos: nenhum acesso à rede nem ao PATH real.
// ---------------------------------------------------------------------------

// fakeGraphHost simula o PATH e os comandos de instalação/indexação.
type fakeGraphHost struct {
	installed map[string]bool   // binários presentes no PATH
	provides  map[string]string // comando de instalação -> binário que ele coloca no PATH
	fail      map[string]bool   // comandos (texto completo) que devolvem erro
	calls     []string          // comandos executados, na ordem
}

func newFakeGraphHost(installed ...string) *fakeGraphHost {
	f := &fakeGraphHost{installed: map[string]bool{}, provides: map[string]string{}, fail: map[string]bool{}}
	for _, b := range installed {
		f.installed[b] = true
	}
	return f
}

func (f *fakeGraphHost) deps() GraphInstallerDeps {
	return GraphInstallerDeps{
		LookPath: func(file string) (string, error) {
			if f.installed[file] {
				return "/fake/bin/" + file, nil
			}
			return "", exec.ErrNotFound
		},
		Run: func(_ io.Writer, name string, args ...string) error {
			call := strings.Join(append([]string{name}, args...), " ")
			f.calls = append(f.calls, call)
			if f.fail[call] {
				return errors.New("falha simulada: " + call)
			}
			if bin, ok := f.provides[call]; ok {
				f.installed[bin] = true
			}
			return nil
		},
	}
}

func (f *fakeGraphHost) called(call string) bool {
	for _, c := range f.calls {
		if c == call {
			return true
		}
	}
	return false
}

func (f *fakeGraphHost) callIndex(call string) int {
	for i, c := range f.calls {
		if c == call {
			return i
		}
	}
	return -1
}

const (
	cgNpmInstall  = "npm install -g @colbymchenry/codegraph"
	cgIndex       = "codegraph index ."
	gfUvInstall   = "uv tool install graphify"
	gfPipxInstall = "pipx install graphify"
	gfPipInstall  = "pip install --user graphify"
	gfIndex       = "graphify update ."
)

var wantCodeGraphEnv = map[string]string{
	"MC_GRAPH_ENABLED":   "true",
	"MC_GRAPH_BIN":       "codegraph",
	"MC_GRAPH_ARGS":      "impact --json {{TARGET}}",
	"MC_GRAPH_INDEX_CMD": "codegraph index .",
}

var wantGraphifyEnv = map[string]string{
	"MC_KNOWLEDGE_GRAPH_ENABLED":   "true",
	"MC_KNOWLEDGE_GRAPH_BIN":       "makercycle",
	"MC_KNOWLEDGE_GRAPH_ARGS":      "-graphify-adapter {{TARGET}}",
	"MC_KNOWLEDGE_GRAPH_INDEX_CMD": "graphify update .",
}

// runGraphSetupT roda runGuidedGraphSetup em um diretório temporário e devolve resultado, saída e project.env.
func runGraphSetupT(t *testing.T, input, initialEnv string, host *fakeGraphHost) (GraphSetupResult, string, map[string]string, error) {
	t.Helper()
	testutil.ChdirTemp(t)
	if initialEnv != "" {
		testutil.WriteFiles(t, ".", map[string]string{projectsetup.ProjectEnvPath: initialEnv})
	}
	var buf strings.Builder
	res, err := RunGuidedGraphSetup(bufio.NewReader(strings.NewReader(input)), &buf, projectsetup.ProjectEnvPath, host.deps(), time.Second)
	env := map[string]string{}
	if data, readErr := os.ReadFile(projectsetup.ProjectEnvPath); readErr == nil {
		env = projectsetup.ParseEnvContent(string(data))
	}
	return res, buf.String(), env, err
}

func assertEnv(t *testing.T, env map[string]string, want map[string]string) {
	t.Helper()
	for k, v := range want {
		if got, ok := env[k]; !ok || got != v {
			t.Errorf("project.env %s = %q (definido=%v), want %q", k, got, ok, v)
		}
	}
}

// ---------------------------------------------------------------------------
// Task 1 — constantes e valores de project.env
// ---------------------------------------------------------------------------

// GS-H2: chaves gravadas quando cada ferramenta fica disponível.
func TestGraphSetupEnvValues(t *testing.T) {
	assertEnv(t, CodeGraphEnvValues(), wantCodeGraphEnv)
	if n := len(CodeGraphEnvValues()); n != len(wantCodeGraphEnv) {
		t.Errorf("codeGraphEnvValues tem %d chaves, want %d", n, len(wantCodeGraphEnv))
	}
	assertEnv(t, GraphifyEnvValues(), wantGraphifyEnv)
	if n := len(GraphifyEnvValues()); n != len(wantGraphifyEnv) {
		t.Errorf("graphifyEnvValues tem %d chaves, want %d", n, len(wantGraphifyEnv))
	}
}

// ---------------------------------------------------------------------------
// Task 2 — askGraphSetup: pergunta [S/n] com timeout/EOF
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 3 — ensureCodeGraph: detecção, instalação via npm, indexação
// ---------------------------------------------------------------------------

func TestEnsureCodeGraphAlreadyInstalled(t *testing.T) {
	host := newFakeGraphHost("codegraph", "npm")
	if !EnsureCodeGraph(io.Discard, host.deps()) {
		t.Fatal("codegraph no PATH deve ficar disponível")
	}
	if host.called(cgNpmInstall) {
		t.Errorf("não deve reinstalar o que já existe: %v", host.calls)
	}
	if !host.called(cgIndex) {
		t.Errorf("deve rodar a indexação inicial %q: %v", cgIndex, host.calls)
	}
}

func TestEnsureCodeGraphInstallsViaNpm(t *testing.T) {
	host := newFakeGraphHost("npm")
	host.provides[cgNpmInstall] = "codegraph"
	if !EnsureCodeGraph(io.Discard, host.deps()) {
		t.Fatalf("instalação via npm deve habilitar o CodeGraph: %v", host.calls)
	}
	if i, j := host.callIndex(cgNpmInstall), host.callIndex(cgIndex); i < 0 || j < 0 || i > j {
		t.Errorf("esperava %q antes de %q: %v", cgNpmInstall, cgIndex, host.calls)
	}
}

func TestEnsureCodeGraphFailures(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*fakeGraphHost)
	}{
		{"sem npm", func(h *fakeGraphHost) {}},
		{"npm falha", func(h *fakeGraphHost) { h.installed["npm"] = true; h.fail[cgNpmInstall] = true }},
		{"npm ok mas binário fora do PATH", func(h *fakeGraphHost) { h.installed["npm"] = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := newFakeGraphHost()
			tc.setup(host)
			var buf strings.Builder
			if EnsureCodeGraph(&buf, host.deps()) {
				t.Fatal("CodeGraph não pode ficar habilitado sem o binário")
			}
			out := buf.String()
			if !strings.Contains(out, "[AVISO]") || !strings.Contains(out, CodeGraphManualURL) {
				t.Errorf("deve avisar e apontar a instalação manual em %s:\n%s", CodeGraphManualURL, out)
			}
			if host.called(cgIndex) {
				t.Errorf("sem binário não há indexação: %v", host.calls)
			}
		})
	}
}

// GS-E5: falha só na indexação inicial avisa, mas mantém o CodeGraph habilitado (MC_GRAPH_INDEX_CMD reindexa).
func TestEnsureCodeGraphIndexFailureStillEnables(t *testing.T) {
	host := newFakeGraphHost("codegraph")
	host.fail[cgIndex] = true
	var buf strings.Builder
	if !EnsureCodeGraph(&buf, host.deps()) {
		t.Fatal("falha de indexação não deve desabilitar o CodeGraph")
	}
	if !strings.Contains(buf.String(), "[AVISO]") {
		t.Errorf("falha de indexação deve gerar [AVISO]:\n%s", buf.String())
	}
}

// ---------------------------------------------------------------------------
// Task 4 — ensureGraphify: detecção, uv > pipx > pip, indexação
// ---------------------------------------------------------------------------

func TestEnsureGraphifyAlreadyInstalled(t *testing.T) {
	host := newFakeGraphHost("graphify", "uv", "pipx", "pip")
	if !EnsureGraphify(io.Discard, host.deps()) {
		t.Fatal("graphify no PATH deve ficar disponível")
	}
	for _, c := range []string{gfUvInstall, gfPipxInstall, gfPipInstall} {
		if host.called(c) {
			t.Errorf("não deve instalar o que já existe (%q): %v", c, host.calls)
		}
	}
	if !host.called(gfIndex) {
		t.Errorf("deve rodar a indexação inicial %q: %v", gfIndex, host.calls)
	}
}

func TestEnsureGraphifyInstallManagers(t *testing.T) {
	cases := []struct {
		name      string
		installed []string
		failing   []string
		want      string   // instalação que deve funcionar
		notCalled []string // gerenciadores que não podem ser tentados
	}{
		{"uv tem prioridade", []string{"uv", "pipx", "pip"}, nil, gfUvInstall, []string{gfPipxInstall, gfPipInstall}},
		{"pipx sem uv", []string{"pipx", "pip"}, nil, gfPipxInstall, []string{gfUvInstall, gfPipInstall}},
		{"pip --user como último recurso", []string{"pip"}, nil, gfPipInstall, []string{gfUvInstall, gfPipxInstall}},
		{"uv falha, cai para pipx", []string{"uv", "pipx"}, []string{gfUvInstall}, gfPipxInstall, []string{gfPipInstall}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := newFakeGraphHost(tc.installed...)
			for _, f := range tc.failing {
				host.fail[f] = true
			}
			host.provides[tc.want] = "graphify"
			if !EnsureGraphify(io.Discard, host.deps()) {
				t.Fatalf("instalação via %q deve habilitar o Graphify: %v", tc.want, host.calls)
			}
			for _, c := range tc.notCalled {
				if host.called(c) {
					t.Errorf("%q não deveria ser executado: %v", c, host.calls)
				}
			}
			if i, j := host.callIndex(tc.want), host.callIndex(gfIndex); i < 0 || j < 0 || i > j {
				t.Errorf("esperava %q antes de %q: %v", tc.want, gfIndex, host.calls)
			}
		})
	}
}

func TestEnsureGraphifyFailures(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*fakeGraphHost)
	}{
		{"sem gerenciador Python", func(h *fakeGraphHost) {}},
		{"todos os gerenciadores falham", func(h *fakeGraphHost) {
			for _, m := range []string{"uv", "pipx", "pip"} {
				h.installed[m] = true
			}
			for _, c := range []string{gfUvInstall, gfPipxInstall, gfPipInstall} {
				h.fail[c] = true
			}
		}},
		{"instalou mas binário fora do PATH", func(h *fakeGraphHost) { h.installed["uv"] = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := newFakeGraphHost()
			tc.setup(host)
			var buf strings.Builder
			if EnsureGraphify(&buf, host.deps()) {
				t.Fatal("Graphify não pode ficar habilitado sem o binário")
			}
			out := buf.String()
			if !strings.Contains(out, "[AVISO]") || !strings.Contains(out, GraphifyManualURL) {
				t.Errorf("deve avisar e apontar a instalação manual em %s:\n%s", GraphifyManualURL, out)
			}
			if host.called(gfIndex) {
				t.Errorf("sem binário não há indexação: %v", host.calls)
			}
		})
	}
}

func TestEnsureGraphifyIndexFailureStillEnables(t *testing.T) {
	host := newFakeGraphHost("graphify")
	host.fail[gfIndex] = true
	var buf strings.Builder
	if !EnsureGraphify(&buf, host.deps()) {
		t.Fatal("falha de indexação não deve desabilitar o Graphify")
	}
	if !strings.Contains(buf.String(), "[AVISO]") {
		t.Errorf("falha de indexação deve gerar [AVISO]:\n%s", buf.String())
	}
}
