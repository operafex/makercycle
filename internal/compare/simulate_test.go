package compare

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Configuração, simulações e testes finais (R1.6, R2.6). Ver TEST_CASES.md: SM-*
// ---------------------------------------------------------------------------

// SM-H1: padrões do PRD e leitura das chaves.
func TestResolveSettings(t *testing.T) {
	got, err := ResolveSettings(testutil.FakeGetenv(nil))
	want := Settings{MaxAlternatives: 4, MinMargin: 5, Final: true, Detect: true, MaxSimulations: 5, SimTimeout: 10 * time.Minute, AllowCombination: true}
	if err != nil || got != want {
		t.Errorf("padrões = %+v, %v; want %+v", got, err, want)
	}
	got, err = ResolveSettings(testutil.FakeGetenv(map[string]string{"MC_COMPARE_MAX_ALTERNATIVES": "3", "MC_COMPARE_MIN_MARGIN": "2.5",
		"MC_COMPARE_CRITERIA": "correção=30", "MC_COMPARE_FINAL": "false", "MC_COMPARE_DETECT": "false", "MC_COMPARE_MAX_SIMULATIONS": "2",
		"MC_COMPARE_SIM_TIMEOUT": "90s", "MC_COMPARE_ALLOW_COMBINATION": "false"}))
	want = Settings{MaxAlternatives: 3, MinMargin: 2.5, Criteria: "correção=30", MaxSimulations: 2, SimTimeout: 90 * time.Second}
	if err != nil || got != want {
		t.Errorf("chaves = %+v, %v; want %+v", got, err, want)
	}
	for k, v := range map[string]string{"MC_COMPARE_MAX_ALTERNATIVES": "1", "MC_COMPARE_MIN_MARGIN": "-1", "MC_COMPARE_FINAL": "talvez",
		"MC_COMPARE_SIM_TIMEOUT": "0s", "MC_COMPARE_MAX_SIMULATIONS": "x"} {
		if _, err := ResolveSettings(testutil.FakeGetenv(map[string]string{k: v})); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%q: o erro deve citar a chave: %v", k, v, err)
		}
	}
}

// SM-H2: -sim e "## Simulações" produzem as mesmas simulações; a flag vence (critério 35).
func TestParseSimulations(t *testing.T) {
	section := "Texto livre.\n\n- carga: ./carga.sh -n 10\n- latencia: ./lat.sh (melhor: menor)\n"
	fromSection, err := ParseSimulations(nil, section, 5)
	fromFlags, err2 := ParseSimulations([]string{"carga: ./carga.sh -n 10", "latencia: ./lat.sh (melhor: menor)"}, "- outra: x\n", 5)
	want := []Simulation{{"carga", "./carga.sh -n 10", ""}, {"latencia", "./lat.sh", "menor"}}
	for name, got := range map[string][]Simulation{"seção": fromSection, "flag": fromFlags} {
		if err != nil || err2 != nil || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s = %+v (%v, %v); want %+v", name, got, err, err2, want)
		}
	}
	for name, v := range map[string][]string{
		"repetida": {"a: x", "A: y"}, "comando vazio": {"a: "}, "só a direção": {"a: (melhor: menor)"},
		"nome inválido": {"a/b: x"}, "acima do limite": {"a: 1", "b: 2", "c: 3"}, "direção desconhecida": {"a: x (melhor: igual)"},
	} {
		if _, err := ParseSimulations(v, "", 2); err == nil {
			t.Errorf("%s: esperava erro para %q", name, v)
		}
	}
}

// SM-H3: linhas METRIC viram métricas; o resto e os valores não finitos são ignorados (critério 34).
func TestParseMetrics(t *testing.T) {
	got := ParseMetrics("inicio\nMETRIC latencia_ms=12.5\nMETRIC rps=900\r\n METRIC x=1\nMETRIC ruim=abc\nMETRIC inf=Inf\nMETRIC nan=NaN\n")
	if len(got) != 2 || got["latencia_ms"] != 12.5 || got["rps"] != 900 {
		t.Errorf("métricas = %v", got)
	}
}

// SM-X1: o ambiente perde as chaves de provedor e tudo o que está no secrets.env (critério 33).
func TestFilteredEnv(t *testing.T) {
	got := FilteredEnv([]string{"PATH=/bin", "ANTHROPIC_API_KEY=a", "OPENAI_API_KEY=b", "GEMINI_API_KEY=c", "MC_API_KEY=d", "DB_PASSWORD=e", "HOME=/h"}, []string{"DB_PASSWORD"})
	if strings.Join(got, "|") != "PATH=/bin|HOME=/h" {
		t.Errorf("ambiente = %v", got)
	}
}

func skipNoShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("scripts sh")
	}
}

// SM-H4: roda no diretório pedido, guarda no máximo 200 linhas e lê as métricas da saída inteira (critérios 32 e 33).
func TestRunCheckLogsTail(t *testing.T) {
	skipNoShell(t)
	dir := t.TempDir()
	log := filepath.Join(t.TempDir(), "simulacoes", "carga.log")
	cmd := "echo METRIC cedo=1; pwd -P > onde.txt; i=0; while [ $i -lt 500 ]; do echo linha $i; i=$((i+1)); done; echo erro >&2; exit 3"
	r, err := RunCheck(context.Background(), dir, "carga", cmd, []string{"PATH=/usr/bin:/bin"}, 20*time.Second, log)
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "carga" || r.Command != cmd || r.ExitCode != 3 || r.TimedOut || r.Metrics["cedo"] != 1 {
		t.Errorf("resultado = %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, "onde.txt")); err != nil {
		t.Errorf("o comando deve rodar em dir: %v", err)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > 200 || !strings.Contains(string(b), "linha 499") || !strings.Contains(string(b), "erro") || strings.Contains(string(b), "linha 100\n") {
		t.Errorf("log com %d linhas", len(lines))
	}
}

// SM-X2: o timeout encerra também os filhos do shell e não trava esperando a saída deles.
func TestRunCheckTimeoutKillsDescendants(t *testing.T) {
	skipNoShell(t)
	dir := t.TempDir()
	start := time.Now()
	r, err := RunCheck(context.Background(), dir, "lenta", "(sleep 2; echo vivo > sobrou.txt) & wait", []string{"PATH=/usr/bin:/bin"}, 200*time.Millisecond, filepath.Join(t.TempDir(), "l.log"))
	if err != nil || !r.TimedOut || r.ExitCode == 0 {
		t.Fatalf("resultado = %+v, %v; want timeout", r, err)
	}
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Errorf("demorou %v para encerrar", d)
	}
	time.Sleep(2200*time.Millisecond - time.Since(start))
	if _, err := os.Stat(filepath.Join(dir, "sobrou.txt")); err == nil {
		t.Error("um processo filho sobreviveu ao timeout e disputaria a máquina com a próxima alternativa")
	}
}
