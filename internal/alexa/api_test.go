package alexa

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestMessengerSend(t *testing.T) {
	var tokenCalls int
	var got map[string]any
	var path, auth string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokenCalls++
			b, _ := io.ReadAll(r.Body)
			v, _ := url.ParseQuery(string(b))
			if v.Get("grant_type") != "client_credentials" || v.Get("scope") != "alexa:skill_messaging" || v.Get("client_id") != "cid" {
				http.Error(w, "bad form", 400)
				return
			}
			w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
		default:
			path, auth = r.URL.Path, r.Header.Get("Authorization")
			json.NewDecoder(r.Body).Decode(&got)
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	defer ts.Close()
	m := &Messenger{ClientID: "cid", ClientSecret: "sec", APIEndpoint: ts.URL, TokenURL: ts.URL + "/token"}
	for i := 0; i < 2; i++ {
		if err := m.Send(context.Background(), "amzn1.ask.account.X", map[string]any{"speech": "hola"}); err != nil {
			t.Fatal(err)
		}
	}
	if tokenCalls != 1 {
		t.Errorf("token fetched %d times, want cached", tokenCalls)
	}
	if path != "/v1/skillmessages/users/amzn1.ask.account.X" || auth != "Bearer tok" {
		t.Errorf("path %q auth %q", path, auth)
	}
	if got["data"].(map[string]any)["speech"] != "hola" {
		t.Errorf("body %v", got)
	}
}

func TestCreateReminder(t *testing.T) {
	var body map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer denied" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer ts.Close()
	if err := CreateReminder(context.Background(), nil, ts.URL, "ok", "es-US", "Nina: listo", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	trig := body["trigger"].(map[string]any)
	if trig["type"] != "SCHEDULED_RELATIVE" || trig["offsetInSeconds"].(float64) != 5 {
		t.Errorf("trigger %v", trig)
	}
	b, _ := json.Marshal(body["alertInfo"])
	if !strings.Contains(string(b), "Nina: listo") || !strings.Contains(string(b), "es-US") {
		t.Errorf("alertInfo %s", b)
	}
	err := CreateReminder(context.Background(), nil, ts.URL, "denied", "", "x", time.Second)
	if !errors.Is(err, ErrNoConsent) {
		t.Errorf("want ErrNoConsent, got %v", err)
	}
}
