package cycle

import (
	"fmt"
	"os/exec"
	"strings"
	"unicode"
	"unicode/utf8"
)

// notifyEnvKey liga (true) ou desliga (false) as notificações nativas do SO.
const notifyEnvKey = "MC_NOTIFY"

// notifyMaxRunes limita o texto enviado ao SO.
const notifyMaxRunes = 200

// parseNotifyEnabled interpreta MC_NOTIFY: vazio/false/0/no/off desligam; true/1/yes/on ligam.
func parseNotifyEnabled(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "false", "0", "no", "off":
		return false, nil
	case "true", "1", "yes", "on":
		return true, nil
	}
	return false, fmt.Errorf("%s inválido: %q (use true ou false)", notifyEnvKey, raw)
}

// resolveNotifyEnabled lê MC_NOTIFY do ambiente já carregado (camadas de .env).
func ResolveNotifyEnabled(getenv func(string) string) (bool, error) {
	return parseNotifyEnabled(getenv(notifyEnvKey))
}

// notifyCommand monta o comando de notificação do SO. O texto vai sempre como argv: nunca é
// interpolado no AppleScript e, no notify-send, fica depois de "--" (não vira opção).
func notifyCommand(goos, title, message string) (bin string, args []string, ok bool) {
	switch goos {
	case "darwin":
		return "osascript", []string{
			"-e", "on run argv",
			"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
			"-e", "end run",
			title, message,
		}, true
	case "linux", "freebsd", "openbsd", "netbsd":
		return "notify-send", []string{"--app-name=makercycle", "--", title, message}, true
	}
	return "", nil, false
}

// sanitizeNotifyText troca caracteres de controle por espaço, colapsa espaços e limita a 200 runas.
func sanitizeNotifyText(s string) string {
	return truncateWithEllipsis(cleanControlText(s), notifyMaxRunes)
}

// cleanControlText troca caracteres de controle por espaço e colapsa os espaços, sem limitar o tamanho.
func cleanControlText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// truncateWithEllipsis limita s a max runas, terminando em "…" quando corta.
func truncateWithEllipsis(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max-1]) + "…"
}

// newNotifier devolve a função de notificação, ou nil quando desligada, sem suporte no SO ou sem a
// ferramenta no PATH (degradação silenciosa). A função devolvida nunca bloqueia nem propaga erro.
func NewNotifier(enabled bool, goos string, lookPath func(string) (string, error), start func(bin string, args []string) error) notifyFunc {
	if !enabled {
		return nil
	}
	bin, _, ok := notifyCommand(goos, "", "")
	if !ok {
		return nil
	}
	if _, err := lookPath(bin); err != nil {
		return nil
	}
	return func(title, message string) {
		b, args, ok := notifyCommand(goos, sanitizeNotifyText(title), sanitizeNotifyText(message))
		if !ok {
			return
		}
		go func() { _ = start(b, args) }()
	}
}

// startDetached dispara o comando sem prender o ciclo: sem stdio e com Wait em goroutine (evita zumbi).
func StartDetached(bin string, args []string) error {
	cmd := exec.Command(bin, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
