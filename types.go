package main

import (
	"fmt"
)

type StackConfig struct {
	Name    string
	TestCmd string
	TypeCmd string
	LintCmd string
}

type AgentBinding struct {
	Label string // rótulo da Etapa (ex.: "ETAPA 1"); nome do campo mantido por compatibilidade
	Alias string
	Bin   string
	Model string
	Skill string
	Args  string
	Stage string // nome da etapa (ex.: PLAN), usado no spinner e nos logs
}

type TokenStats struct {
	Input     int
	Output    int
	Total     int
	Estimated bool
}

func (t *TokenStats) Add(other TokenStats) {
	t.Input += other.Input
	t.Output += other.Output
	t.Total += other.Total
	if other.Estimated {
		t.Estimated = true
	}
}

func (t TokenStats) Format() string {
	prefix := ""
	if t.Estimated {
		prefix = "~"
	}
	return fmt.Sprintf("%s%d in / %s%d out (%s%d total)", prefix, t.Input, prefix, t.Output, prefix, t.Total)
}
