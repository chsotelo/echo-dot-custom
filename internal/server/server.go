// Package server is the HTTPS endpoint the Alexa skill calls (behind a tunnel).
package server

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/alexa"
	"github.com/chsotelo/echo-dot-custom/internal/core"
)

type Server struct {
	Core     *core.Core
	Verifier *alexa.Verifier
	Log      *log.Logger
	Now      func() time.Time
	Pair     func(userID string) error // saves an account that was let in

	mu        sync.Mutex // guards Cfg.AllowedUsers and pairUntil
	pairUntil time.Time
}

// OpenPairing lets in the next account that talks to the skill, for a while. Requests are
// signed by Amazon and carry our skill id, and a skill in development only runs on its
// owner's Echos, so nobody else can take the turn.
func (s *Server) OpenPairing(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pairUntil = s.now().Add(d)
}

// Owner is the first account allowed, or "".
func (s *Server) Owner() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.Core.Cfg.AllowedUsers; len(u) > 0 {
		return u[0]
	}
	return ""
}

func (s *Server) admit(uid string) (allowed, paired bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Core.Cfg.Allowed(uid) {
		return true, false
	}
	if uid == "" || s.Pair == nil || !s.now().Before(s.pairUntil) {
		return false, false
	}
	if err := s.Pair(uid); err != nil {
		s.Log.Printf("pairing failed: %v", err)
		return false, false
	}
	s.pairUntil = time.Time{}
	s.Core.Cfg.AllowedUsers = append(s.Core.Cfg.AllowedUsers, uid)
	s.Log.Print("paired with a new account")
	return true, true
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /alexa", s.alexa)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	return mux
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) alexa(w http.ResponseWriter, r *http.Request) {
	cfg := s.Core.Cfg
	body, err := io.ReadAll(io.LimitReader(r.Body, 128<<10))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	if !cfg.SkipVerify {
		if err := s.Verifier.Verify(r.Header, body); err != nil {
			s.Log.Printf("rejected: %v", err)
			http.Error(w, "bad signature", http.StatusBadRequest)
			return
		}
	}
	var env alexa.Envelope
	if err := json.Unmarshal(body, &env); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if !cfg.SkipVerify {
		if err := alexa.CheckTimestamp(env.Request.Timestamp, s.now()); err != nil {
			s.Log.Printf("rejected: %v", err)
			http.Error(w, "stale request", http.StatusBadRequest)
			return
		}
	}
	if cfg.SkillID != "" && env.AppID() != cfg.SkillID {
		s.Log.Printf("rejected: skill id %q", env.AppID())
		http.Error(w, "wrong skill", http.StatusForbidden)
		return
	}

	var resp alexa.Response
	allowed, paired := s.admit(env.UserID())
	switch {
	case !allowed:
		s.Log.Printf("account not allowed; run \"edc pair\" and talk to it again, or add it to allowed_users: %s", env.UserID())
		resp = alexa.Say("Esta cuenta todavía no está autorizada. En tu computadora, ejecuta edc pair y vuelve a llamarme.")
	case paired:
		resp = alexa.Ask("Listo, ya te conozco. ¿Qué hacemos?", "¿Qué necesitas?", nil)
	default:
		resp = s.dispatch(&env)
	}
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) dispatch(env *alexa.Envelope) alexa.Response {
	req := env.Request
	switch req.Type {
	case "LaunchRequest":
		return alexa.Ask("Hola, soy "+s.Core.Cfg.Name+". ¿Qué hacemos?", "¿Qué necesitas?", nil)
	case "Messaging.MessageReceived":
		s.remind(env)
		return alexa.Empty()
	case "Connections.Response":
		if req.Name != "AskFor" {
			return alexa.Empty()
		}
		if req.Payload.Status == "ACCEPTED" {
			return alexa.Say("Perfecto, te aviso por aquí cuando termine.")
		}
		s.setDeclined()
		return alexa.Say("Entendido, entonces pregúntame luego qué pasó.")
	case "SessionEndedRequest":
		if req.Reason != "" && req.Reason != "USER_INITIATED" {
			s.Log.Printf("session ended: %s", req.Reason)
		}
		return alexa.Empty()
	case "IntentRequest":
	default:
		return alexa.Say("No sé qué hacer con eso.")
	}

	switch req.Intent.Name {
	case "CommandIntent", "FreeIntent":
		q := req.Intent.Slots["query"].Value
		if q == "" {
			q = req.Intent.Slots["text"].Value
		}
		return s.answer(env, s.Core.Handle(q))
	case "AMAZON.YesIntent":
		name, _ := env.Session.Attributes["pending"].(string)
		if cmd := s.Core.Cfg.Find(name); cmd != nil {
			return s.answer(env, s.Core.Do(cmd))
		}
		if s.Core.Watcher != nil { // "¿te la pongo?" "sí"
			return s.answer(env, s.Core.Watch("sí"))
		}
		return alexa.Listen("No había nada pendiente.")
	case "AMAZON.NoIntent":
		if _, pending := env.Session.Attributes["pending"]; !pending && s.Core.Watcher != nil {
			return s.answer(env, s.Core.Watch("no"))
		}
		return alexa.Listen("Cancelado.")
	case "AMAZON.HelpIntent":
		return alexa.Ask(s.help(), "¿Qué hago?", nil)
	case "AMAZON.StopIntent", "AMAZON.CancelIntent":
		return alexa.Say("Hasta luego.")
	case "AMAZON.FallbackIntent":
		return alexa.Listen("No te entendí, repítelo.")
	}
	return alexa.Say("No conozco esa orden.")
}

// answer speaks a reply and leaves the microphone open for a follow-up. The first time
// work goes to the background without the reminders permission, it asks for it then.
func (s *Server) answer(env *alexa.Envelope, rep core.Reply) alexa.Response {
	if rep.Confirm != nil {
		return alexa.Ask(rep.Speech, "¿Sí o no?", map[string]any{"pending": rep.Confirm.Name})
	}
	if rep.Deferred && s.wantReminderConsent(env) {
		return alexa.WithDirective(rep.Speech+" Para avisarte necesito permiso de recordatorios.", alexa.AskForReminders())
	}
	if rep.End {
		return alexa.Say(rep.Speech)
	}
	return alexa.Listen(rep.Speech)
}

func (s *Server) help() string {
	var ex []string
	for _, c := range s.Core.Cfg.Commands {
		if len(ex) == 3 {
			break
		}
		ex = append(ex, c.Phrases[0])
	}
	h := "Dime qué hacer, tal cual."
	if len(ex) > 0 {
		h += " Por ejemplo: " + strings.Join(ex, ", ") + "."
	}
	return h + " Lo que no sea un comando fijo se lo paso a Claude."
}

// wantReminderConsent asks once for the reminders permission, if we can send them.
func (s *Server) wantReminderConsent(env *alexa.Envelope) bool {
	cfg := s.Core.Cfg
	if cfg.Messaging.ClientID == "" || env.Granted(alexa.ReminderScope) {
		return false
	}
	_, err := os.Stat(s.declinedPath())
	return err != nil
}

func (s *Server) declinedPath() string {
	return filepath.Join(s.Core.Cfg.StateDir, "reminders-declined")
}

func (s *Server) setDeclined() {
	os.WriteFile(s.declinedPath(), []byte(time.Now().Format(time.RFC3339)+"\n"), 0o600)
}

// remind turns a skill message from this program into an Echo reminder.
func (s *Server) remind(env *alexa.Envelope) {
	speech, _ := env.Request.Message["speech"].(string)
	if strings.TrimSpace(speech) == "" {
		return
	}
	sys := env.Context.System
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := alexa.CreateReminder(ctx, nil, sys.APIEndpoint, sys.APIAccessToken, env.Request.Locale, speech, 5*time.Second); err != nil {
		s.Log.Printf("reminder failed: %v", err)
		return
	}
	s.Log.Printf("reminder set: %q", speech)
}
