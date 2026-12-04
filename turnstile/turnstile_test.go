package turnstile

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := NewClient("test-secret", []string{"shop.example.com"}, time.Second)
	client.endpoint = server.URL
	return client
}

func writeJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Fatal(err)
	}
}

func TestVerifySuccess(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("secret") != "test-secret" {
			t.Error("secret was not sent")
		}
		if r.Form.Get("response") != "token" {
			t.Errorf("response = %q", r.Form.Get("response"))
		}
		if r.Form.Get("remoteip") != "203.0.113.4" {
			t.Errorf("remoteip = %q", r.Form.Get("remoteip"))
		}
		writeJSON(t, w, map[string]any{
			"success":  true,
			"hostname": "shop.example.com",
			"action":   "checkout",
		})
	})

	if err := client.Verify(context.Background(), "token", "203.0.113.4", "checkout"); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}

func TestVerifyRejects(t *testing.T) {
	tests := []struct {
		name    string
		token   string
		action  string
		handler http.HandlerFunc
	}{
		{
			name:   "missing token",
			token:  "",
			action: "checkout",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				t.Error("siteverify should not be called")
			},
		},
		{
			name:   "oversized token",
			token:  string(make([]byte, 2049)),
			action: "checkout",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				t.Error("siteverify should not be called")
			},
		},
		{
			name:   "unsuccessful response",
			token:  "token",
			action: "checkout",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(t, w, map[string]any{"success": false})
			},
		},
		{
			name:   "wrong action",
			token:  "token",
			action: "checkout",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(t, w, map[string]any{
					"success": true, "hostname": "shop.example.com", "action": "signup",
				})
			},
		},
		{
			name:   "wrong hostname",
			token:  "token",
			action: "checkout",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(t, w, map[string]any{
					"success": true, "hostname": "evil.example", "action": "checkout",
				})
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := testClient(t, tc.handler)
			err := client.Verify(context.Background(), tc.token, "", tc.action)
			if !errors.Is(err, ErrRejected) {
				t.Fatalf("error = %v, want ErrRejected", err)
			}
		})
	}
}

func TestVerifyUnavailable(t *testing.T) {
	t.Run("status", func(t *testing.T) {
		client := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		})
		if err := client.Verify(context.Background(), "token", "", "checkout"); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("error = %v, want ErrUnavailable", err)
		}
	})

	t.Run("bad json", func(t *testing.T) {
		client := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("not json"))
		})
		if err := client.Verify(context.Background(), "token", "", "checkout"); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("error = %v, want ErrUnavailable", err)
		}
	})
}

func TestVerifyWithoutHostnamesRejects(t *testing.T) {
	client := NewClient("test-secret", nil, time.Second)
	if err := client.Verify(context.Background(), "token", "", "checkout"); !errors.Is(err, ErrRejected) {
		t.Fatalf("error = %v, want ErrRejected", err)
	}
}
