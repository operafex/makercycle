package projectsetup

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type lineResult struct {
	line string
	err  error
}

// pendingReads guarda a leitura que ficou em aberto após um timeout, por reader.
var (
	pendingMu    sync.Mutex
	pendingReads = map[*bufio.Reader]chan lineResult{}
)

// promptWithTimeout lê uma linha de os.Stdin com timeout. ok=false em timeout ou EOF sem texto.
func PromptWithTimeout(prompt string, timeout time.Duration) (string, bool) {
	return PromptWithTimeoutFrom(bufio.NewReader(os.Stdin), os.Stdout, prompt, timeout)
}

// PromptWithTimeoutFrom é PromptWithTimeout sobre um reader/writer explícitos. Em timeout a leitura fica
// pendente e a próxima chamada no mesmo reader a aproveita, sem abrir outra goroutine.
func PromptWithTimeoutFrom(reader *bufio.Reader, out io.Writer, prompt string, timeout time.Duration) (string, bool) {
	if timeout <= 0 {
		timeout = DefaultPromptTimeout
	}
	if out != nil {
		fmt.Fprint(out, prompt)
	}

	pendingMu.Lock()
	ch := pendingReads[reader]
	delete(pendingReads, reader)
	pendingMu.Unlock()
	if ch == nil {
		ch = make(chan lineResult, 1)
		go func(ch chan<- lineResult) {
			line, err := reader.ReadString('\n')
			ch <- lineResult{line, err}
		}(ch)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		t := strings.TrimSpace(r.line)
		if r.err != nil && t == "" {
			return "", false
		}
		return t, true
	case <-timer.C:
		pendingMu.Lock()
		pendingReads[reader] = ch
		pendingMu.Unlock()
		return "", false
	}
}

// AskOutcome diz como terminou uma pergunta feita por AskValid.
type AskOutcome int

const (
	AskAnswered  AskOutcome = iota // resposta válida
	AskNoAnswer                    // EOF ou timeout
	AskExhausted                   // três respostas inválidas
)

const askAttempts = 3

// AskValid pergunta até três vezes enquanto a resposta for inválida. Sem resposta válida devolve "":
// quem chama aplica o padrão e informa qual foi.
func AskValid(reader *bufio.Reader, out io.Writer, prompt, options string, timeout time.Duration, valid func(string) bool) (string, AskOutcome) {
	for i := 0; i < askAttempts; i++ {
		answer, ok := PromptWithTimeoutFrom(reader, out, prompt, timeout)
		if !ok {
			fmt.Fprintln(out)
			return "", AskNoAnswer
		}
		if valid(answer) {
			return answer, AskAnswered
		}
		fmt.Fprintf(out, "[AVISO] Resposta inválida %q: opções válidas: %s\n", answer, options)
	}
	return "", AskExhausted
}

// UpdateProjectEnv grava o project.env só quando algum valor muda ou a chave não existe, e devolve as
// chaves alteradas em ordem alfabética.
func UpdateProjectEnv(path string, updates map[string]string) ([]string, error) {
	current := map[string]string{}
	if IsFile(path) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("lendo %s: %w", path, err)
		}
		current = ParseEnvContent(string(data))
	}
	var changed []string
	for k, v := range updates {
		if old, ok := current[k]; !ok || old != v {
			changed = append(changed, k)
		}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	sort.Strings(changed)
	only := make(map[string]string, len(changed))
	for _, k := range changed {
		only[k] = updates[k]
	}
	if err := WriteProjectEnv(path, only); err != nil {
		return nil, err
	}
	return changed, nil
}
