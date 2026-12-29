package compare

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/operafex/makercycle/internal/projectsetup"
)

const (
	logMaxLines  = 200
	logTailLines = logMaxLines - 3 // sobram a linha do comando, a do código e uma folga
	logMaxLine   = 4096
)

var (
	simNameRe   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
	directionRe = regexp.MustCompile(`\s*\((?i:melhor):\s*([^)]*)\)\s*$`)
)

// ParseSimulations lê -sim ou, na ausência dele, os itens da seção "## Simulações".
func ParseSimulations(flags []string, section string, max int) ([]Simulation, error) {
	items := flags
	if len(items) == 0 {
		for _, line := range strings.Split(section, "\n") {
			if m := listItemRe.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil {
				items = append(items, m[1])
			}
		}
	}
	if len(items) > max {
		return nil, fmt.Errorf("no máximo %d simulações (recebidas: %d)", max, len(items))
	}
	seen := map[string]bool{}
	var out []Simulation
	for _, raw := range items {
		name, command, ok := strings.Cut(raw, ":")
		name, command = strings.Trim(strings.TrimSpace(name), "`*"), strings.TrimSpace(command)
		sim := Simulation{Name: name}
		if m := directionRe.FindStringSubmatch(command); m != nil {
			sim.Better = strings.ToLower(strings.TrimSpace(m[1]))
			command = strings.TrimSpace(command[:len(command)-len(m[0])])
			if sim.Better != "menor" && sim.Better != "maior" {
				return nil, fmt.Errorf("simulação %s: use (melhor: menor) ou (melhor: maior)", name)
			}
		}
		if len(command) > 1 && strings.HasPrefix(command, "`") && strings.HasSuffix(command, "`") {
			command = strings.Trim(command, "`")
		}
		switch {
		case !ok || command == "":
			return nil, fmt.Errorf("simulação %q: use \"<nome>: <comando>\"", raw)
		case !simNameRe.MatchString(name) || name == "." || name == "..":
			return nil, fmt.Errorf("simulação com nome inválido: %q", name)
		case seen[strings.ToLower(name)]:
			return nil, fmt.Errorf("simulação repetida: %q", name)
		}
		seen[strings.ToLower(name)] = true
		sim.Command = command
		out = append(out, sim)
	}
	return out, nil
}

func parseMetricLine(line string, into map[string]float64) {
	rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "METRIC ")
	if !ok {
		return
	}
	name, value, ok := strings.Cut(rest, "=")
	name = strings.TrimSpace(name)
	v, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if ok && err == nil && name != "" && !math.IsNaN(v) && !math.IsInf(v, 0) {
		into[name] = v
	}
}

// ParseMetrics lê as linhas "METRIC <nome>=<número>".
func ParseMetrics(stdout string) map[string]float64 {
	m := map[string]float64{}
	for _, line := range strings.Split(stdout, "\n") {
		parseMetricLine(line, m)
	}
	return m
}

// FilteredEnv remove do ambiente as chaves de provedores e os nomes definidos nos secrets.env.
func FilteredEnv(environ, secretNames []string) []string {
	drop := map[string]bool{}
	for _, n := range append(append([]string{}, projectsetup.SecretKeyNames()...), secretNames...) {
		drop[n] = true
	}
	var out []string
	for _, kv := range environ {
		if name, _, _ := strings.Cut(kv, "="); !drop[name] {
			out = append(out, kv)
		}
	}
	return out
}

// tail guarda só o fim da saída e lê as métricas do stdout inteiro, linha a linha.
type tail struct {
	mu      sync.Mutex
	lines   []string
	metrics map[string]float64
}

func (t *tail) add(line string, stdout bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if stdout {
		parseMetricLine(line, t.metrics)
	}
	if len(t.lines) == logTailLines {
		t.lines = append(t.lines[:0], t.lines[1:]...)
	}
	t.lines = append(t.lines, line)
}

type lineWriter struct {
	t      *tail
	stdout bool
	buf    []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		chunk := p
		if i >= 0 {
			chunk = p[:i]
		}
		if room := logMaxLine - len(w.buf); room > 0 {
			w.buf = append(w.buf, chunk[:min(room, len(chunk))]...)
		}
		if i < 0 {
			break
		}
		w.flush()
		p = p[i+1:]
	}
	return n, nil
}

func (w *lineWriter) flush() {
	w.t.add(string(w.buf), w.stdout)
	w.buf = w.buf[:0]
}

// RunCheck roda um comando do usuário em dir, com timeout, e acrescenta o fim da saída a logPath.
func RunCheck(ctx context.Context, dir, name, command string, env []string, timeout time.Duration, logPath string) (CheckResult, error) {
	res := CheckResult{Name: name, Command: command}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	t := &tail{metrics: map[string]float64{}}
	stdout, stderr := &lineWriter{t: t, stdout: true}, &lineWriter{t: t}
	cmd := exec.CommandContext(runCtx, "sh", "-c", command)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, stdout, stderr
	cmd.WaitDelay = 500 * time.Millisecond
	setProcessGroup(cmd)
	cmd.Cancel = func() error { return killProcessGroup(cmd) }

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return res, fmt.Errorf("executando %s: %w", name, err)
	}
	err := cmd.Wait()
	_ = killProcessGroup(cmd) // nenhum processo em segundo plano disputa a máquina com a próxima alternativa
	res.Seconds = time.Since(start).Seconds()
	for _, w := range []*lineWriter{stdout, stderr} {
		if len(w.buf) > 0 {
			w.flush()
		}
	}
	res.ExitCode = cmd.ProcessState.ExitCode()
	res.TimedOut = errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
	if res.TimedOut && res.ExitCode == 0 {
		res.ExitCode = -1
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) && !errors.Is(err, exec.ErrWaitDelay) && runCtx.Err() == nil {
		return res, fmt.Errorf("executando %s: %w", name, err)
	}
	if len(t.metrics) > 0 {
		res.Metrics = t.metrics
	}

	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return res, err
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return res, err
	}
	block := fmt.Sprintf("$ %s\n", strings.ReplaceAll(command, "\n", " "))
	if len(t.lines) > 0 {
		block += strings.Join(t.lines, "\n") + "\n"
	}
	block += fmt.Sprintf("[código %d em %.1f s]\n", res.ExitCode, res.Seconds)
	if _, err := f.WriteString(block); err != nil {
		_ = f.Close()
		return res, err
	}
	return res, f.Close()
}
