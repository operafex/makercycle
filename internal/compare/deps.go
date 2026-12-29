package compare

import (
	"bufio"
	"context"
	"io"
	"io/fs"
	"time"

	"github.com/operafex/makercycle/internal/core"
)

// CycleRequest é um ciclo filho a executar em Dir.
type CycleRequest struct {
	Dir   string
	Args  []string
	Env   []string
	Child Child
}

// Reply é o resultado de uma chamada ao COMPARATOR (a resposta vai para um arquivo).
type Reply struct {
	Err   error
	Quota bool
	ETA   string
	Stats core.TokenStats
}

// Progress recebe as fases da comparação.
type Progress interface{ SetPhase(phase, line string) }

// Deps são as dependências externas da orquestração.
type Deps struct {
	MainDir, DocsDir, Home string
	Interactive            bool
	In                     *bufio.Reader
	Out, Err               io.Writer
	Now                    func() time.Time
	Getenv                 func(string) string
	Environ                func() []string
	NewRunID               func() string
	RunCycle               func(ctx context.Context, r CycleRequest) (int, error)
	RunComparator          func(prompt string) Reply
	AgentsFS               fs.FS
	Stack                  core.StackConfig
	Progress               Progress
}

// Input são as opções do usuário.
type Input struct {
	Task, DemandFile string
	Refs             []string
	Flags            Flags
	Manual           bool
	ManualSet        bool
	Yes              bool
	StartStage       int
	MaxAttempts      int
	WorktreeDir      string
	ChildArgs        []string
}

// Outcome: Handled=false devolve ao ciclo normal (com Chosen, só com a alternativa escolhida).
type Outcome struct {
	Handled bool
	Code    int
	Task    string
	Chosen  *Alternative
}
