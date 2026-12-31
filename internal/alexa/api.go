package alexa

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Out-of-session calls to Alexa: Skill Messaging wakes the skill with a
// Messaging.MessageReceived request, whose apiAccessToken lets the skill create a
// reminder, so the Echo itself speaks when background work ends.

const (
	DefaultAPIEndpoint = "https://api.amazonalexa.com"
	lwaTokenURL        = "https://api.amazon.com/auth/o2/token"
	ReminderScope      = "alexa::alerts:reminders:skill:readwrite"
	ReminderMaxRunes   = 230
)

// Messenger sends skill messages with the skill's LWA client credentials.
type Messenger struct {
	ClientID, ClientSecret string
	APIEndpoint            string // default DefaultAPIEndpoint
	TokenURL               string // default lwaTokenURL
	Client                 *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
}

func (m *Messenger) client() *http.Client {
	if m.Client != nil {
		return m.Client
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (m *Messenger) accessToken(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.token != "" && time.Now().Before(m.expires) {
		return m.token, nil
	}
	tu := m.TokenURL
	if tu == "" {
		tu = lwaTokenURL
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {m.ClientID},
		"client_secret": {m.ClientSecret},
		"scope":         {"alexa:skill_messaging"},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, tu, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := m.client().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("lwa token: %s: %s", resp.Status, bytes.TrimSpace(b))
	}
	var t struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(b, &t); err != nil || t.AccessToken == "" {
		return "", fmt.Errorf("lwa token: bad response")
	}
	m.token = t.AccessToken
	m.expires = time.Now().Add(time.Duration(t.ExpiresIn-60) * time.Second)
	return m.token, nil
}

// Send delivers data to the skill for userID (it arrives as Messaging.MessageReceived).
func (m *Messenger) Send(ctx context.Context, userID string, data map[string]any) error {
	tok, err := m.accessToken(ctx)
	if err != nil {
		return err
	}
	ep := m.APIEndpoint
	if ep == "" {
		ep = DefaultAPIEndpoint
	}
	body, _ := json.Marshal(map[string]any{"data": data, "expiresAfterSeconds": 3600})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/skillmessages/users/"+url.PathEscape(userID), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := m.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("skill message: %s: %s", resp.Status, bytes.TrimSpace(b))
	}
	return nil
}

// ErrNoConsent means the user has not allowed the skill to create reminders.
var ErrNoConsent = fmt.Errorf("reminders: permission not granted")

// CreateReminder schedules text to be spoken by the Echo offset from now. It needs the
// apiEndpoint and apiAccessToken of a request Alexa sent to the skill.
func CreateReminder(ctx context.Context, c *http.Client, apiEndpoint, apiToken, locale, text string, offset time.Duration) error {
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	if locale == "" {
		locale = "es-US"
	}
	body, _ := json.Marshal(map[string]any{
		"requestTime": time.Now().UTC().Format("2006-01-02T15:04:05.000"),
		"trigger":     map[string]any{"type": "SCHEDULED_RELATIVE", "offsetInSeconds": int(offset.Seconds())},
		"alertInfo": map[string]any{"spokenInfo": map[string]any{
			"content": []map[string]string{{"locale": locale, "text": text}},
		}},
		"pushNotification": map[string]string{"status": "ENABLED"},
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, apiEndpoint+"/v1/alerts/reminders", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiToken)
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: %s", ErrNoConsent, bytes.TrimSpace(b))
	case resp.StatusCode/100 != 2:
		return fmt.Errorf("reminders: %s: %s", resp.Status, bytes.TrimSpace(b))
	}
	return nil
}

// AskForReminders is the directive that asks the user, by voice, to allow reminders.
func AskForReminders() map[string]any {
	return map[string]any{
		"type": "Connections.SendRequest",
		"name": "AskFor",
		"payload": map[string]any{
			"@type":    "AskForPermissionsConsentRequest",
			"@version": "2",
			"permissionScopes": []map[string]string{
				{"permissionScope": ReminderScope, "consentLevel": "ACCOUNT"},
			},
		},
		"token": "reminders",
	}
}
