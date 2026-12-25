package core

import (
	"strings"
)

type BinStatus struct {
	Name  string
	Path  string
	Found bool
}

// checkBinaries verifica a disponibilidade de cada binário (sem duplicatas, na ordem informada).
func CheckBinaries(names []string, lookPath func(string) (string, error)) []BinStatus {
	seen := map[string]bool{}
	var res []BinStatus
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		path, err := lookPath(n)
		res = append(res, BinStatus{Name: n, Path: path, Found: err == nil})
	}
	return res
}
