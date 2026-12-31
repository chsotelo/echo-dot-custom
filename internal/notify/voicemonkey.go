// Package notify speaks a sentence on an Echo through Voice Monkey (api-v3 /announce).
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Announcer interface {
	Announce(ctx context.Context, speech string) error
}

// VoiceMonkey posts to https://api-v3.voicemonkey.io/announce.
type VoiceMonkey struct {
	Token, Device, Language string
	URL                     string // override for tests
	Client                  *http.Client
}

func (v *VoiceMonkey) Announce(ctx context.Context, speech string) error {
	url := v.URL
	if url == "" {
		url = "https://api-v3.voicemonkey.io/announce"
	}
	body, _ := json.Marshal(map[string]string{"device": v.Device, "speech": speech, "language": v.Language})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+v.Token)
	c := v.Client
	if c == nil {
		c = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("voicemonkey: %s: %s", resp.Status, bytes.TrimSpace(b))
	}
	return nil
}
