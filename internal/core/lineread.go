package core

import (
	"bufio"
	"errors"
	"sync"
	"time"
)

// ErrReadTimeout indica que o prazo acabou sem uma linha; a leitura continua pendente no reader.
var ErrReadTimeout = errors.New("tempo esgotado à espera de uma linha")

type lineResult struct {
	line string
	err  error
}

// pendingReads guarda a leitura que ficou em aberto após um timeout, por reader.
var (
	pendingMu    sync.Mutex
	pendingReads = map[*bufio.Reader]chan lineResult{}
)

// takePending retira do mapa a leitura pendente do reader; nil se não houver.
func takePending(reader *bufio.Reader) chan lineResult {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	ch := pendingReads[reader]
	delete(pendingReads, reader)
	return ch
}

// ReadLine lê uma linha com a semântica de reader.ReadString('\n'); se há leitura pendente no reader, espera por ela.
func ReadLine(reader *bufio.Reader) (string, error) {
	if ch := takePending(reader); ch != nil {
		r := <-ch
		return r.line, r.err
	}
	return reader.ReadString('\n')
}

// ReadLineTimeout é ReadLine com prazo. No timeout, a leitura fica pendente para a próxima chamada no mesmo reader.
func ReadLineTimeout(reader *bufio.Reader, timeout time.Duration) (string, error) {
	ch := takePending(reader)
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
		return r.line, r.err
	case <-timer.C:
		pendingMu.Lock()
		pendingReads[reader] = ch
		pendingMu.Unlock()
		return "", ErrReadTimeout
	}
}
