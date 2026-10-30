package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestServeGracefulShutdown(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "done")
	})
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- serve(ctx, ln, h, nil) }()

	got := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			got <- "error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		got <- string(b)
	}()

	<-started
	cancel() // shutdown begins while a request is in flight
	time.Sleep(50 * time.Millisecond)
	close(release)

	if body := <-got; body != "done" {
		t.Fatalf("in-flight request: %q", body)
	}
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not return after shutdown")
	}
}

func TestCheckHealth(t *testing.T) {
	for _, tc := range []struct {
		status int
		ok     bool
	}{{http.StatusOK, true}, {http.StatusServiceUnavailable, false}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.status) }))
		err := checkHealth(context.Background(), srv.URL+"/livez")
		srv.Close()
		if (err == nil) != tc.ok {
			t.Errorf("HTTP %d: err = %v", tc.status, err)
		}
	}
	// Nothing listening.
	if err := checkHealth(context.Background(), "http://127.0.0.1:1/healthz"); err == nil {
		t.Error("closed port: no error")
	}
}

// The real binary: -healthcheck exits 0 against a healthy server and 1
// otherwise.
func TestHealthcheckFlag(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	bin := filepath.Join(t.TempDir(), "kourassa")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	run := func(port string, extraEnv ...string) error {
		cmd := exec.Command(bin, "-healthcheck")
		cmd.Env = append(os.Environ(), append([]string{"PORT=" + port, "DATABASE_URL=postgres://unused/x"}, extraEnv...)...)
		return cmd.Run()
	}
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/livez" {
			t.Errorf("-healthcheck requested %s, want /livez", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer healthy.Close()
	_, port, _ := net.SplitHostPort(healthy.Listener.Addr().String())
	if err := run(port); err != nil {
		t.Errorf("healthy server: %v", err)
	}
	healthy.Close()
	if err := run(port); err == nil {
		t.Error("stopped server: exit 0")
	}
}
