package projectsetup

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R3.6 e R3.9 — perguntas que repetem em vez de abortar e escrita idempotente (AV-*)
// ---------------------------------------------------------------------------

func avYesNo(a string) bool { return a == "s" || a == "n" }

// AV-H1/X1/E1: resposta inválida repete a pergunta com as opções; três inválidas esgotam; EOF é "sem resposta".
func TestAskValid(t *testing.T) {
	cases := []struct {
		name, input, answer string
		outcome             AskOutcome
		prompts             int
	}{
		{"válida", "s\n", "s", AskAnswered, 1},
		{"aparada", "  n \n", "n", AskAnswered, 1},
		{"inválida e depois válida", "zzz\ns\n", "s", AskAnswered, 2},
		{"duas inválidas e depois válida", "zzz\nzzz\nn\n", "n", AskAnswered, 3},
		{"três inválidas", "zzz\nzzz\nzzz\ns\n", "", AskExhausted, 3},
		{"EOF", "", "", AskNoAnswer, 1},
		{"inválida e EOF", "zzz\n", "", AskNoAnswer, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			got, outcome := AskValid(strReader(tc.input), &out, "Pergunta? ", "s ou n", time.Second, avYesNo)
			if got != tc.answer || outcome != tc.outcome {
				t.Errorf("AskValid = (%q, %v); want (%q, %v)", got, outcome, tc.answer, tc.outcome)
			}
			if n := strings.Count(out.String(), "Pergunta? "); n != tc.prompts {
				t.Errorf("a pergunta apareceu %d vez(es); want %d\n%s", n, tc.prompts, out.String())
			}
			if strings.Contains(tc.input, "zzz") && (!strings.Contains(out.String(), "zzz") || !strings.Contains(out.String(), "s ou n")) {
				t.Errorf("o aviso deve citar a resposta e as opções válidas:\n%s", out.String())
			}
		})
	}
}

// AV-E2: depois de um timeout, a próxima pergunta no mesmo reader aproveita a leitura pendente
// (sem duas goroutines lendo o mesmo bufio.Reader; o -race acusa se houver).
func TestPromptAfterTimeoutReusesPendingRead(t *testing.T) {
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close(); _ = r.Close() })
	reader := bufio.NewReader(r)
	if _, ok := PromptWithTimeoutFrom(reader, io.Discard, "1? ", 30*time.Millisecond); ok {
		t.Fatal("sem entrada, a primeira pergunta deve expirar")
	}
	go func() { _, _ = io.WriteString(w, "go\nrust\n") }()
	for i, want := range []string{"go", "rust"} {
		if got, ok := PromptWithTimeoutFrom(reader, io.Discard, "2? ", 5*time.Second); !ok || got != want {
			t.Errorf("resposta %d = (%q, %v); want %q", i+1, got, ok, want)
		}
	}
}

// AV-H2: só grava quando algum valor muda; sem mudança o arquivo fica idêntico byte a byte.
func TestUpdateProjectEnvOnlyWritesChanges(t *testing.T) {
	const initial = "# meu comentário\nMC_DOCS_DIR=docs\nMC_STACK_NAME='Go'\n\nMINHA=1\n"
	p := testutil.WriteEnv(t, initial)
	changed, err := UpdateProjectEnv(p, map[string]string{"MC_DOCS_DIR": "docs", "MC_STACK_NAME": "Go"})
	if err != nil || len(changed) != 0 {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if got := testutil.ReadString(t, p); got != initial {
		t.Errorf("sem mudança o arquivo deve ficar idêntico:\n%s", got)
	}
	changed, err = UpdateProjectEnv(p, map[string]string{"MC_STACK_NAME": "Rust", "MC_DOCS_DIR": "docs", "MC_FORBIDDEN_PATHS": ""})
	if err != nil || strings.Join(changed, ",") != "MC_FORBIDDEN_PATHS,MC_STACK_NAME" {
		t.Fatalf("changed=%v err=%v; want as chaves alteradas em ordem", changed, err)
	}
	got := testutil.ReadString(t, p)
	for _, s := range []string{"# meu comentário\nMC_DOCS_DIR=docs\n", "MC_STACK_NAME=\"Rust\"\n", "\nMINHA=1\n", "MC_FORBIDDEN_PATHS=\"\"\n"} {
		if !strings.Contains(got, s) {
			t.Errorf("project.env sem %q:\n%s", s, got)
		}
	}
	if _, err := UpdateProjectEnv(t.TempDir(), map[string]string{"MC_X": "1"}); err == nil {
		t.Error("falha real de gravação deve ser erro")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
}
