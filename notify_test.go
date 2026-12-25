package main

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 4: notificações nativas do SO (MC_NOTIFY), não bloqueantes e com degradação silenciosa
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: NT-*)
// Referência: docs/references/prd-4-assistant-skill-and-preflight.md (A3; critério 3)
// ---------------------------------------------------------------------------

// NT-H1/NT-X1: valores aceitos e erro citando MC_NOTIFY.
func TestParseNotifyEnabled(t *testing.T) {
	for raw, want := range map[string]bool{"": false, "false": false, "0": false, "no": false, "off": false,
		"true": true, " TRUE ": true, "1": true, "yes": true, "on": true} {
		got, err := parseNotifyEnabled(raw)
		if err != nil || got != want {
			t.Errorf("parseNotifyEnabled(%q) = %v, %v; want %v", raw, got, err, want)
		}
	}
	if _, err := parseNotifyEnabled("talvez"); err == nil || !strings.Contains(err.Error(), "MC_NOTIFY") {
		t.Errorf("valor inválido: erro = %v; want citando MC_NOTIFY", err)
	}
}

// NT-H2: resolve a partir do ambiente (camadas já carregadas).
func TestResolveNotifyEnabled(t *testing.T) {
	env := map[string]string{"MC_NOTIFY": "true"}
	if on, err := resolveNotifyEnabled(func(k string) string { return env[k] }); err != nil || !on {
		t.Errorf("MC_NOTIFY=true: %v, %v", on, err)
	}
	if on, err := resolveNotifyEnabled(func(string) string { return "" }); err != nil || on {
		t.Errorf("ausente: %v, %v; want false", on, err)
	}
}

// NT-H3/NT-X2: macOS usa osascript com o texto em argv (nunca interpolado no AppleScript).
func TestNotifyCommandDarwin(t *testing.T) {
	title, msg := `MakerCycle`, `x" & (do shell script "rm -rf ~") & "`
	bin, args, ok := notifyCommand("darwin", title, msg)
	want := []string{"-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", title, msg}
	if !ok || bin != "osascript" || strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("notifyCommand(darwin) = %s %q, %v; want osascript %q", bin, args, ok, want)
	}
	for i := 1; i < 6; i += 2 {
		if strings.Contains(args[i], "rm -rf") {
			t.Error("o texto da notificação não pode entrar no script AppleScript")
		}
	}
}

// NT-H4: Linux usa notify-send com "--" antes do texto (sem injeção de opções).
func TestNotifyCommandLinux(t *testing.T) {
	bin, args, ok := notifyCommand("linux", "MakerCycle", "--help")
	want := []string{"--app-name=makercycle", "--", "MakerCycle", "--help"}
	if !ok || bin != "notify-send" || strings.Join(args, "|") != strings.Join(want, "|") {
		t.Errorf("notifyCommand(linux) = %s %q, %v; want notify-send %q", bin, args, ok, want)
	}
}

// NT-E1: SO sem suporte → sem comando.
func TestNotifyCommandUnsupported(t *testing.T) {
	for _, goos := range []string{"windows", "plan9", ""} {
		if _, _, ok := notifyCommand(goos, "a", "b"); ok {
			t.Errorf("notifyCommand(%q) deveria ser indisponível", goos)
		}
	}
}

// NT-X3: o texto é higienizado (controle/ANSI viram espaço, espaços colapsados) e limitado a 200 runas.
func TestSanitizeNotifyText(t *testing.T) {
	if got, want := sanitizeNotifyText("  a\nb\x1b[31mc\t\r "), "a b [31mc"; got != want {
		t.Errorf("sanitize = %q; want %q", got, want)
	}
	long := sanitizeNotifyText(strings.Repeat("é", 300))
	if utf8.RuneCountInString(long) != 200 || !strings.HasSuffix(long, "…") {
		t.Errorf("texto longo com %d runas; want 200 terminando em …", utf8.RuneCountInString(long))
	}
}

// NT-E2: desligado, SO sem suporte ou binário ausente → notifier nil (silêncio).
func TestNewNotifierDegradesSilently(t *testing.T) {
	found := func(string) (string, error) { return "/usr/bin/x", nil }
	missing := func(string) (string, error) { return "", errors.New("not found") }
	start := func(string, []string) error { return nil }
	if newNotifier(false, "darwin", found, start) != nil {
		t.Error("desligado deve devolver nil")
	}
	if newNotifier(true, "windows", found, start) != nil {
		t.Error("SO sem suporte deve devolver nil")
	}
	if newNotifier(true, "linux", missing, start) != nil {
		t.Error("notify-send ausente deve devolver nil")
	}
}

// NT-H5/NT-X4: a notificação nunca bloqueia o ciclo, recebe o texto higienizado e ignora erros do comando.
func TestNewNotifierIsNonBlocking(t *testing.T) {
	calls := make(chan []string, 2)
	release := make(chan struct{})
	start := func(bin string, args []string) error {
		calls <- append([]string{bin}, args...)
		<-release // simula um comando travado
		return errors.New("falhou")
	}
	n := newNotifier(true, "linux", func(string) (string, error) { return "/usr/bin/notify-send", nil }, start)
	if n == nil {
		t.Fatal("notifier nil com MC_NOTIFY ligado e notify-send presente")
	}
	done := make(chan struct{})
	go func() {
		n("MakerCycle", "E1 PLAN\nconcluído")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("a notificação bloqueou o chamador")
	}
	select {
	case got := <-calls:
		if got[0] != "notify-send" || got[len(got)-1] != "E1 PLAN concluído" {
			t.Errorf("comando = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("o comando de notificação não foi disparado")
	}
	close(release)
}

// NT-H6: models.env declara MC_NOTIFY="true" (PRD A3).
func TestModelsEnvDeclaresNotify(t *testing.T) {
	c := testutil.ReadRepoFile(t, ".makercycle/config/models.env")
	if !strings.Contains(c, "\nMC_NOTIFY=\"true\"\n") {
		t.Error(`models.env deve conter a linha MC_NOTIFY="true"`)
	}
	if parseEnvContent(c)["MC_NOTIFY"] != "true" {
		t.Error("MC_NOTIFY deve valer true no template")
	}
}
