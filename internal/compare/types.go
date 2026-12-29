// Package compare implementa a comparação de alternativas (PRD 7): detecção, um ciclo completo por
// alternativa em worktree próprio, matriz de decisão, relatórios, decisão e ciclo final.
package compare

import "time"

const (
	StatePath      = ".makercycle/state/COMPARE.json"
	WeightsPath    = ".makercycle/state/COMPARE_WEIGHTS.md"
	ComparisonPath = ".makercycle/state/COMPARISON.md"
	ContractPath   = ".makercycle/agents/06_COMPARATOR.md"
	ChildEnv       = "MC_COMPARE_CHILD"
	ExitNoWinner   = 8

	RoleAlt     = "alt"
	RoleCompare = "compare"
	RoleFinal   = "final"

	StatusRunning    = "running"
	StatusAwaiting   = "awaiting_decision"
	StatusDecided    = "decided"
	StatusNoWinner   = "no_winner"
	StatusFinalCycle = "final_cycle"
	StatusDone       = "done"
	StatusError      = "error"

	AltPending  = "pending"
	AltRunning  = "running"
	AltApproved = "approved"
	AltRejected = "rejected"

	VerdictWinner      = "vencedor"
	VerdictCombination = "combinação"
	VerdictNone        = "sem veredito"
)

// Fases exibidas no PROGRESS.json.
const (
	phaseObjective    = "objetivo"
	phaseAlternatives = "alternativas"
	phaseComparison   = "comparacao"
	phaseDecision     = "decisao"
	phaseFinal        = "final"
)

// Alternative é uma abordagem declarada pelo usuário.
type Alternative struct {
	Label       string `json:"label"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Source é uma fonte de alternativas: Text é lido por seção, Inline como texto corrido.
type Source struct{ Name, Text, Inline string }

// Detection é o resultado da procura de alternativas nas fontes.
type Detection struct {
	Source       string
	Alternatives []Alternative
	Warning      string
}

// Simulation é um comando declarado pelo usuário, igual para todas as alternativas.
type Simulation struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Better  string `json:"better,omitempty"`
}

// CheckResult é o resultado de um teste final ou de uma simulação.
type CheckResult struct {
	Name     string             `json:"name"`
	Command  string             `json:"command"`
	ExitCode int                `json:"exit_code"`
	TimedOut bool               `json:"timed_out,omitempty"`
	Seconds  float64            `json:"seconds"`
	Metrics  map[string]float64 `json:"metrics,omitempty"`
}

// Metrics são os números objetivos de uma alternativa, coletados sem LLM.
type Metrics struct {
	Verdict          string             `json:"verdict"`
	ExitCode         int                `json:"exit_code"`
	Attempts         int                `json:"attempts"`
	SpecRounds       int                `json:"spec_rounds"`
	TokensIn         int                `json:"tokens_in"`
	TokensOut        int                `json:"tokens_out"`
	Tokens           int                `json:"tokens"`
	Seconds          float64            `json:"seconds"`
	StageSeconds     map[string]float64 `json:"stage_seconds,omitempty"`
	FilesChanged     int                `json:"files_changed"`
	LinesAdded       int                `json:"lines_added"`
	LinesRemoved     int                `json:"lines_removed"`
	TestsAdded       int                `json:"tests_added"`
	ChecksPassed     bool               `json:"checks_passed"`
	Findings         map[string]int     `json:"findings,omitempty"`
	OutOfScope       int                `json:"out_of_scope"`
	ScopeKnown       bool               `json:"scope_known"`
	ForbiddenTouched bool               `json:"forbidden_touched"`
}

// Criterion é uma linha da matriz de decisão.
type Criterion struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Weight        float64 `json:"weight"`
	Judged        bool    `json:"judged"`
	Description   string  `json:"description,omitempty"`
	Justification string  `json:"justification,omitempty"`
}

// Score é a nota de 0 a 5 de uma alternativa num critério.
type Score struct {
	Value    float64 `json:"value"`
	Evidence string  `json:"evidence,omitempty"`
}

// AltState é o estado persistido de uma alternativa.
type AltState struct {
	Alternative
	Demand       string        `json:"demand,omitempty"`
	Status       string        `json:"status"`
	Reason       string        `json:"reason,omitempty"`
	RunIDs       []string      `json:"run_ids,omitempty"`
	Worktree     string        `json:"worktree,omitempty"`
	WorktreeBase string        `json:"worktree_base,omitempty"`
	Metrics      Metrics       `json:"metrics"`
	FinalChecks  []CheckResult `json:"final_checks,omitempty"`
	Simulations  []CheckResult `json:"simulations,omitempty"`
	// Sem omitempty: um mapa vazio precisa voltar igual da releitura.
	Scores map[string]Score `json:"scores"`
	Total  float64          `json:"total"`
}

// TakeItem é o que a combinação leva de uma alternativa.
type TakeItem struct {
	Label    string `json:"label"`
	What     string `json:"what"`
	Evidence string `json:"evidence"`
}

// Verdict é o veredito do diagnóstico.
type Verdict struct {
	Kind      string     `json:"kind"`
	Labels    []string   `json:"labels,omitempty"`
	Take      []TakeItem `json:"take,omitempty"`
	Conflicts []string   `json:"conflicts,omitempty"`
}

// RankEntry é uma posição do ranking.
type RankEntry struct {
	Label string  `json:"label"`
	Total float64 `json:"total"`
}

// Ranking é a ordem das alternativas elegíveis, calculada em Go.
type Ranking struct {
	Order    []RankEntry `json:"order"`
	Winner   string      `json:"winner"`
	Margin   float64     `json:"margin"`
	Tie      bool        `json:"tie"`
	Tiebreak string      `json:"tiebreak,omitempty"`
}

// State é o COMPARE.json.
type State struct {
	CompareID      string            `json:"compare_id"`
	Dir            string            `json:"dir"`
	CreatedAt      string            `json:"created_at"`
	BaseCommit     string            `json:"base_commit"`
	Task           string            `json:"task"`
	Demand         string            `json:"demand"`
	Refs           []string          `json:"refs"`
	DetectedFrom   string            `json:"detected_from"`
	Config         map[string]string `json:"config"`
	ChildArgs      []string          `json:"child_args"`
	Objective      string            `json:"objective"`
	ComparisonGoal string            `json:"comparison_goal"`
	Weights        []Criterion       `json:"weights"`
	WeightsSource  string            `json:"weights_source"`
	Simulations    []Simulation      `json:"simulations"`
	Alternatives   []AltState        `json:"alternatives"`
	Ranking        Ranking           `json:"ranking"`
	Winner         string            `json:"winner"`
	Margin         float64           `json:"margin"`
	Tiebreak       string            `json:"tiebreak,omitempty"`
	Verdict        Verdict           `json:"verdict"`
	Reason         string            `json:"reason,omitempty"`
	Warnings       []string          `json:"warnings,omitempty"`
	Mode           string            `json:"mode"`
	CompareOnly    bool              `json:"compare_only"`
	DecisionBy     string            `json:"decision_by,omitempty"`
	Chosen         []string          `json:"chosen,omitempty"`
	Status         string            `json:"status"`
	Phase          string            `json:"phase"`
	CompareRunID   string            `json:"compare_run_id"`
	FinalRunIDs    []string          `json:"final_run_ids,omitempty"`
	FinalDemand    string            `json:"final_demand,omitempty"`
	FinalExitCode  int               `json:"final_exit_code"`
}

// Settings são as chaves MC_COMPARE_*.
type Settings struct {
	MaxAlternatives  int
	MinMargin        float64
	Criteria         string
	Final            bool
	Detect           bool
	MaxSimulations   int
	SimTimeout       time.Duration
	AllowCombination bool
}
