package projectsetup

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
)

func TestDetectQuotaError(t *testing.T) {
	cases := []struct {
		id       string
		in       string
		isQuota  bool
		reset    time.Duration
		hasReset bool
	}{
		{"Q-H1", "Error: RESOURCE_EXHAUSTED. Resets in 142h11m42s", true, 142*time.Hour + 11*time.Minute + 42*time.Second, true},
		{"Q-H2", "API Error: code 429", true, 0, false},
		{"Q-H3", "HTTP 429 Too Many Requests — Resets in 45m10s", true, 45*time.Minute + 10*time.Second, true},
		{"Q-H4", "You have hit your quota reached limit. Resets in 30s.", true, 30 * time.Second, true},
		{"Q-H5", `{"type":"rate_limit_error","message":"slow down"}`, true, 0, false},
		{"Q-H6", "Your credit balance is too low to access the API", true, 0, false},
		{"Q-H7", "insufficient_quota: billing", true, 0, false},
		{"Q-E1", "resource_exhausted\nresets IN 2h", true, 2 * time.Hour, true},
		{"Q-E2", "stdout ok\nstderr: Quota Reached", true, 0, false},
		{"Q-E3", "RESOURCE_EXHAUSTED Resets in soon", true, 0, false},
		{"Q-E4", "RESOURCE_EXHAUSTED Resets in 1h0m0s", true, time.Hour, true},
		{"Q-X1", "", false, 0, false},
		{"Q-X2", "panic: nil pointer dereference", false, 0, false},
		{"Q-X3", "Resets in 10m (but no quota marker)", false, 0, false},
		{"Q-X4", "error code 4290 unrelated", false, 0, false},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			isQ, d, has := detectQuotaError(c.in)
			if isQ != c.isQuota || d != c.reset || has != c.hasReset {
				t.Fatalf("detectQuotaError(%q) = (%v, %v, %v); want (%v, %v, %v)",
					c.in, isQ, d, has, c.isQuota, c.reset, c.hasReset)
			}
		})
	}
}

func TestFormatResetETA(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	now := time.Date(2026, 11, 17, 22, 0, 0, 0, loc)
	cases := []struct {
		id   string
		d    time.Duration
		has  bool
		want string
	}{
		{"ETA-H1", 45*time.Minute + 10*time.Second, true, "45m10s (liberação prevista em 17/11/2026 às 22:45)"},
		{"ETA-H2", 142*time.Hour + 11*time.Minute + 42*time.Second, true, "142h11m42s (liberação prevista em 23/11/2026 às 20:11)"},
		{"ETA-E1", 3 * time.Hour, true, "3h0m0s (liberação prevista em 18/11/2026 às 01:00)"},
		{"ETA-E2", 30 * time.Second, true, "30s (liberação prevista em 17/11/2026 às 22:00)"},
		{"ETA-X1", 0, false, "tempo de reset não informado pelo provedor"},
		{"ETA-X2", 10 * time.Minute, false, "tempo de reset não informado pelo provedor"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			if got := FormatResetETA(now, c.d, c.has); got != c.want {
				t.Fatalf("formatResetETA = %q; want %q", got, c.want)
			}
		})
	}
}

func TestTelemetryModel(t *testing.T) {
	if got := telemetryModel("opus", false); got != "opus" {
		t.Fatalf("TM-H1: got %q", got)
	}
	if got := telemetryModel("claude-sonnet-4-6", true); got != "omniroute:claude-sonnet-4-6" {
		t.Fatalf("TM-H2: got %q", got)
	}
}

func TestYellowWriterWrapsInANSI(t *testing.T) {
	// YW-H1: yellowWriter envolve cada escrita em \033[33m … \033[0m e reporta o tamanho original.
	var buf bytes.Buffer
	w := YellowWriter(&buf)
	n, err := w.Write([]byte("aviso\n"))
	if err != nil || n != len("aviso\n") {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if buf.String() != "\033[33maviso\n\033[0m" {
		t.Fatalf("saída = %q", buf.String())
	}
}

func TestExecCaptureEnvUsesGivenEnv(t *testing.T) {
	// EC-H1: env explícito substitui o ambiente herdado.
	t.Setenv("MC_EC_PARENT", "herdado")
	out, err := execCaptureEnv("sh", []string{"-c", "printf '%s|%s' \"$MC_EC_CHILD\" \"$MC_EC_PARENT\""},
		[]string{"MC_EC_CHILD=filho", "PATH=" + os.Getenv("PATH")})
	if err != nil || out != "filho|" {
		t.Fatalf("execCaptureEnv = %q, %v; want \"filho|\"", out, err)
	}
}

func TestExecCaptureEnvNilInherits(t *testing.T) {
	// EC-E1: env nil => herda o ambiente do processo (comportamento de execCapture).
	t.Setenv("MC_EC_PARENT", "herdado")
	out, err := execCaptureEnv("sh", []string{"-c", "printf '%s' \"$MC_EC_PARENT\""}, nil)
	if err != nil || out != "herdado" {
		t.Fatalf("execCaptureEnv(nil env) = %q, %v", out, err)
	}
}

func TestRunAgentKeepsLegacySignature(t *testing.T) {
	// RA-H1: runAgent mantém (TokenStats, error) — usado por runProjectSetup e TestRunAgentLogsPromptAndFullResponse.
	var _ func(core.AgentBinding, string, bool) (core.TokenStats, error) = RunAgent
}
