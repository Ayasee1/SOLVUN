// Package turnstile verifies Cloudflare Turnstile tokens with the canonical
// server-side siteverify endpoint. The secret never leaves the server.
package turnstile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const siteverifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

var (
	// ErrRejected means the token was missing, invalid, already used, or did
	// not match the expected action/hostname.
	ErrRejected = errors.New("turnstile rejected the request")
	// ErrUnavailable means siteverify could not be reached or returned an
	// unexpected response. The caller should still fail closed.
	ErrUnavailable = errors.New("turnstile verification unavailable")
)

// Client validates tokens for one widget.
type Client struct {
	secret    string
	hostnames map[string]struct{}
	http      *http.Client
	endpoint  string
}

// NewClient returns a verifier for the given secret and frontend hostnames.
// Hostnames must be the exact hostnames siteverify reports for the widget;
// production must not include localhost.
func NewClient(secret string, hostnames []string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	set := make(map[string]struct{}, len(hostnames))
	for _, hostname := range hostnames {
		hostname = strings.TrimSpace(hostname)
		if hostname != "" {
			set[hostname] = struct{}{}
		}
	}
	return &Client{
		secret:    secret,
		hostnames: set,
		http:      &http.Client{Timeout: timeout},
		endpoint:  siteverifyURL,
	}
}

type siteverifyResponse struct {
	Success    bool     `json:"success"`
	Hostname   string   `json:"hostname"`
	Action     string   `json:"action"`
	ErrorCodes []string `json:"error-codes"`
}

// Verify checks a token for the expected action. The remote IP is optional but
// makes Cloudflare's own risk signals more accurate.
func (c *Client) Verify(ctx context.Context, token, remoteIP, action string) error {
	if c == nil || c.secret == "" || len(c.hostnames) == 0 {
		return ErrRejected
	}
	if token == "" || len(token) > 2048 {
		return ErrRejected
	}

	form := url.Values{
		"secret":   {c.secret},
		"response": {token},
	}
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.endpoint,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return fmt.Errorf("%w: build request: %v", ErrUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: siteverify status %d", ErrUnavailable, resp.StatusCode)
	}

	var result siteverifyResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return fmt.Errorf("%w: decode response: %v", ErrUnavailable, err)
	}
	if !result.Success || result.Action != action {
		return ErrRejected
	}
	if _, ok := c.hostnames[result.Hostname]; !ok {
		return ErrRejected
	}
	return nil
}
