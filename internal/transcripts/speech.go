package transcripts

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"time"

	"github.com/otal-labs/nexul/internal/livekit/notetaker"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
)

// speechTimeout bounds one request; a Whisper server on a small machine takes about as long as the speech lasts.
const speechTimeout = 60 * time.Second

// errSpeechRefused is an answer the next request would get too, so notes stop at the first one.
var errSpeechRefused = errors.New("the speech address refuses calls")

// endpoint is where the OpenAI format takes a file, under the address's base.
const endpoint = "/audio/transcriptions"

// SpeechClient sends sound to the Owner's address in the OpenAI transcription format.
type SpeechClient struct{ client *modelservice.Client }

// NewSpeechClient dials the Owner's address by the rules every model they point Nexul at has (ADR 0551).
func NewSpeechClient() *SpeechClient {
	return &SpeechClient{client: modelservice.NewClient(speechTimeout)}
}

// Transcribe returns what one Ogg Opus file says; its errors never quote the answer, which could hold what was said.
func (c *SpeechClient) Transcribe(ctx context.Context, s SpeechService, ogg []byte) (string, error) {
	body, contentType, err := speechForm(s.Model, ogg)
	if err != nil {
		return "", err
	}
	var out struct {
		Text *string `json:"text"`
	}
	if err := c.client.Post(ctx, s.Settings, endpoint, contentType, body, &out); err != nil {
		return "", weighed(err)
	}
	if out.Text == nil {
		return "", errors.New("the address answered without a text; pick a model that transcribes speech")
	}
	return fence.Plain(*out.Text, maxLine), nil
}

// weighed is what a failure means for the stretch and for the notes: worth a second try, or no use going on.
func weighed(err error) error {
	var f *modelservice.Failure
	if !errors.As(err, &f) {
		return err
	}
	switch {
	case f.Status == 0 || f.Status == http.StatusTooManyRequests || f.Status >= 500:
		return apperrs.Retryable(f)
	case f.Status == http.StatusUnauthorized || f.Status == http.StatusForbidden || f.Status == http.StatusNotFound || (f.Status >= 300 && f.Status < 400):
		return fmt.Errorf("%w: %w", errSpeechRefused, f)
	}
	return f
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
	URL    string `json:"url"`
	Model  string `json:"model"`
	KeySet bool   `json:"key_set"`
}

// SpeechTried is an address that answered a test with text.
type SpeechTried struct {
	TookMS int64 `json:"took_ms"`
}

func viewOf(s SpeechService) SpeechView {
	return SpeechView{URL: s.URL, Model: s.Model, KeySet: s.Key != ""}
}

// Speech reads the setting; only the Owner may.
func (s *Service) Speech(ctx context.Context) (SpeechView, error) {
	if err := s.requireOwner(ctx); err != nil {
		return SpeechView{}, err
	}
	st, err := s.repo.SpeechService(ctx)
	return viewOf(st), err
}

// SetSpeech saves the address once it answers. Notes running anywhere stop, since their notice names the address they
// started with.
func (s *Service) SetSpeech(own identity.OwnDevice, p modelservice.Patch) (SpeechView, error) {
	ctx := own.Context()
	if err := s.requireOwner(ctx); err != nil {
		return SpeechView{}, err
	}
	s.savingSpeech.Lock()
	defer s.savingSpeech.Unlock()
	st, _, err := s.trySpeech(ctx, p)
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
	s.savingSpeech.Lock()
	defer s.savingSpeech.Unlock()
	return s.saveSpeech(own.Context(), SpeechService{})
}

// TestSpeech tries the address as typed over the saved one, and stores nothing.
func (s *Service) TestSpeech(own identity.OwnDevice, p modelservice.Patch) (SpeechTried, error) {
	if err := s.requireOwner(own.Context()); err != nil {
		return SpeechTried{}, err
	}
	_, tried, err := s.trySpeech(own.Context(), p)
	return tried, err
}

// trySpeech sends a second of silence, never anyone's voice; a failure is the Owner's to fix, so it comes back as invalid.
func (s *Service) trySpeech(ctx context.Context, p modelservice.Patch) (SpeechService, SpeechTried, error) {
	cur, err := s.repo.SpeechService(ctx)
	if err != nil {
		return SpeechService{}, SpeechTried{}, err
	}
	next, err := p.Over(cur.Settings)
	if err != nil {
		return SpeechService{}, SpeechTried{}, err
	}
	silence := make([]notetaker.Packet, 50)
	for i := range silence {
		silence[i].Opus = []byte{0xF8, 0xFF, 0xFE}
	}
	ogg, err := notetaker.Ogg(silence)
	if err != nil {
		return SpeechService{}, SpeechTried{}, err
	}
	key, err := s.secrets.Read(ctx, next.Key)
	if err != nil {
		return SpeechService{}, SpeechTried{}, fmt.Errorf("%w: %w", apperrs.ErrInvalid, errKeyUnread)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	start := s.now()
	tried := next
	tried.Key = key
	if _, err := s.speech.Transcribe(ctx, SpeechService{Settings: tried}, ogg); err != nil {
		return SpeechService{}, SpeechTried{}, fmt.Errorf("%w: %v", apperrs.ErrInvalid, err)
	}
	return SpeechService{Settings: next}, SpeechTried{TookMS: s.now().Sub(start).Milliseconds()}, nil
}

var errKeyUnread = errors.New("the key could not be read from its secrets manager")

// hear turns one stretch into text at st. A key the address refuses is read from its manager again, which may have
// changed it mid-call.
func (s *Service) hear(ctx context.Context, st SpeechService, ogg []byte) (string, error) {
	key, err := s.secrets.Value(ctx, st.Key)
	if err != nil {
		return "", apperrs.Retryable(errKeyUnread)
	}
	st.Key = key
	text, err := s.speech.Transcribe(ctx, st, ogg)
	var f *modelservice.Failure
	if !errors.As(err, &f) || f.Status != http.StatusUnauthorized {
		return text, err
	}
	s.refreshing.Lock()
	// Whoever spoke may leave themselves out meanwhile, and the others still need the key.
	fresh, ok := s.secrets.Refresh(context.WithoutCancel(ctx), key)
	s.refreshing.Unlock()
	if !ok {
		return text, err
	}
	st.Key = fresh
	return s.speech.Transcribe(ctx, st, ogg)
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
