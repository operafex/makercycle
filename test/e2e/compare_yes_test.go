//go:build darwin || linux

package e2e

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// ---------------------------------------------------------------------------
// -yes com -compare e -decide, pelo binário real (CY-*). Sem terminal o programa nunca pergunta o custo, então a
// dispensa só é observável com um pseudoterminal na entrada padrão.
// ---------------------------------------------------------------------------

func ptyIoctl(t *testing.T, f *os.File, req uintptr, arg unsafe.Pointer) {
	t.Helper()
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, uintptr(arg)); errno != 0 {
		t.Fatalf("ioctl %#x: %v", req, errno)
	}
}

// newTTY abre um pseudoterminal com typed já digitado e devolve o lado que o programa lê.
func newTTY(t *testing.T, typed string) *os.File {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("abrindo o pseudoterminal: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })
	name := ""
	if runtime.GOOS == "darwin" {
		var buf [128]byte
		ptyIoctl(t, master, 0x20007454, nil)                     // TIOCPTYGRANT
		ptyIoctl(t, master, 0x20007452, nil)                     // TIOCPTYUNLK
		ptyIoctl(t, master, 0x40807453, unsafe.Pointer(&buf[0])) // TIOCPTYGNAME
		name = string(buf[:bytes.IndexByte(buf[:], 0)])
	} else {
		var unlock, n int32
		ptyIoctl(t, master, 0x40045431, unsafe.Pointer(&unlock)) // TIOCSPTLCK
		ptyIoctl(t, master, 0x80045430, unsafe.Pointer(&n))      // TIOCGPTN
		name = "/dev/pts/" + strconv.Itoa(int(n))
	}
	tty, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("abrindo %s: %v", name, err)
	}
	t.Cleanup(func() { _ = tty.Close() })
	if _, err := io.WriteString(master, typed); err != nil {
		t.Fatal(err)
	}
	return tty
}

const costQuestion = "Continuar? [s/N]"

// CY-H1: num terminal, o custo é perguntado (e `n` não executa nada); com -yes não há pergunta e a comparação vai até o
// ciclo final. O mesmo `n` digitado nos dois casos prova que -yes não lê a entrada.
func TestE2ECompareYesSkipsCostConfirmation(t *testing.T) {
	h := newCompareHarness(t)
	args := []string{"-task", "criar cache", "-ref", "cache.md", "-compare"}
	r := h.RunFrom(newTTY(t, "n\n"), args...)
	if r.Code != 6 || len(h.Calls()) != 0 || !strings.Contains(r.Out, costQuestion) || !strings.Contains(r.Out, "Nada foi executado") {
		t.Fatalf("sem -yes: código %d, %d chamadas\n%s", r.Code, len(h.Calls()), r.Out)
	}
	r = h.RunFrom(newTTY(t, "n\n"), append(args, "-yes")...)
	if r.Code != 0 || strings.Contains(r.Out, costQuestion) {
		t.Fatalf("com -yes: código %d\n%s", r.Code, r.Out)
	}
	if st := h.compareState(); st.Status != "done" || st.Winner != "B" || st.DecisionBy != "auto" || len(st.Alternatives) != 3 {
		t.Errorf("estado = %+v", st)
	}
	if n := len(h.CallsOf("planner")); n != 4 || h.ReadFile("entrega.txt") != "entrega\n" || h.worktrees() != 1 {
		t.Errorf("%d planejamentos (want 4), entrega %q, worktrees %d", n, h.ReadFile("entrega.txt"), h.worktrees())
	}
}

// CY-H2 e CY-X1: -decide <rótulo> -yes roda o ciclo final da escolhida; é o que permite implementar uma reprovada.
func TestE2EDecideYesRunsFinalCycle(t *testing.T) {
	for name, tc := range map[string]struct {
		label, text string
		rejected    bool
	}{
		"aprovada":  {"A", "TEXTO-DA-A", false},
		"reprovada": {"B", "TEXTO-DA-B", true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newCompareHarness(t)
			if tc.rejected {
				h.Hook("gatekeeper", `if [ "$k" = 2 ]; then echo 'DECISION: AMEND_TEST' > .makercycle/state/DECISION.md; else default_behavior; fi`)
			}
			if r := h.Run("-task", "criar cache", "-ref", "cache.md", "-compare-only", "-yes"); r.Code != 0 || h.compareState().Status != "awaiting_decision" {
				t.Fatalf("comparação: código %d\n%s", r.Code, r.Out)
			}
			before := len(h.Calls())
			if tc.rejected {
				if r := h.Run("-decide", tc.label); r.Code != 1 || len(h.Calls()) != before || !strings.Contains(r.Out, "-yes") {
					t.Fatalf("sem -yes: código %d, %d chamadas novas\n%s", r.Code, len(h.Calls())-before, r.Out)
				}
			}
			r := h.Run("-decide", tc.label, "-yes")
			if r.Code != 0 {
				t.Fatalf("-decide %s -yes: código %d\n%s", tc.label, r.Code, r.Out)
			}
			calls := h.Calls()[before:]
			var roles []string
			for _, c := range calls {
				roles = append(roles, c.Role)
			}
			if got := strings.Join(roles, ","); got != "planner,critic,maker,auditor,gatekeeper" {
				t.Fatalf("chamadas do ciclo final = %s", got)
			}
			if !strings.Contains(calls[0].Prompt, tc.text) {
				t.Errorf("o PLANNER do ciclo final não recebeu a alternativa %s", tc.label)
			}
			if st := h.compareState(); st.Status != "done" || st.DecisionBy != "user" {
				t.Errorf("estado = %+v", st)
			}
			runs := h.runs()
			if last := runs[len(runs)-1]; last["CompareRole"] != "final" || last["Alternative"] != tc.label {
				t.Errorf("última linha de runs.csv = %v", last)
			}
			if h.ReadFile("entrega.txt") != "entrega\n" {
				t.Error("a entrega do ciclo final não está no workspace principal")
			}
		})
	}
}

// CY-X2: -yes não aceita simulações vindas de arquivo: sem terminal é erro; com terminal a pergunta continua e `n` encerra.
func TestE2ECompareYesStillConfirmsFileSimulations(t *testing.T) {
	h := newCompareHarness(t)
	h.WriteFile("docs/references/cache.md", compareRef+"\n## Simulações\n\n- fumaca: touch \"$FAKE_STATE/simulou\"\n")
	args := []string{"-task", "criar cache", "-ref", "cache.md", "-compare", "-yes"}
	for name, tc := range map[string]struct {
		stdin io.Reader
		code  int
		want  string
	}{
		"sem terminal": {strings.NewReader("s\n"), 1, "não há terminal para confirmar"},
		"com terminal": {newTTY(t, "n\n"), 6, "Executar esses comandos? [s/N]"},
	} {
		r := h.RunFrom(tc.stdin, args...)
		if r.Code != tc.code || len(h.Calls()) != 0 || !strings.Contains(r.Out, tc.want) {
			t.Errorf("%s: código %d, %d chamadas; want código %d e %q\n%s", name, r.Code, len(h.Calls()), tc.code, tc.want, r.Out)
		}
	}
	if _, err := os.Stat(filepath.Join(h.Fake, "simulou")); err == nil {
		t.Error("a simulação do arquivo foi executada")
	}
}

// CY-X3: -compare -yes não exporta chaves: nem para a pasta global, nem para o ambiente das simulações, nem na saída.
func TestE2ECompareYesDoesNotExportKeys(t *testing.T) {
	h := newCompareHarness(t)
	h.WriteFile(".makercycle/config/secrets.env", "GEMINI_API_KEY=sk-sentinela-1234\n")
	r := h.RunFrom(newTTY(t, "s\n"), "-task", "criar cache", "-ref", "cache.md", "-compare-only", "-yes", "-sim", `ambiente: env > "$FAKE_STATE/env-sim"`)
	if r.Code != 0 {
		t.Fatalf("código %d\n%s", r.Code, r.Out)
	}
	env, err := os.ReadFile(filepath.Join(h.Fake, "env-sim"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"sk-sentinela-1234", "fake-key-for-tests"} {
		if strings.Contains(string(env), s) || strings.Contains(r.Out, s) {
			t.Errorf("%s chegou à simulação ou à saída", s)
		}
	}
	if _, err := os.Stat(filepath.Join(h.Home, ".makercycle", "config", "secrets.env")); !os.IsNotExist(err) {
		t.Errorf("o secrets.env global não deveria existir: %v", err)
	}
}
