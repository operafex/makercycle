package compare

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// ResolveSettings lê as chaves MC_COMPARE_*.
func ResolveSettings(getenv func(string) string) (Settings, error) {
	s := Settings{MaxAlternatives: 4, MinMargin: 5, Final: true, Detect: true, MaxSimulations: 5, SimTimeout: 10 * time.Minute, AllowCombination: true}
	var failure error
	read := func(key string, parse func(string) bool) {
		if v := strings.TrimSpace(getenv(key)); v != "" && !parse(v) && failure == nil {
			failure = fmt.Errorf("%s inválido: %q", key, v)
		}
	}
	integer := func(dst *int, min int) func(string) bool {
		return func(v string) bool {
			n, err := strconv.Atoi(v)
			*dst = n
			return err == nil && n >= min
		}
	}
	boolean := func(dst *bool) func(string) bool {
		return func(v string) bool {
			b, err := strconv.ParseBool(strings.ToLower(v))
			*dst = b
			return err == nil
		}
	}
	read("MC_COMPARE_MAX_ALTERNATIVES", integer(&s.MaxAlternatives, 2))
	read("MC_COMPARE_MIN_MARGIN", func(v string) bool {
		f, err := strconv.ParseFloat(v, 64)
		s.MinMargin = f
		return err == nil && f >= 0 && !math.IsInf(f, 0)
	})
	read("MC_COMPARE_CRITERIA", func(v string) bool { s.Criteria = v; return true })
	read("MC_COMPARE_FINAL", boolean(&s.Final))
	read("MC_COMPARE_DETECT", boolean(&s.Detect))
	read("MC_COMPARE_MAX_SIMULATIONS", integer(&s.MaxSimulations, 1))
	read("MC_COMPARE_SIM_TIMEOUT", func(v string) bool {
		d, err := time.ParseDuration(v)
		s.SimTimeout = d
		return err == nil && d > 0
	})
	read("MC_COMPARE_ALLOW_COMBINATION", boolean(&s.AllowCombination))
	return s, failure
}
