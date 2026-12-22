package push

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/oauth2"
)

func TestFCMSend(t *testing.T) {
	var got struct {
		Message struct {
			Token   string            `json:"token"`
			Data    map[string]string `json:"data"`
			Android struct {
				Priority string `json:"priority"`
			} `json:"android"`
		} `json:"message"`
	}
	status, body := http.StatusOK, `{}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/projects/p1/messages:send" || r.Header.Get("Authorization") != "Bearer at" {
			t.Errorf("request %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	f := newFCM("p1", srv.URL, srv.Client(), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "at"}))
	if err := f.Send(context.Background(), "tok", map[string]string{"kind": "k"}); err != nil {
		t.Fatal(err)
	}
	if got.Message.Token != "tok" || got.Message.Data["kind"] != "k" || got.Message.Android.Priority != "HIGH" {
		t.Errorf("message %+v", got.Message)
	}
	status, body = http.StatusNotFound, `{}`
	if err := f.Send(context.Background(), "tok", nil); !errors.Is(err, ErrTokenInvalid) {
		t.Errorf("404: %v", err)
	}
	status, body = http.StatusBadRequest, `{"error":{"details":[{"errorCode":"UNREGISTERED"}]}}`
	if err := f.Send(context.Background(), "tok", nil); !errors.Is(err, ErrTokenInvalid) {
		t.Errorf("unregistered: %v", err)
	}
	status, body = http.StatusServiceUnavailable, `{}`
	if err := f.Send(context.Background(), "tok", nil); err == nil || errors.Is(err, ErrTokenInvalid) {
		t.Errorf("503: %v", err)
	}
}
