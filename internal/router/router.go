// Package router picks the fixed command an utterance asks for, if any.
package router

import (
	"github.com/chsotelo/echo-dot-custom/internal/config"
	"github.com/chsotelo/echo-dot-custom/internal/text"
)

// Find returns the command whose phrase best matches the utterance, or nil.
// A phrase matches when every one of its words is in the utterance, in any order;
// the phrase with the most words wins, so "pausa netflix" beats "pausa".
func Find(cmds []config.Command, utterance string) *config.Command {
	have := map[string]bool{}
	for _, t := range text.Tokens(utterance) {
		have[t] = true
	}
	var best *config.Command
	bestScore := 0
	for i := range cmds {
		for _, p := range cmds[i].Phrases {
			words := text.Tokens(p)
			if len(words) == 0 || len(words) <= bestScore {
				continue
			}
			ok := true
			for _, w := range words {
				if !have[w] {
					ok = false
					break
				}
			}
			if ok {
				best, bestScore = &cmds[i], len(words)
			}
		}
	}
	return best
}
