package transcripts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/netip"
	"net/textproto"
	"time"

	"github.com/otal-labs/nexul/internal/livekit/notetaker"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

// speechTimeout bounds one request; a Whisper server on a small machine takes about as long as the speech lasts.
const speechTimeout = 60 * time.Second

// errSpeechRefused is an answer the next request would get too, so notes stop at the first one.
var errSpeechRefused = errors.New("the speech address refuses requests")

// SpeechClient sends sound to the Owner's address in the OpenAI transcription format.
type SpeechClient struct{ plain, secure *http.Client }

// NewSpeechClient dials the Owner's address, their own network included, through netguard (ADR 0329). Plain http is taken
// only there: voices and the key would cross the internet readable.
func NewSpeechClient() *SpeechClient {
	c := &SpeechClient{plain: netguard.Client(speechTimeout, privateOnly), secure: netguard.Client(speechTimeout, netguard.SetByAdmin)}
	for _, h := range []*http.Client{c.plain, c.secure} {
		// The notice names where the sound goes, so a redirect must not take it elsewhere.
		h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	// Through a proxy the dial would check the proxy's address, and the voices go on in plain text to one nobody checked.
	if t, ok := c.plain.Transport.(*http.Transport); ok {
		t.Proxy = nil
	}
	return c
}

func privateOnly(ap netip.AddrPort) string {
	if netguard.PublicAddr(ap) {
		return "public, which needs https"
	}
	return netguard.SetByAdmin(ap)
}

// Transcribe returns what one Ogg Opus file says. Its errors reach a log and the Owner, so they are the status and our own
// words: the answer could hold what was said, and Go's transport quotes one it can't read.
func (c *SpeechClient) Transcribe(ctx context.Context, s SpeechService, ogg []byte) (text string, err error) {
	body, contentType, err := speechForm(s.Model, ogg)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+endpoint, body)
	if err != nil {
		return "", fmt.Errorf("%w: build the request", errSpeechRefused)
	}
	req.Header.Set("Content-Type", contentType)
	if s.Key != "" {
		req.Header.Set("Authorization", "Bearer "+s.Key)
	}
	client := c.secure
	if req.URL.Scheme == "http" {
		client = c.plain
	}
	resp, err := client.Do(req)
	if rule := netguard.RuleOf(err); rule != "" {
		return "", fmt.Errorf("%w: its address is %s", errSpeechRefused, rule)
	}
	if err != nil {
		return "", apperrs.Retryable(unanswered(ctx, err))
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		return "", answered(resp.StatusCode)
	}
	var out struct {
		Text *string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || out.Text == nil {
		return "", errors.New("the speech address answered 200 without a text field")
	}
	return fence.Plain(*out.Text, maxLine), nil
}

// answered is what a status other than 200 means for the stretch and for the notes.
func answered(status int) error {
	switch {
	case status == http.StatusTooManyRequests || status >= 500:
		return apperrs.Retryable(fmt.Errorf("the speech address answered %d", status))
	case status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusNotFound || status < 400:
		return fmt.Errorf("%w: it answered %d", errSpeechRefused, status)
	}
	return fmt.Errorf("the speech address answered %d", status)
}

func unanswered(ctx context.Context, err error) error {
	var timeout interface{ Timeout() bool }
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &timeout) && timeout.Timeout():
		return errors.New("the speech address did not answer in time")
	}
	return errors.New("the speech address could not be reached, or did not answer in HTTP")
}

func speechForm(model string, ogg []byte) (io.Reader, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="speech.ogg"`)
	h.Set("Content-Type", "audio/ogg")
	part, err := w.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(ogg); err != nil {
		return nil, "", err
	}
	if err := errors.Join(w.WriteField("model", model), w.WriteField("response_format", "json"), w.Close()); err != nil {
		return nil, "", err
	}
	return &buf, w.FormDataContentType(), nil
}

// SpeechView is the setting as the Owner's card reads it; the key itself never leaves.
type SpeechView struct {
	Set    bool   `json:"set"`
	URL    string `json:"url"`
	Model  string `json:"model"`
	HasKey bool   `json:"has_key"`
}

// SpeechInput is what the Owner saves or tests; a nil Key keeps the stored one while the address stays on its host.
type SpeechInput struct {
	URL   string  `json:"url"`
	Model string  `json:"model"`
	Key   *string `json:"key"`
}

func viewOf(s SpeechService) SpeechView {
	return SpeechView{Set: s.Set(), URL: s.URL, Model: s.Model, HasKey: s.Key != ""}
}

// Speech reads the setting; only the Owner may.
func (s *Service) Speech(ctx context.Context) (SpeechView, error) {
	if err := s.requireOwner(ctx); err != nil {
		return SpeechView{}, err
	}
	st, err := s.repo.SpeechService(ctx)
	return viewOf(st), err
}

// SetSpeech saves the address. Notes running anywhere stop, since their notice names the address they started with.
func (s *Service) SetSpeech(own identity.OwnDevice, in SpeechInput) (SpeechView, error) {
	ctx := own.Context()
	st, err := s.speechInput(ctx, in)
	if err != nil {
		return SpeechView{}, err
	}
	return viewOf(st), s.saveSpeech(ctx, st)
}

// RemoveSpeech forgets the address and its key, which switches call notes off for the instance.
func (s *Service) RemoveSpeech(own identity.OwnDevice) error {
	if err := s.requireOwner(own.Context()); err != nil {
		return err
	}
	return s.saveSpeech(own.Context(), SpeechService{})
}

// TestSpeech sends a second of silence, never anyone's voice, and says whether text came back.
func (s *Service) TestSpeech(own identity.OwnDevice, in SpeechInput) error {
	st, err := s.speechInput(own.Context(), in)
	if err != nil {
		return err
	}
	silence := make([]notetaker.Packet, 50)
	for i := range silence {
		silence[i].Opus = []byte{0xF8, 0xFF, 0xFE}
	}
	ogg, err := notetaker.Ogg(silence)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(own.Context(), 20*time.Second)
	defer cancel()
	if _, err := s.speech.Transcribe(ctx, st, ogg); err != nil {
		return fmt.Errorf("%w: %v", apperrs.ErrInvalid, err)
	}
	return nil
}

func (s *Service) speechInput(ctx context.Context, in SpeechInput) (SpeechService, error) {
	if err := s.requireOwner(ctx); err != nil {
		return SpeechService{}, err
	}
	stored, err := s.repo.SpeechService(ctx)
	if err != nil {
		return SpeechService{}, err
	}
	next := SpeechService{URL: in.URL, Model: in.Model}
	if in.Key != nil {
		next.Key = *in.Key
	}
	if next, err = next.clean(); err != nil || in.Key != nil || stored.Key == "" {
		return next, err
	}
	// A kept key goes only where it was given for, or whoever changes the address could read it there.
	if next.origin() != stored.origin() {
		return SpeechService{}, fmt.Errorf("%w: type the key again for another address", apperrs.ErrInvalid)
	}
	next.Key = stored.Key
	return next, nil
}

func (s *Service) saveSpeech(ctx context.Context, st SpeechService) error {
	actor, _ := identity.ActorFromCtx(ctx)
	st.UpdatedBy, st.UpdatedAt = actor.ID, s.now().UTC()
	err := s.repo.SetSpeechService(ctx, st, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicSpeechChanged, Payload: SpeechChangedEvent{
		Set: st.Set(), ChangedBy: actor.ID, ChangedAt: st.UpdatedAt,
	}})
	if err != nil {
		return err
	}
	s.stopAll(EndSettings)
	return nil
}

func (s *Service) requireOwner(ctx context.Context) error {
	actor, _ := identity.ActorFromCtx(ctx)
	owner, err := s.owners.IsInstanceOwner(ctx, actor.ID)
	if err != nil {
		return err
	}
	if !owner {
		return fmt.Errorf("%w: only the Owner sets where speech is turned into text", apperrs.ErrForbidden)
	}
	return nil
}
