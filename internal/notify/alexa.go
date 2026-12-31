package notify

import (
	"context"

	"github.com/chsotelo/butaca/internal/alexa"
	"github.com/chsotelo/butaca/internal/text"
)

// AlexaReminder announces by waking the skill with a skill message; the skill then
// creates a reminder that the Echo speaks a few seconds later.
type AlexaReminder struct {
	Messenger *alexa.Messenger
	UserID    func() string // asked each time: pairing can change it
}

func (a *AlexaReminder) Announce(ctx context.Context, speech string) error {
	return a.Messenger.Send(ctx, a.UserID(), map[string]any{"kind": "announce", "speech": text.Speakable(speech, alexa.ReminderMaxRunes)})
}

// MaxLen is how much of a result fits in a reminder.
func (a *AlexaReminder) MaxLen() int { return alexa.ReminderMaxRunes }
