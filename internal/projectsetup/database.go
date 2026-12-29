package projectsetup

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/runlog"
)

// defaultPromptTimeout é o tempo máximo de espera por uma resposta interativa (var para testes rápidos).
var DefaultPromptTimeout = 3 * time.Minute

const (
	DatabaseMenuTitle = "Qual banco de dados o projeto deve usar?"
	DatabaseNone      = "Nenhum"
)

var databaseOptions = []string{"PostgreSQL", "SQLite", "MySQL/MariaDB", "MongoDB", "Personalizado", "Sem banco / Decidir depois"}

var persistenceKeywords = []string{"banco", "database", "tabela", "migration", "persistência", "persistencia", "crud", "schema", "repository", "repositório"}

var webContextRe = regexp.MustCompile(`(?i)\b(apis?|web|https?|rest|graphql|grpc|backend|frontend|full-?stack|servidor|server|servi[cç]os?|saas|site|rails|django|flask|fastapi|express|nestjs|next\.?js)\b`)

// autoSelectDatabase decide o banco pelo contexto: PostgreSQL para API/web/full-stack, senão SQLite.
func autoSelectDatabase(stackName, context string) string {
	if webContextRe.MatchString(stackName + " " + context) {
		return "PostgreSQL"
	}
	return "SQLite"
}

// demandMentionsPersistence informa se a demanda cita persistência de dados.
func demandMentionsPersistence(task string) bool {
	lower := strings.ToLower(task)
	for _, kw := range persistenceKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func ShouldPromptDatabaseOnTask(currentDB, task string) bool {
	return strings.TrimSpace(currentDB) == "" && demandMentionsPersistence(task)
}

// currentDatabase devolve MC_DATABASE: ambiente real > project.env. Vazio se indefinido.
func CurrentDatabase(envPath string, getenv func(string) string) string {
	if getenv != nil {
		if v := strings.TrimSpace(getenv("MC_DATABASE")); v != "" {
			return v
		}
	}
	data, err := os.ReadFile(envPath)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(ParseEnvContent(string(data))["MC_DATABASE"])
}

// withDatabaseContext anexa o banco de dados do projeto ao prompt do agente (sem banco, não altera nada).
func WithDatabaseContext(prompt, database string) string {
	db := strings.TrimSpace(database)
	if db == "" {
		return prompt
	}
	return prompt + fmt.Sprintf(" Banco de dados do projeto (MC_DATABASE): %s.", db)
}

// chooseDatabase pergunta o banco de dados (com timeout), decide automaticamente quando não há resposta
// utilizável e persiste a decisão em MC_DATABASE.
func ChooseDatabase(reader *bufio.Reader, out io.Writer, envPath, stackName, context string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = DefaultPromptTimeout
	}
	fmt.Fprintf(out, "\n%s\n", DatabaseMenuTitle)
	for i, opt := range databaseOptions {
		fmt.Fprintf(out, "  [%d] %s\n", i+1, opt)
	}
	answer, ok := PromptWithTimeoutFrom(reader, out,
		fmt.Sprintf("Escolha uma opção (1-6) [sem resposta em %s = decisão automática]: ", timeout), timeout)

	db, reason := "", ""
	switch {
	case !ok:
		reason = fmt.Sprintf("sem resposta em %s", timeout)
	case answer == "1", answer == "2", answer == "3", answer == "4":
		db = databaseOptions[answer[0]-'1']
	case answer == "6":
		db = DatabaseNone
	case answer == "5":
		name, nameOK := PromptWithTimeoutFrom(reader, out, "Nome do banco de dados: ", timeout)
		if nameOK && name != "" {
			db = name
		} else {
			reason = "banco personalizado sem nome"
		}
	case answer == "":
		reason = "nenhuma opção escolhida"
	default:
		reason = fmt.Sprintf("opção inválida %q", answer)
	}

	if db == "" {
		db = autoSelectDatabase(stackName, context)
		fmt.Fprintf(out, "\n[AVISO] %s: banco de dados decidido automaticamente pelo contexto: %s\n", reason, db)
		runlog.LogEvent("AVISO: %s: banco de dados decidido automaticamente pelo contexto: %s", reason, db)
	}

	if err := WriteProjectEnv(envPath, map[string]string{"MC_DATABASE": db}); err != nil {
		return db, err
	}
	fmt.Fprintf(out, "[DB] Banco de dados salvo em %s: %s\n", envPath, db)
	return db, nil
}

// databaseFlags são os valores de -db, na ordem exibida ao usuário, com o rótulo usado em textos.
var databaseFlags = []struct{ name, value, label string }{
	{"postgres", "postgres", "PostgreSQL"},
	{"sqlite", "sqlite", "SQLite"},
	{"mysql", "mysql", "MySQL/MariaDB"},
	{"mongodb", "mongodb", "MongoDB"},
	{"none", DatabaseNone, DatabaseNone},
}

// DatabaseFlagNames devolve os valores aceitos por -db.
func DatabaseFlagNames() []string {
	names := make([]string, len(databaseFlags))
	for i, f := range databaseFlags {
		names[i] = f.name
	}
	return names
}

// DatabaseByFlag devolve o valor de MC_DATABASE correspondente a uma opção de -db.
func DatabaseByFlag(name string) (string, bool) {
	for _, f := range databaseFlags {
		if f.name == name {
			return f.value, true
		}
	}
	return "", false
}

// DatabaseLabel devolve o rótulo de exibição; bancos desconhecidos (personalizados) ficam como estão.
func DatabaseLabel(value string) string {
	for _, f := range databaseFlags {
		if f.value == value {
			return f.label
		}
	}
	return value
}

// DecideDatabase escolhe o banco pelo contexto, sem perguntar, e grava MC_DATABASE.
func DecideDatabase(out io.Writer, envPath, stackName string) (string, error) {
	db := autoSelectDatabase(stackName, "")
	fmt.Fprintf(out, "[AVISO] Banco de dados decidido automaticamente pelo contexto: %s\n", db)
	runlog.LogEvent("AVISO: banco de dados decidido automaticamente pelo contexto: %s", db)
	if _, err := UpdateProjectEnv(envPath, map[string]string{"MC_DATABASE": db}); err != nil {
		return db, err
	}
	return db, nil
}
