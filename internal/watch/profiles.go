package watch

import (
	"context"
	"errors"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/devtools"
)

// Profile is one of the people Netflix knows in an account.
type Profile struct {
	Name   string `json:"name"`
	Locked bool   `json:"locked"` // asks for a PIN
}

// ErrSignedOut means that the browser has no Netflix session.
var ErrSignedOut = errors.New("netflix: signed out")

const nfProfiles = `(()=>{if(/\/login|\/signup/.test(location.pathname)||document.querySelector('a[href*="/login"]'))return {out:true};return {list:[...document.querySelectorAll('[data-uia^="profile-selector+tile"]')].filter(e=>!/\+lock$/.test(e.dataset.uia)).map(e=>({name:e.innerText.trim(),locked:!!e.querySelector('[data-uia$="+lock"]')})).filter(p=>p.name)}})()`

// Profiles reads the names from the page where Netflix asks who is watching. It works in a
// background tab of its own and chooses nobody.
func Profiles(ctx context.Context, b *devtools.Client) ([]Profile, error) {
	tab, err := b.Open(ctx, "https://www.netflix.com/ProfilesGate", true)
	if err != nil {
		return nil, err
	}
	defer b.CloseTab(context.WithoutCancel(ctx), tab)
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for {
		var r struct {
			Out  bool      `json:"out"`
			List []Profile `json:"list"`
		}
		if b.Eval(ctx, tab, nfProfiles, &r) == nil {
			if r.Out {
				return nil, ErrSignedOut
			}
			if len(r.List) > 0 {
				return r.List, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, errors.New("Netflix no mostró sus perfiles")
		case <-time.After(300 * time.Millisecond):
		}
	}
}
