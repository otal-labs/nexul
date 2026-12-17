// Package turnstile checks Cloudflare Turnstile tokens, the proof a visitor passed a form's bot check.
package turnstile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// var so tests can point at a stub server.
var verifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

var (
	// ErrRefused is Cloudflare's answer for a token that is missing, forged, expired or already used.
	ErrRefused = errors.New("the bot check failed")
	// ErrBadSecret is Cloudflare's answer for a secret key it does not know.
	ErrBadSecret = errors.New("cloudflare does not recognise this secret key")
)

var client = &http.Client{Timeout: 10 * time.Second}

type answer struct {
	Success bool     `json:"success"`
	Codes   []string `json:"error-codes"`
}

func siteverify(ctx context.Context, secret, token string) (answer, error) {
	form := url.Values{"secret": {secret}, "response": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return answer{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		return answer{}, fmt.Errorf("reach Cloudflare Turnstile: %w", err)
	}
	defer func() { _ = res.Body.Close() }() //nolint:errcheck // read-only response body
	if res.StatusCode != http.StatusOK {
		return answer{}, fmt.Errorf("cloudflare turnstile answered %s", res.Status)
	}
	var a answer
	if err := json.NewDecoder(res.Body).Decode(&a); err != nil {
		return answer{}, fmt.Errorf("read Cloudflare Turnstile's answer: %w", err)
	}
	return a, nil
}

// Verify says token is a fresh, solved check for the widget whose secret key is secret.
func Verify(ctx context.Context, secret, token string) error {
	if token == "" || len(token) > 2048 {
		return ErrRefused
	}
	a, err := siteverify(ctx, secret, token)
	if err != nil {
		return err
	}
	if a.Success {
		return nil
	}
	if slices.Contains(a.Codes, "invalid-input-secret") {
		return ErrBadSecret
	}
	if slices.Contains(a.Codes, "internal-error") {
		return errors.New("cloudflare turnstile had an internal error")
	}
	return ErrRefused
}

// CheckSecret says Cloudflare knows secret, by sending it a token no widget made.
func CheckSecret(ctx context.Context, secret string) error {
	err := Verify(ctx, secret, "nexul-secret-check")
	if errors.Is(err, ErrRefused) {
		return nil
	}
	return err
}
