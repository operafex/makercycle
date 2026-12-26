package core

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// PG-E3 (guarda de regressão): fora do TTY o spinner não emite frames, \r nem ANSI.
func TestSpinnerNonTTYHasNoFrames(t *testing.T) {
	var buf bytes.Buffer
	WithSpinnerTo(&buf, false, "ETAPA 1", func() { time.Sleep(250 * time.Millisecond) })
	out := buf.String()
	if strings.ContainsAny(out, "\r\x1b") {
		t.Errorf("saída não-TTY com \\r/ANSI: %q", out)
	}
	for _, f := range spinnerFrames {
		if strings.Contains(out, f) {
			t.Errorf("saída não-TTY contém frame %q", f)
		}
	}
}
