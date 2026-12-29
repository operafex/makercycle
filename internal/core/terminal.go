package core

import (
	"fmt"
	"io"
	"os"
	"time"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func IsTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func FormatElapsed(d time.Duration) string {
	secs := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", secs/60, secs%60)
}

// IsInteractive informa se há um terminal em f onde alguém possa responder: /dev/null também é
// dispositivo de caractere, mas não conta.
func IsInteractive(f *os.File) bool {
	if f == nil || !IsTerminal(f) {
		return false
	}
	fi, err := f.Stat()
	null, nullErr := os.Stat(os.DevNull)
	return err == nil && (nullErr != nil || !os.SameFile(fi, null))
}

// withSpinner executa fn exibindo um spinner no stdout (apenas em TTY; fora dele imprime uma linha estática).
// O spinner escreve somente no console: nunca toca no arquivo de log nem na captura do comando.
func WithSpinner(label string, fn func()) {
	WithSpinnerTo(os.Stdout, IsTerminal(os.Stdout), label, fn)
}

func WithSpinnerTo(w io.Writer, tty bool, label string, fn func()) {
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
			fmt.Fprintf(w, "\r\033[K%s [%s] Processando... (%s)", spinnerFrames[i%len(spinnerFrames)], label, FormatElapsed(time.Since(start)))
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
