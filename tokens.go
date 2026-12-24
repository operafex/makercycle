package main

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

func parseJSONUsage(raw string) (text string, stats TokenStats, hasUsage bool, ok bool) {
	var candidatePayload map[string]any
	var firstValidPayload map[string]any

	targetKeys := []string{"result", "response", "content", "text", "message", "usage", "usageMetadata"}

	for i := 0; i < len(raw); i++ {
		if raw[i] != '{' {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(raw[i:]))
		var obj map[string]any
		if err := dec.Decode(&obj); err != nil {
			continue
		}
		hasKey := false
		for _, k := range targetKeys {
			if _, exists := obj[k]; exists {
				hasKey = true
				break
			}
		}
		if hasKey {
			candidatePayload = obj
			break
		}
		if firstValidPayload == nil {
			firstValidPayload = obj
		}
		if offset := dec.InputOffset(); offset > 0 {
			i += int(offset) - 1
		}
	}

	payload := candidatePayload
	if payload == nil {
		payload = firstValidPayload
	}
	if payload == nil {
		return "", TokenStats{}, false, false
	}

	for _, key := range []string{"result", "response", "content", "text", "message"} {
		if v, isStr := payload[key].(string); isStr && v != "" {
			text = v
			break
		}
	}

	usage, isMap := payload["usage"].(map[string]any)
	if !isMap {
		usage, isMap = payload["usageMetadata"].(map[string]any)
	}
	if isMap {
		stats.Input = intFromMap(usage, "input_tokens", "prompt_tokens", "promptTokenCount")
		stats.Output = intFromMap(usage, "output_tokens", "completion_tokens", "candidatesTokenCount")
		// Claude CLI reporta o prompt em cache à parte; somá-lo reflete o consumo total de entrada.
		stats.Input += intFromMap(usage, "cache_creation_input_tokens") + intFromMap(usage, "cache_read_input_tokens")
		stats.Total = intFromMap(usage, "total_tokens", "totalTokenCount")
		if stats.Total == 0 {
			stats.Total = stats.Input + stats.Output
		}
		hasUsage = stats.Total > 0
	}

	return text, stats, hasUsage, true
}

func intFromMap(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if val, ok := m[k].(float64); ok {
			return int(val)
		}
	}
	return 0
}

var (
	tokenInRe  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_])(?:input|prompt)[_\s-]*tokens["'\s:=]+(\d{1,3}(?:,\d{3})+|\d+)`)
	tokenOutRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_])(?:output|completion|candidates)[_\s-]*tokens["'\s:=]+(\d{1,3}(?:,\d{3})+|\d+)`)
)

func extractOrEstimateTokens(prompt, output string) TokenStats {
	mIn := tokenInRe.FindStringSubmatch(output)
	mOut := tokenOutRe.FindStringSubmatch(output)
	if mIn != nil && mOut != nil {
		inVal, errIn := strconv.Atoi(strings.ReplaceAll(mIn[1], ",", ""))
		outVal, errOut := strconv.Atoi(strings.ReplaceAll(mOut[1], ",", ""))
		if errIn == nil && errOut == nil {
			return TokenStats{Input: inVal, Output: outVal, Total: inVal + outVal, Estimated: false}
		}
	}

	estIn := (len(prompt) / 4) + 1200
	estOut := len(output) / 4
	return TokenStats{
		Input:     estIn,
		Output:    estOut,
		Total:     estIn + estOut,
		Estimated: true,
	}
}
