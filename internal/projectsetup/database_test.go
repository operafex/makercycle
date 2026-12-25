package projectsetup

import (
	"bufio"
	"bytes"
	"io"
	"testing"
	"time"
)

// PT-H1: o timeout padrão é uma variável de pacote de 3 minutos (substituível nos testes).
func TestDefaultPromptTimeoutIsThreeMinutesVar(t *testing.T) {
	if DefaultPromptTimeout != 3*time.Minute {
		t.Fatalf("defaultPromptTimeout = %v, want 3m", DefaultPromptTimeout)
	}
	orig := DefaultPromptTimeout
	DefaultPromptTimeout = time.Millisecond // compila apenas se for var
	DefaultPromptTimeout = orig
}

// PT-R1: sem resposta dentro do timeout devolve ("", false) logo após o prazo.
func TestPromptWithTimeoutFromTimesOut(t *testing.T) {
	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close() }) // libera a goroutine de leitura pendente
	var out bytes.Buffer
	start := time.Now()
	got, ok := PromptWithTimeoutFrom(bufio.NewReader(pr), &out, "? ", 50*time.Millisecond)
	el := time.Since(start)
	if got != "" || ok {
		t.Errorf("got=%q ok=%v, want \"\" false", got, ok)
	}
	if el < 50*time.Millisecond || el > 2*time.Second {
		t.Errorf("timeout de 50ms levou %v", el)
	}
}

// PT-E4: timeout <= 0 usa defaultPromptTimeout.
func TestPromptWithTimeoutFromNonPositiveUsesDefault(t *testing.T) {
	orig := DefaultPromptTimeout
	DefaultPromptTimeout = 50 * time.Millisecond
	t.Cleanup(func() { DefaultPromptTimeout = orig })
	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close() })
	start := time.Now()
	if _, ok := PromptWithTimeoutFrom(bufio.NewReader(pr), io.Discard, "? ", 0); ok {
		t.Error("sem resposta deve devolver ok=false")
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Errorf("timeout 0 deveria cair no padrão de 50ms, levou %v", el)
	}
}

// DB-H1: fallback por contexto — SQLite para CLIs/ferramentas locais, PostgreSQL para APIs/web/full-stack.
func TestAutoSelectDatabase(t *testing.T) {
	cases := []struct{ stack, ctx, want string }{
		{"", "", "SQLite"},
		{"Go", "", "SQLite"},
		{"Go", "CLI de linha de comando local", "SQLite"},
		{"Rust", "ferramenta local que processa rapidamente arquivos", "SQLite"}, // "rapidamente" não é "api"
		{"Node.js / TypeScript (Backend API)", "", "PostgreSQL"},
		{"Node.js / TypeScript (Frontend)", "", "PostgreSQL"},
		{"Python", "criar uma API REST de pedidos", "PostgreSQL"},
		{"Go", "serviço web de pagamentos", "PostgreSQL"},
		{"Go", "Servidor HTTP com endpoints", "PostgreSQL"},
		{"Ruby on Rails", "", "PostgreSQL"},
		{"Personalizado", "aplicação full-stack", "PostgreSQL"},
	}
	for _, c := range cases {
		if got := autoSelectDatabase(c.stack, c.ctx); got != c.want {
			t.Errorf("autoSelectDatabase(%q, %q) = %q, want %q", c.stack, c.ctx, got, c.want)
		}
	}
}

// DB-H2: palavras de persistência da referência, sem diferenciar maiúsculas.
func TestDemandMentionsPersistence(t *testing.T) {
	for _, s := range []string{
		"criar banco de usuários", "add database layer", "nova tabela de pedidos", "write a migration",
		"camada de persistência", "camada de persistencia", "CRUD de clientes", "alterar o Schema",
		"UserRepository em Go", "novo Repositório de pedidos",
	} {
		if !demandMentionsPersistence(s) {
			t.Errorf("demandMentionsPersistence(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "adicionar flag -version", "melhorar o spinner do console"} {
		if demandMentionsPersistence(s) {
			t.Errorf("demandMentionsPersistence(%q) = true, want false", s)
		}
	}
}

// DB-H3: gatilhos do -setup (projeto novo OU MC_DATABASE indefinido) e do -task (vazio E demanda de persistência).
func TestShouldPromptDatabase(t *testing.T) {
	setup := []struct {
		greenfield bool
		db         string
		want       bool
	}{
		{true, "PostgreSQL", true}, {true, "", true}, {false, "", true}, {false, "   ", true}, {false, "SQLite", false},
	}
	for _, c := range setup {
		if got := ShouldPromptDatabaseOnSetup(c.greenfield, c.db); got != c.want {
			t.Errorf("shouldPromptDatabaseOnSetup(%v, %q) = %v, want %v", c.greenfield, c.db, got, c.want)
		}
	}
	task := []struct {
		db, task string
		want     bool
	}{
		{"", "criar tabela de pedidos", true}, {"  ", "CRUD de clientes", true},
		{"SQLite", "criar tabela de pedidos", false}, {"", "adicionar flag -version", false},
	}
	for _, c := range task {
		if got := ShouldPromptDatabaseOnTask(c.db, c.task); got != c.want {
			t.Errorf("shouldPromptDatabaseOnTask(%q, %q) = %v, want %v", c.db, c.task, got, c.want)
		}
	}
}

// DB-H5: contexto injetado nos prompts dos agentes.
func TestWithDatabaseContext(t *testing.T) {
	if got := WithDatabaseContext("P.", ""); got != "P." {
		t.Errorf("sem banco o prompt não muda: %q", got)
	}
	if got := WithDatabaseContext("P.", "  "); got != "P." {
		t.Errorf("banco em branco não muda o prompt: %q", got)
	}
	if got, want := WithDatabaseContext("P.", "SQLite"), "P. Banco de dados do projeto (MC_DATABASE): SQLite."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
