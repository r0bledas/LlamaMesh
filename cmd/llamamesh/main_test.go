package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestParsePromptArgs(t *testing.T) {
	prompt, port, timeout := parsePromptArgs([]string{"Say", "hello", "--port", "8089", "--timeout", "45"})
	if prompt != "Say hello" {
		t.Fatalf("expected 'Say hello', got %q", prompt)
	}
	if port != 8089 {
		t.Fatalf("expected port 8089, got %d", port)
	}
	if timeout != 45 {
		t.Fatalf("expected timeout 45, got %d", timeout)
	}
}

func TestSendPromptWithRetryOn503Loading(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"message":"Loading model","type":"unavailable_error","code":503}}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Cluster ready!"}}]}`))
	}))
	defer srv.Close()

	waited := false
	text, _, err := sendPromptWithRetry(srv.URL, "hi", 0.7, 2*time.Second, 20*time.Millisecond, func() {
		waited = true
	})
	if err != nil {
		t.Fatalf("expected retry to succeed, got err: %v", err)
	}
	if text != "Cluster ready!" {
		t.Fatalf("unexpected response text: %q", text)
	}
	if !waited {
		t.Fatal("expected onWaiting callback to be invoked on 503")
	}
	if atomic.LoadInt32(&attempts) != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}
}

func TestPidFileHelpers(t *testing.T) {
	p := filepath.Join(t.TempDir(), "coordinator.pid")
	writePidFile(p, 12345)
	if got := readPidFile(p); got != 12345 {
		t.Fatalf("expected PID 12345, got %d", got)
	}
	removePidFile(p)
	if got := readPidFile(p); got != 0 {
		t.Fatalf("expected 0 after remove, got %d", got)
	}
}
