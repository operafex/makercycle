package telemetry

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/runlog"
)

const (
	telemetryDir   = ".makercycle/telemetry"
	runsCSVPath    = telemetryDir + "/runs.csv"
	eventsCSVPath  = telemetryDir + "/events.csv"
	noDemandMarker = "(via .makercycle/state/PLAN.md)"
)

var (
	// runsCSVRequiredColumns são as 11 colunas legadas de runs.csv (nome e posição fixos).
	runsCSVRequiredColumns = []string{"RunID", "Timestamp", "Stack", "DemandFile", "MaxAttempts", "TotalAttempts",
		"TotalTokensIn", "TotalTokensOut", "TotalTokens", "FinalStatus", "Note"}
	// runsCSVHeader acrescenta NO FIM as colunas estruturais do plano (PRD 1 v2.2, P5).
	runsCSVHeader = append(append([]string{}, runsCSVRequiredColumns...),
		"PlanEffort", "PlanTasks", "PlanTasksOverLimit", "SpecRounds",
		"CompareID", "Alternative", "CompareRole")
	EventsCSVHeader = []string{"RunID", "Timestamp", "Stage", "Agent", "Model", "Attempt",
		"TokensIn", "TokensOut", "TotalTokens", "DurationSeconds"}
)

// CompareTag liga uma execução a uma comparação de alternativas; vazio numa execução comum.
type CompareTag struct{ ID, Alternative, Role string }

// Compare é gravado nas três últimas colunas de runs.csv.
var Compare CompareTag

// newRunID gera o identificador único da execução corrente (timestamp em nanossegundos).
func NewRunID() string {
	return strconv.FormatInt(time.Now().UnixNano(), 10)
}

// appendCSVRecord acrescenta uma linha ao CSV em path (usando encoding/csv para o escape correto),
// criando o diretório e escrevendo o cabeçalho quando o arquivo ainda não existe ou está vazio.
func AppendCSVRecord(path string, header, record []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	if fi, statErr := f.Stat(); statErr == nil && fi.Size() == 0 {
		_ = w.Write(header)
	}
	_ = w.Write(record)
	w.Flush()
	if err := w.Error(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// migrateCSVHeader atualiza o cabeçalho de um CSV antigo quando ele é prefixo estrito de header:
// grava o cabeçalho novo e completa cada linha antiga com células vazias. Arquivo ausente, vazio,
// já atual, maior ou com cabeçalho incompatível não é alterado; CSV malformado devolve erro sem alteração.
func MigrateCSVHeader(path string, header []string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	_ = f.Close()
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if len(rows) == 0 {
		return nil
	}
	current := rows[0]
	if len(current) >= len(header) {
		return nil
	}
	for i, name := range current {
		if name != header[i] {
			return nil
		}
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(header)
	for _, row := range rows[1:] {
		padded := append([]string{}, row...)
		for len(padded) < len(header) {
			padded = append(padded, "")
		}
		_ = w.Write(padded)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return core.WriteFileAtomic(path, buf.Bytes(), 0644)
}

// recordRunTelemetry registra uma execução sem telemetria de plano (ex.: -setup): as colunas do plano ficam vazias.
func RecordRun(runID string, stack, demandFile string, maxAttempts, attempts int, tokens core.TokenStats, status, note string) {
	RecordRunPlan(runID, stack, demandFile, maxAttempts, attempts, tokens, status, note, planning.Telemetry{})
}

// experimentHook é definido pelo main no modo A/B e chamado por recordRunTelemetryPlan.
var ExperimentHook func(status string, tokens core.TokenStats, plan planning.Telemetry)

// telemetryPath resolve o caminho de um arquivo de telemetria. Por padrão é a identidade; numa execução isolada
// em worktree o main o aponta para o repositório principal, para que a telemetria sobreviva ao worktree.
var ResolvePath = func(p string) string { return p }

// recordRunTelemetryPlan registra em .makercycle/telemetry/runs.csv o consolidado de uma execução do MakerCycle
// (uma linha por demanda completa), com as métricas estruturais do plano. Falhas de escrita não interrompem o MakerCycle.
func RecordRunPlan(runID, stack, demandFile string, maxAttempts, attempts int, tokens core.TokenStats, status, note string, plan planning.Telemetry) {
	if ExperimentHook != nil {
		ExperimentHook(status, tokens, plan)
	}
	if demandFile == "" {
		demandFile = noDemandMarker
	}
	record := []string{
		runID, time.Now().Format(time.RFC3339), stack, demandFile,
		strconv.Itoa(maxAttempts), strconv.Itoa(attempts),
		strconv.Itoa(tokens.Input), strconv.Itoa(tokens.Output), strconv.Itoa(tokens.Total),
		status, note,
	}
	record = append(record, plan.CSVFields()...)
	record = append(record, Compare.ID, Compare.Alternative, Compare.Role)
	runsPath, eventsPath := ResolvePath(runsCSVPath), ResolvePath(eventsCSVPath)
	if err := MigrateCSVHeader(runsPath, runsCSVHeader); err != nil {
		msg := fmt.Sprintf("[AVISO] Falha ao migrar %s: %v", runsPath, err)
		fmt.Println(msg)
		runlog.LogEvent("%s", msg)
	}
	if err := AppendCSVRecord(runsPath, runsCSVHeader, record); err != nil {
		msg := fmt.Sprintf("[AVISO] Falha ao gravar %s: %v", runsPath, err)
		fmt.Println(msg)
		runlog.LogEvent("%s", msg)
		return
	}
	RefreshMarkdown(os.Stdout, runsPath, eventsPath, ResolvePath(MDPath))
}

// recordEventTelemetry registra em .makercycle/telemetry/events.csv uma linha por etapa/agente executado.
// duration é o tempo de execução da etapa, em segundos.
func RecordEvent(runID, stage, agent, model string, attempt int, tokens core.TokenStats, duration float64) {
	record := []string{
		runID, time.Now().Format(time.RFC3339), stage, agent, model, strconv.Itoa(attempt),
		strconv.Itoa(tokens.Input), strconv.Itoa(tokens.Output), strconv.Itoa(tokens.Total),
		strconv.FormatFloat(duration, 'f', 3, 64),
	}
	eventsPath := ResolvePath(eventsCSVPath)
	if err := AppendCSVRecord(eventsPath, EventsCSVHeader, record); err != nil {
		fmt.Printf("[AVISO] Falha ao gravar %s: %v\n", eventsPath, err)
	}
}
