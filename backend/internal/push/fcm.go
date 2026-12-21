package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/jadliaissam/kourassa/backend/internal/config"
)

const (
	fcmScope   = "https://www.googleapis.com/auth/firebase.messaging"
	maxErrBody = 1 << 10
)

// ErrTokenInvalid: FCM says the registration token is unusable; the device
// row is deleted.
var ErrTokenInvalid = errors.New("fcm: registration token invalid")

// Sender delivers one data message to one device.
type Sender interface {
	Send(ctx context.Context, token string, data map[string]string) error
}

// FCM sends data messages through the FCM HTTP v1 API (no Firebase SDK).
type FCM struct {
	hc  *http.Client
	ts  oauth2.TokenSource
	url string
}

// NewFCM reads the service account from FCM_CREDENTIALS_JSON, else from
// FCM_CREDENTIALS_FILE. nil, nil when neither is set (push off).
func NewFCM(ctx context.Context, cfg config.Config) (*FCM, error) {
	data := []byte(cfg.FCMCredentialsJSON)
	src := "FCM_CREDENTIALS_JSON"
	if len(data) == 0 {
		if cfg.FCMCredentialsFile == "" {
			return nil, nil
		}
		src = "FCM_CREDENTIALS_FILE"
		var err error
		if data, err = os.ReadFile(cfg.FCMCredentialsFile); err != nil {
			return nil, fmt.Errorf("%s: %w", src, err)
		}
	}
	var sa struct {
		ProjectID string `json:"project_id"`
	}
	if err := json.Unmarshal(data, &sa); err != nil || sa.ProjectID == "" {
		return nil, fmt.Errorf("%s: not a service-account JSON with project_id", src)
	}
	hc := &http.Client{Timeout: cfg.PushTimeout}
	creds, err := google.CredentialsFromJSON(context.WithValue(ctx, oauth2.HTTPClient, hc), data, fcmScope)
	if err != nil {
		return nil, fmt.Errorf("%s: invalid service account", src)
	}
	return newFCM(sa.ProjectID, cfg.FCMEndpoint, hc, creds.TokenSource), nil
}

func newFCM(project, endpoint string, hc *http.Client, ts oauth2.TokenSource) *FCM {
	return &FCM{hc: hc, ts: oauth2.ReuseTokenSource(nil, ts),
		url: strings.TrimRight(endpoint, "/") + "/v1/projects/" + url.PathEscape(project) + "/messages:send"}
}

type fcmRequest struct {
	Message struct {
		Token   string            `json:"token"`
		Data    map[string]string `json:"data"`
		Android struct {
			Priority string `json:"priority"`
			TTL      string `json:"ttl"`
		} `json:"android"`
	} `json:"message"`
}

// Send posts a high-priority data message (a day to live).
func (f *FCM) Send(ctx context.Context, token string, data map[string]string) error {
	var m fcmRequest
	m.Message.Token, m.Message.Data = token, data
	m.Message.Android.Priority, m.Message.Android.TTL = "HIGH", "86400s"
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tok, err := f.ts.Token()
	if err != nil {
		return errors.New("fcm: access token")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	resp, err := f.hc.Do(req)
	if err != nil {
		return fmt.Errorf("fcm: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrBody))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 == 2 {
		return nil
	}
	if tokenRejected(resp.StatusCode, b) {
		return ErrTokenInvalid
	}
	return fmt.Errorf("fcm: status %d", resp.StatusCode)
}

// tokenRejected: 404, or 400 UNREGISTERED / about the registration token.
func tokenRejected(status int, body []byte) bool {
	if status == http.StatusNotFound {
		return true
	}
	if status != http.StatusBadRequest {
		return false
	}
	var e struct {
		Error struct {
			Message string `json:"message"`
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil {
		return false
	}
	for _, d := range e.Error.Details {
		if d.ErrorCode == "UNREGISTERED" {
			return true
		}
	}
	return strings.Contains(strings.ToLower(e.Error.Message), "registration token")
}
