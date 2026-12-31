package watch

import (
	"math"
	"strconv"
	"strings"
)

// integer reads a number the model may have written as text, within limits.
func integer(v any, lo, hi int) (int, bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case string:
		p, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0, false
		}
		f = p
	default:
		return 0, false
	}
	if math.IsNaN(f) {
		return 0, false
	}
	return int(math.Round(max(float64(lo), min(float64(hi), f)))), true
}

func words(v any, n int) string {
	s, _ := v.(string)
	return clip(strings.TrimSpace(s), n)
}

// clean turns the model's answer into an Action, checking every field: whatever it says, it
// can only ask for these actions, within these limits. nil means the answer is no use.
func clean(m map[string]any) *Action {
	do, _ := m["do"].(string)
	a := &Action{Do: do}
	switch do {
	case "pause", "play", "episode", "back", "what", "next", "other":
		return a
	case "watch", "search":
		a.Q, a.Alt, a.Site = words(m["q"], 120), words(m["alt"], 120), Netflix
		if m["site"] == YouTube {
			a.Site = YouTube
		}
		a.Exact = m["exact"] == true
		if a.Q != "" {
			return a
		}
	case "pick":
		if n, ok := integer(m["n"], 1, 24); ok {
			a.N = n
			return a
		}
	case "about":
		a.N, _ = integer(m["n"], 0, 24)
		return a
	case "skip":
		if n, ok := integer(m["secs"], -4*3600, 4*3600); ok && n != 0 {
			a.N = n
			return a
		}
	case "volume":
		if n, ok := integer(m["to"], 0, 100); ok {
			a.N = n
			return a
		}
		if n, ok := integer(m["by"], -100, 100); ok && n != 0 {
			a.N, a.Rel = n, true
			return a
		}
	case "full":
		a.On = m["on"] != false
		return a
	case "chat":
		if a.Say = words(m["say"], 400); a.Say != "" {
			return a
		}
	}
	return nil
}
