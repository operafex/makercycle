package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/telemetry"
)

// Carimbo do índice documental (PRD 3 v1.1, G3): SHA-256 do conteúdo dos .md monitorados. Reindexa só
// quando muda e nunca se mistura com o carimbo do CodeGraph (graphIndexStampPath).

// knowledgeMonitoredFiles lista, relativo ao diretório corrente, os .md do escopo documental que são
// arquivos regulares (symlinks ficam de fora). Pastas ausentes não são erro.
func knowledgeMonitoredFiles(docsDir string) ([]string, error) {
	docs := normalizeDocsDir(docsDir)
	candidates := []string{telemetry.MDPath, recentFailuresPath}
	for _, dir := range []string{"", docs, docs + "/references", docs + "/demands"} {
		readDir := dir
		if readDir == "" {
			readDir = "."
		}
		entries, err := os.ReadDir(readDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		for _, e := range entries {
			if dir == "" {
				candidates = append(candidates, e.Name())
			} else {
				candidates = append(candidates, path.Join(dir, e.Name()))
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range candidates {
		if seen[p] || !isKnowledgeScopePath(p, docsDir) {
			continue
		}
		seen[p] = true
		info, err := os.Lstat(filepath.FromSlash(p))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		if info.Mode().IsRegular() {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out, nil
}

// computeKnowledgeStamp devolve "sha256:<64 hex>" sobre caminho + hash do conteúdo (não do mtime).
func computeKnowledgeStamp(files []string) (string, error) {
	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	outer := sha256.New()
	for _, f := range sorted {
		data, err := os.ReadFile(filepath.FromSlash(f))
		if err != nil {
			return "", fmt.Errorf("lendo %s para o carimbo: %w", f, err)
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(outer, "%s\x00%s\n", f, hex.EncodeToString(sum[:]))
	}
	return "sha256:" + hex.EncodeToString(outer.Sum(nil)), nil
}

func readKnowledgeStamp(p string) string {
	data, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func writeKnowledgeStamp(p, stamp string) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return core.WriteFileAtomic(p, []byte(stamp+"\n"), 0o644)
}

func knowledgeIndexFresh(stored, current string) bool {
	return current != "" && strings.TrimSpace(stored) == current
}
