package compare

import (
	"context"
	"errors"
	"io/fs"
	"os"

	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
)

// newerThan informa se a existe e é mais novo que b.
func newerThan(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && fa.ModTime().After(fb.ModTime())
}

// Resume continua a comparação em curso. Handled=false = o -resume é de um ciclo comum.
func Resume(ctx context.Context, in Input, d Deps) (Outcome, error) {
	statePath := under(d.MainDir, StatePath)
	st, err := LoadState(statePath)
	if errors.Is(err, fs.ErrNotExist) {
		return Outcome{}, nil
	}
	if err != nil {
		return failed(err)
	}
	switch st.Status {
	case StatusRunning, StatusAwaiting, StatusFinalCycle:
	default:
		return Outcome{}, nil
	}
	resumeEnv := under(d.MainDir, cycle.ResumeEnvPath)
	if st.Status != StatusFinalCycle && newerThan(resumeEnv, statePath) {
		return Outcome{}, nil
	}
	if err := validState(st, d.DocsDir); err != nil {
		return failed(err)
	}
	s, err := restore(ctx, in, d, st)
	if err != nil {
		return failed(err)
	}
	if in.ManualSet {
		s.st.Mode = "auto"
		if in.Manual {
			s.st.Mode = "manual"
		}
	}
	switch st.Status {
	case StatusFinalCycle:
		// Sem RESUME.env o ciclo final morreu antes de salvar o ponto: recomeça.
		return s.runFinal(projectsetup.IsFile(resumeEnv))
	case StatusAwaiting:
		s.show()
		switch {
		case in.ManualSet && !in.Manual:
			return s.final(s.st.Verdict.Labels, "user")
		case d.Interactive:
			return s.prompt()
		}
		return s.pending()
	}
	// Os comandos vêm do arquivo de estado: mostra de novo o que vai rodar.
	if _, err := s.confirmSimulations(s.st.Simulations, StatePath, false); err != nil {
		return failed(err)
	}
	return s.execute()
}
