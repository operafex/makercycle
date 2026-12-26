package manualreview

import (
	"github.com/operafex/makercycle/internal/core"
)

// scoutRunner abstrai runScoutAgent para testes.
type ScoutRunner func(scout core.AgentBinding, docsDir, existingDocs, detectedName string, jsonMetrics bool) (core.TokenStats, error)
