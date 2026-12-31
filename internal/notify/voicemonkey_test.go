package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAnnounce(t *testing.T) {
	var got map[string]string
	var auth string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"success":true,"data":"OK"}`))
	}))
	defer ts.Close()
	v := &VoiceMonkey{Token: "tok", Device: "echo-1", Language: "es-US", URL: ts.URL}
	if err := v.Announce(context.Background(), "hola"); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer tok" || got["device"] != "echo-1" || got["speech"] != "hola" || got["language"] != "es-US" {
		t.Errorf("auth %q body %v", auth, got)
	}
}

func TestAnnounceError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"success":false,"error":"INVALID_TOKEN"}`, http.StatusUnauthorized)
	}))
	defer ts.Close()
	if err := (&VoiceMonkey{URL: ts.URL}).Announce(context.Background(), "x"); err == nil {
		t.Error("401 not reported")
	}
}
