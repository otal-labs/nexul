package license

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/otal-labs/nexul/internal/platform/wake"
)

// PortalURL is the license portal an opted-in instance asks for its next key (ADR 0216).
const PortalURL = "https://cloud.nexul.io"

// RefreshWindow is how long before its expiry an opted-in instance starts asking for the next key.
const RefreshWindow = 7 * 24 * time.Hour

const maxKeyAnswer = 64 << 10

func portalClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		// A redirect would carry the key to a host the owner never agreed to send it to.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// WithPortal points the refresh at another portal address, for tests.
func (s *Service) WithPortal(baseURL string) *Service {
	s.portalURL = baseURL
	return s
}

// WithClock replaces the clock the key's expiry is judged by, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// RunRefreshLoop tries to refresh the key at start, since a server its owner restarts often may never run for interval, then
// every interval until ctx is cancelled.
func (s *Service) RunRefreshLoop(ctx context.Context, interval time.Duration, log *slog.Logger) {
	for {
		if err := s.refresh(ctx, log); err != nil && ctx.Err() == nil {
			log.Warn("license key refresh failed", "error", err)
		}
		if !wake.Sleep(ctx, interval, nil) {
			return
		}
	}
}

// refresh asks the portal for the next key when the owner turned that on and the key is within RefreshWindow of its
// expiry. Anything but a key that passes the paste checks changes nothing.
func (s *Service) refresh(ctx context.Context, log *slog.Logger) error {
	on, err := s.repo.AutoRefresh(ctx)
	if err != nil || !on {
		return err
	}
	key, err := s.repo.Key(ctx)
	if err != nil || key == "" {
		return err
	}
	claims, err := Parse(key, s.pub)
	if err != nil || claims.ExpiresAt.Sub(s.now()) > RefreshWindow {
		return nil
	}
	next, err := s.askPortal(ctx, key)
	if err != nil {
		return err
	}
	if next == "" {
		log.Info("license portal has no newer key for this instance")
		return nil
	}
	// A key that runs out no later than the held one is no renewal, and storing it would repeat every tick.
	if nc, err := Parse(next, s.pub); err == nil && !nc.ExpiresAt.After(claims.ExpiresAt) {
		log.Info("license portal sent no newer key for this instance")
		return nil
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	if same, err := s.stillWanted(ctx, key); err != nil || !same {
		return err
	}
	if _, err := s.store(ctx, next, ""); err != nil {
		return fmt.Errorf("discarded the key the portal sent: %w", err)
	}
	log.Info("license key refreshed")
	return nil
}

// stillWanted is whether held is still the instance's key and its refresh still on.
func (s *Service) stillWanted(ctx context.Context, held string) (bool, error) {
	on, err := s.repo.AutoRefresh(ctx)
	if err != nil || !on {
		return false, err
	}
	key, err := s.repo.Key(ctx)
	return key == held, err
}

// askPortal sends the held key and nothing else; it returns the newer key's text, or empty when the portal has none.
func (s *Service) askPortal(ctx context.Context, key string) (string, error) {
	body, err := json.Marshal(struct {
		Key string `json:"key"`
	}{key})
	if err != nil {
		return "", fmt.Errorf("encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.portalURL+"/api/keys/next", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	// An empty value stops net/http from naming itself; the request is the key and nothing else.
	req.Header.Set("User-Agent", "")
	resp, err := s.portal.Do(req)
	if err != nil {
		return "", fmt.Errorf("ask the license portal: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // read-only response body
	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusNotFound:
		return "", nil
	case http.StatusOK:
	default:
		return "", fmt.Errorf("license portal answered %s", resp.Status)
	}
	var out struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxKeyAnswer)).Decode(&out); err != nil {
		return "", fmt.Errorf("read the portal's answer: %w", err)
	}
	if out.Key == "" {
		return "", errors.New("license portal answered with no key")
	}
	return out.Key, nil
}
