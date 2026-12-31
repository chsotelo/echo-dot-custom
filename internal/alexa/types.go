// Package alexa holds the Alexa Skills Kit request/response shapes this program uses and the
// request signature check Amazon requires of self-hosted endpoints.
package alexa

import (
	"encoding/xml"
	"strings"
)

type Envelope struct {
	Version string  `json:"version"`
	Session Session `json:"session"`
	Context struct {
		System struct {
			Application    Application `json:"application"`
			User           User        `json:"user"`
			Person         *Person     `json:"person,omitempty"`
			APIEndpoint    string      `json:"apiEndpoint"`
			APIAccessToken string      `json:"apiAccessToken"`
		} `json:"System"`
	} `json:"context"`
	Request Request `json:"request"`
}

type Application struct {
	ApplicationID string `json:"applicationId"`
}

type User struct {
	UserID      string       `json:"userId"`
	Permissions *Permissions `json:"permissions,omitempty"`
}

type Permissions struct {
	Scopes map[string]struct {
		Status string `json:"status"`
	} `json:"scopes"`
}

// Person is the recognized voice profile, when Alexa knows who is speaking.
type Person struct {
	PersonID string `json:"personId"`
}

type Session struct {
	New         bool           `json:"new"`
	SessionID   string         `json:"sessionId"`
	Application Application    `json:"application"`
	Attributes  map[string]any `json:"attributes"`
	User        User           `json:"user"`
}

type Request struct {
	Type      string         `json:"type"`
	RequestID string         `json:"requestId"`
	Timestamp string         `json:"timestamp"`
	Locale    string         `json:"locale"`
	Reason    string         `json:"reason,omitempty"`
	Intent    Intent         `json:"intent"`
	Message   map[string]any `json:"message,omitempty"` // Messaging.MessageReceived
	Name      string         `json:"name,omitempty"`    // Connections.Response
	Payload   struct {
		Status string `json:"status"`
	} `json:"payload"`
	Status struct {
		Code string `json:"code"`
	} `json:"status"`
}

type Intent struct {
	Name  string          `json:"name"`
	Slots map[string]Slot `json:"slots"`
}

type Slot struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// AppID is the skill id from the context (or the session on older requests).
func (e *Envelope) AppID() string {
	if id := e.Context.System.Application.ApplicationID; id != "" {
		return id
	}
	return e.Session.Application.ApplicationID
}

// UserID is the Alexa account's skill-scoped user id.
func (e *Envelope) UserID() string {
	if id := e.Context.System.User.UserID; id != "" {
		return id
	}
	return e.Session.User.UserID
}

type Response struct {
	Version           string         `json:"version"`
	SessionAttributes map[string]any `json:"sessionAttributes,omitempty"`
	Response          ResponseBody   `json:"response"`
}

type ResponseBody struct {
	OutputSpeech     *Speech   `json:"outputSpeech,omitempty"`
	Reprompt         *Reprompt `json:"reprompt,omitempty"`
	ShouldEndSession *bool     `json:"shouldEndSession,omitempty"`
	Directives       []any     `json:"directives,omitempty"`
}

type Speech struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	SSML string `json:"ssml,omitempty"`
}

type Reprompt struct {
	OutputSpeech Speech `json:"outputSpeech"`
}

// Voice is the SSML voice every answer is spoken with; empty uses Alexa's own voice.
var Voice string

func speech(text string) *Speech {
	if Voice == "" {
		return &Speech{Type: "PlainText", Text: text}
	}
	var b strings.Builder
	xml.EscapeText(&b, []byte(text))
	return &Speech{Type: "SSML", SSML: `<speak><voice name="` + Voice + `">` + b.String() + `</voice></speak>`}
}

// Say ends the session after speaking.
func Say(text string) Response {
	end := true
	return Response{Version: "1.0", Response: ResponseBody{OutputSpeech: speech(text), ShouldEndSession: &end}}
}

// Ask speaks and keeps the microphone open, carrying attrs to the next turn.
func Ask(text, reprompt string, attrs map[string]any) Response {
	end := false
	return Response{
		Version:           "1.0",
		SessionAttributes: attrs,
		Response: ResponseBody{
			OutputSpeech:     speech(text),
			Reprompt:         &Reprompt{*speech(reprompt)},
			ShouldEndSession: &end,
		},
	}
}

// Listen speaks and opens the microphone once more for a follow-up order; if the user
// says nothing, the session closes quietly (no reprompt, no "¿qué hago?").
func Listen(text string) Response {
	end := false
	return Response{Version: "1.0", Response: ResponseBody{OutputSpeech: speech(text), ShouldEndSession: &end}}
}

// Empty answers SessionEndedRequest.
func Empty() Response { return Response{Version: "1.0"} }

// Granted reports whether the user allowed the skill a permission scope.
func (e *Envelope) Granted(scope string) bool {
	p := e.Context.System.User.Permissions
	return p != nil && p.Scopes[scope].Status == "GRANTED"
}

// PersonID is the recognized speaker's id, or "" when Alexa did not recognize the voice.
func (e *Envelope) PersonID() string {
	if p := e.Context.System.Person; p != nil {
		return p.PersonID
	}
	return ""
}

// WithDirective speaks text and sends one directive; for Connections.SendRequest the
// session must not be kept open, so ShouldEndSession is left unset.
func WithDirective(text string, d any) Response {
	r := Response{Version: "1.0", Response: ResponseBody{Directives: []any{d}}}
	if text != "" {
		r.Response.OutputSpeech = speech(text)
	}
	return r
}
