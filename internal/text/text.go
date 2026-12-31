// Package text normalizes spoken Spanish so phrases match however Alexa transcribes them.
package text

import (
	"regexp"
	"strings"
)

var fold = strings.NewReplacer(
	"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
	"à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a", "ç", "c", "è", "e", "ê", "e", "ë", "e", "ì", "i", "î", "i", "ï", "i",
	"ò", "o", "ô", "o", "ö", "o", "õ", "o", "ù", "u", "û", "u", "ø", "o", "Å", "a", "Ö", "o", "Ç", "c", "È", "e", "À", "a",
	"Á", "a", "É", "e", "Í", "i", "Ó", "o", "Ú", "u", "Ü", "u", "Ñ", "n",
)

// Normalize lowercases, drops accents and punctuation and collapses spaces.
func Normalize(s string) string {
	s = strings.ToLower(fold.Replace(s))
	var b strings.Builder
	space := true
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// Tokens is Normalize split into words.
func Tokens(s string) []string {
	return strings.Fields(Normalize(s))
}

// Speakable trims a reply for text-to-speech: no markdown symbols, at most max runes.
func Speakable(s string, max int) string {
	s = strings.NewReplacer("*", "", "`", "", "#", "", "_", " ", "\r", "").Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max])
	if i := strings.LastIndexAny(cut, ".!?"); i > max/2 {
		return cut[:i+1]
	}
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}
	return cut + "…"
}

// Caller removes the assistant's name when the person is calling it ("Nina, pon una
// película"), and leaves it when it is part of the order ("mándale un correo a Nina").
type Caller struct{ start, end, about *regexp.Regexp }

var vowels = strings.NewReplacer("a", "[aá]", "e", "[eé]", "i", "[ií]", "o", "[oó]", "u", "[uúü]")

// NewCaller takes the name and any other way in which Alexa happens to write it.
func NewCaller(names ...string) *Caller {
	var alt []string
	for _, n := range names {
		if n = Normalize(n); n != "" {
			alt = append(alt, vowels.Replace(strings.ReplaceAll(n, " ", `\s+`)))
		}
	}
	if len(alt) == 0 {
		return nil
	}
	n := "(?:" + strings.Join(alt, "|") + ")"
	return &Caller{
		start: regexp.MustCompile(`(?i)^[\s,.¡!¿]*(?:(?:oye|hola|hey|ey|ya|a ver)[\s,]+)?` + n + `(?:[\s,.:;!?]+|$)`),
		end:   regexp.MustCompile(`(?i)[\s,]+` + n + `[\s.!?]*$`),
		about: regexp.MustCompile(`(?i)(?:^|\s)(?:de|a|con|para|en|el|la|como|sobre|se llama|proyecto|servicio)\s+` + n + `[\s.!?]*$`),
	}
}

func (c *Caller) Strip(s string) string {
	if c == nil {
		return strings.TrimSpace(s)
	}
	s = strings.TrimSpace(c.start.ReplaceAllString(s, ""))
	if !c.about.MatchString(s) {
		s = strings.TrimSpace(c.end.ReplaceAllString(s, ""))
	}
	return s
}
