package watch

import (
	"net/url"
	"regexp"
	"strings"
)

var reUnsayable = regexp.MustCompile(`[^\p{L}\p{N}\s.,:¿?¡!'-]`)

// short makes a title fit to be read aloud.
func short(title string) string {
	w := strings.Fields(reUnsayable.ReplaceAllString(title, " "))
	return strings.Join(w[:min(12, len(w))], " ")
}

func listed(l []Item) string {
	var out []string
	for i, r := range l[:min(3, len(l))] {
		out = append(out, []string{"uno", "dos", "tres"}[i]+", "+short(r.Title))
	}
	return strings.Join(out, "; ")
}

// closest finds the title most like q or its other name.
func closest(l []Item, q, alt string) (best int, score float64) {
	for i, r := range l {
		s := Score(q, r.Title)
		if alt != "" {
			s = max(s, Score(alt, r.Title))
		}
		if s > score {
			best, score = i, s
		}
	}
	return best, score
}

// first returns l with item i moved to the front.
func first(l []Item, i int) []Item {
	out := append(make([]Item, 0, len(l)), l[i])
	return append(append(out, l[:i]...), l[i+1:]...)
}

// queryEscape writes spaces as %20, which Netflix gives back as they were.
func queryEscape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

func videoID(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Query().Get("v")
}
