package main

import (
	"fmt"
	"io"
	"os"
	"time"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func formatElapsed(d time.Duration) string {
	secs := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", secs/60, secs%60)
}

// withSpinner executa fn exibindo um spinner no stdout (apenas em TTY; fora dele imprime uma linha estática).
// O spinner escreve somente no console: nunca toca no arquivo de log nem na captura do comando.
func withSpinner(label string, fn func()) {
	withSpinnerTo(os.Stdout, isTerminal(os.Stdout), label, fn)
}

func withSpinnerTo(w io.Writer, tty bool, label string, fn func()) {
	if !tty {
		fmt.Fprintf(w, "[AGUARDE] [%s] Processando...\n", label)
		fn()
		return
	}

	start := time.Now()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		i := 0
		draw := func() {
			fmt.Fprintf(w, "\r\033[K%s [%s] Processando... (%s)", spinnerFrames[i%len(spinnerFrames)], label, formatElapsed(time.Since(start)))
			i++
		}
		draw()
		for {
			select {
			case <-stop:
				fmt.Fprint(w, "\r\033[K")
				return
			case <-ticker.C:
				draw()
			}
		}
	}()
	defer func() {
		close(stop)
		<-done
	}()
	fn()
}
