package telemetry

import (
	"errors"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

func TestSetupTelemetryConstants(t *testing.T) {
	cases := map[string][2]string{
		"setupStageCode":      {setupStageCode, "S0"},
		"setupAgentName":      {setupAgentName, "SCOUT"},
		"setupDemandLabel":    {SetupDemandLabel, "(setup / SCAN)"},
		"setupRunStatusOK":    {SetupRunStatusOK, "SETUP_OK"},
		"setupRunStatusError": {SetupRunStatusError, "ERROR"},
		"scoutEventSuccess":   {ScoutEventSuccess, "SUCCESS"},
		"scoutEventError":     {ScoutEventError, "ERROR"},
		"scoutEventNotRun":    {scoutEventNotRun, "NOT_RUN"},
		"setupStackUnknown":   {SetupStackUnknown, "(não detectada)"},
	}
	for name, c := range cases {
		if c[0] != c[1] {
			t.Errorf("%s = %q; want %q", name, c[0], c[1])
		}
	}
}

func TestSetupStackLabel(t *testing.T) {
	loadErr := errors.New("project.env sem stack")
	cases := []struct {
		id       string
		detected string
		saved    core.StackConfig
		err      error
		want     string
	}{
		{"ST-H1 stack salva prevalece", "Go", core.StackConfig{Name: "Ruby on Rails"}, nil, "Ruby on Rails"},
		{"ST-H2 sem project.env usa a detectada", "Go", core.StackConfig{}, loadErr, "Go"},
		{"ST-E1 nome salvo em branco usa a detectada", "Go", core.StackConfig{Name: "   "}, nil, "Go"},
		{"ST-E2 nada detectado nem salvo", "", core.StackConfig{}, loadErr, "(não detectada)"},
		{"ST-E3 detectada em branco", "  ", core.StackConfig{}, loadErr, "(não detectada)"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			if got := SetupStackLabel(c.detected, c.saved, c.err); got != c.want {
				t.Errorf("setupStackLabel(%q, %+v, %v) = %q; want %q", c.detected, c.saved, c.err, got, c.want)
			}
		})
	}
}

func TestSetupRunNote(t *testing.T) {
	cases := []struct {
		id      string
		status  string
		seconds float64
		err     error
		want    string
	}{
		{"NT-H1 sucesso", "SUCCESS", 83, nil, "SCOUT: SUCCESS | Duração total: 1m23s"},
		{"NT-H2 erro do SCOUT", "ERROR", 7, errors.New("Falha na Etapa 0 (SCOUT): boom"),
			"SCOUT: ERROR | Duração total: 7s | Erro: Falha na Etapa 0 (SCOUT): boom"},
		{"NT-E1 SCOUT não executado", "", 0.2, errors.New("Erro ao criar estrutura"),
			"SCOUT: NOT_RUN | Duração total: 0s | Erro: Erro ao criar estrutura"},
		{"NT-E2 erro multilinha vira uma linha", "ERROR", 1, errors.New("linha1\nlinha2\r\nlinha3"),
			"SCOUT: ERROR | Duração total: 1s | Erro: linha1 linha2 linha3"},
		{"NT-E3 duração negativa", "SUCCESS", -5, nil, "SCOUT: SUCCESS | Duração total: 0s"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			if got := setupRunNote(c.status, c.seconds, c.err); got != c.want {
				t.Errorf("setupRunNote = %q; want %q", got, c.want)
			}
		})
	}
}

func TestNewSetupTelemetryNilClockUsesTimeNow(t *testing.T) {
	testutil.ChdirTemp(t)
	tel := NewSetup("m", nil)
	if got := tel.Finish("Go", nil); got != "SETUP_OK" {
		t.Fatalf("Finish com relógio nil deve funcionar, status = %q", got)
	}
}
