package testutil

import "path/filepath"

func EventsCSVPath() string { return filepath.Join(".makercycle", "telemetry", "events.csv") }

func RunsCSVPath() string { return filepath.Join(".makercycle", "telemetry", "runs.csv") }
