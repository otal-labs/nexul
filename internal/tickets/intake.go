package tickets

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ratelimit"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// IntakePath is where a project's intake form is served to strangers (ADR 0300).
const IntakePath = "/pub/intake/"

// IntakeLabel marks every ticket an intake form filed.
const IntakeLabel = "intake-form"

// What one submission may carry; the handler refuses a body over MaxIntakeBytes before reading it.
const (
	MaxIntakeTitle       = 200
	MaxIntakeDescription = 10_000
	MaxIntakeEmail       = 254
	MaxIntakePageURL     = 2000
	MaxIntakeFiles       = 3
	MaxIntakeFileBytes   = 2 << 20
	MaxIntakeBytes       = MaxIntakeFiles*MaxIntakeFileBytes + 64<<10
	maxIntakeFormTitle   = 120
	// A form takes a burst of 10 and then one every 6 seconds, whoever sends them, so a flood fills no backlog.
	intakePerSecond = 1.0 / 6
	intakeBurst     = 10
	// A form files at most this many reports and image bytes a day, read from the database so a restart forgets none.
	MaxIntakePerDay      = 200
	MaxIntakeBytesPerDay = 200 << 20
)

// intakeImages are the files a stranger may attach: images the browser shows inline and never runs.
var intakeImages = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// intakeSite is a form's address: 22 base64url characters, 128 random bits, unrelated to any id.
var intakeSite = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// IntakeForm is a project's one public form; Site is empty while it is off.
type IntakeForm struct {
	ProjectID string    `json:"project_id"`
	Title     string    `json:"title"`
	Public    bool      `json:"public"`
	URL       string    `json:"url,omitempty"`
	Site      string    `json:"-"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// IntakeFormInput is what an Owner saves.
type IntakeFormInput struct {
	Title  string `json:"title"`
	Public bool   `json:"public"`
}

// IntakeSubmission is a stranger's report, every field their text; PageURL is the page the widget was sent from.
type IntakeSubmission struct {
	Title       string
	Description string
	Email       string
	PageURL     string
	Files       []IntakeFile
	// Cap is today's caps the filing is held to, set by SubmitIntake.
	Cap *IntakeCap
}

// IntakeCap is what a project's intake form may still file: the reports filed since Since stay under Reports, and
// their images' bytes plus Adding under Bytes. The write that inserts the ticket counts them, so reports filed at the
// same moment, by any server on the database, can't pass it.
type IntakeCap struct {
	Since   time.Time
	Reports int
	Bytes   int64
	Adding  int64
}

// ErrIntakeCap is a report past its form's caps for today.
var ErrIntakeCap = fmt.Errorf("%w: this form has taken all the reports it can today; try again tomorrow", apperrs.ErrRateLimited)

// IntakeFile is one attached image.
type IntakeFile struct {
	Name string
	Data []byte
}

// IntakeFormChangedEvent is the ticket.intake_form_changed payload.
type IntakeFormChangedEvent struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace of the form's project."`
	ProjectID   string `json:"project_id" jsonschema:"The project whose intake form changed."`
	Public      bool   `json:"public" jsonschema:"Whether strangers may send the form now."`
	ActorID     string `json:"actor_id" jsonschema:"Who changed it."`
}

// IntakeStore persists intake forms.
type IntakeStore interface {
	// IntakeForm is the project's form; ErrNotFound before one is saved.
	IntakeForm(ctx context.Context, projectID string) (*IntakeForm, error)
	// IntakeFormBySite is the form at site; ErrNotFound for any other address, an off form's and an archived
	// workspace's included.
	IntakeFormBySite(ctx context.Context, site string) (*IntakeForm, error)
	SaveIntakeForm(ctx context.Context, f *IntakeForm, evts ...eventbus.OutboxEvent) error
}

// IntakeDesk files a submission as a ticket in the project's backlog with its files, for no person.
type IntakeDesk interface {
	FileIntake(ctx context.Context, projectID string, sub IntakeSubmission) (string, error)
}

// intakeState is the Service's intake wiring; limits is by project.
type intakeState struct {
	store       IntakeStore
	desk        IntakeDesk
	instanceURL func(context.Context) (string, error)
	limits      *ratelimit.Keyed
	// saving has a project's form saved one save after the other, so it never has two addresses.
	saving turns.Turns
}

// SetIntake wires intake forms; unwired, no project has one and every address is not found.
func (s *Service) SetIntake(store IntakeStore, desk IntakeDesk, instanceURL func(context.Context) (string, error)) {
	s.intake = &intakeState{store: store, desk: desk, instanceURL: instanceURL, limits: ratelimit.NewKeyed(intakePerSecond, intakeBurst, 0)}
}

// IntakeForm reads a project's form (tickets:read).
func (s *Service) IntakeForm(ctx context.Context, projectID string) (*IntakeForm, error) {
	if err := s.requireIntake(ctx, projectID, permissions.TicketsRead); err != nil {
		return nil, err
	}
	f, err := s.intake.store.IntakeForm(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return &IntakeForm{ProjectID: projectID}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("intake form of project %s: %w", projectID, err)
	}
	s.withIntakeURL(ctx, f)
	return f, nil
}

var errIntakeFormOnOwnDevice = fmt.Errorf("%w: an intake form is changed only by a person signed in to the web or phone app; change it there", apperrs.ErrForbidden)

// SaveIntakeForm sets the form's title and whether strangers may send it (tickets:publish, from a person's own web or
// phone session). Switching it on mints a new address; switching it off drops it, so an old link never comes back.
func (s *Service) SaveIntakeForm(own identity.OwnDevice, projectID string, in IntakeFormInput) (*IntakeForm, error) {
	ctx := own.Context()
	a, _ := identity.ActorFromCtx(ctx)
	if err := s.requireIntake(ctx, projectID, permissions.TicketsPublish); err != nil {
		return nil, err
	}
	title, err := intakeLine(in.Title, "title", maxIntakeFormTitle, true)
	if err != nil {
		return nil, err
	}
	defer s.intake.saving.Take(projectID)()
	f, err := s.intake.store.IntakeForm(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		f, err = &IntakeForm{ProjectID: projectID}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("intake form of project %s: %w", projectID, err)
	}
	f.Title, f.UpdatedBy, f.UpdatedAt = title, a.ID, s.now().UTC()
	switch {
	case !in.Public:
		f.Site = ""
	case f.Site == "":
		f.Site = crypto.RandomToken(16)
	}
	e := IntakeFormChangedEvent{ProjectID: projectID, Public: in.Public, ActorID: a.ID}
	if s.messages != nil {
		if e.WorkspaceID, err = s.messages.WorkspaceOf(ctx, projectID); err != nil {
			return nil, fmt.Errorf("find workspace of project %s: %w", projectID, err)
		}
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicIntakeFormChanged, Payload: e}
	if err := s.intake.store.SaveIntakeForm(ctx, f, evt); err != nil {
		return nil, fmt.Errorf("save intake form of project %s: %w", projectID, err)
	}
	s.withIntakeURL(ctx, f)
	return f, nil
}

// PublicIntakeForm is the form at site as a stranger reads it: its title alone. It is read fresh every time, so a form
// switched off answers the next request as an address that never existed.
func (s *Service) PublicIntakeForm(ctx context.Context, site string) (*IntakeForm, error) {
	if s.intake == nil || !intakeSite.MatchString(site) {
		return nil, fmt.Errorf("intake form %s: %w", site, apperrs.ErrNotFound)
	}
	f, err := s.intake.store.IntakeFormBySite(ctx, site)
	if err != nil {
		return nil, fmt.Errorf("intake form %s: %w", site, err)
	}
	return &IntakeForm{ProjectID: f.ProjectID, Title: f.Title, Public: true}, nil
}

// SubmitIntake files a stranger's submission to the form at site as a ticket in its project's backlog, labelled and
// reported as a form's, which fences its text in every prompt and starts no auto play (ADR 0300).
func (s *Service) SubmitIntake(ctx context.Context, site string, sub IntakeSubmission) (string, error) {
	f, err := s.PublicIntakeForm(ctx, site)
	if err != nil {
		return "", err
	}
	if sub, err = cleanSubmission(sub); err != nil {
		return "", err
	}
	if !s.intake.limits.Of(f.ProjectID).Allow() {
		return "", fmt.Errorf("%w: this form is busy; try again in a minute", apperrs.ErrRateLimited)
	}
	var size int64
	for _, file := range sub.Files {
		size += int64(len(file.Data))
	}
	// ponytail: images are attached after the ticket's write, so reports filed at the same moment may pass the bytes cap by their own images.
	sub.Cap = &IntakeCap{Since: s.now().Add(-24 * time.Hour), Reports: MaxIntakePerDay, Bytes: MaxIntakeBytesPerDay, Adding: size}
	id, err := s.intake.desk.FileIntake(ctx, f.ProjectID, sub)
	if err != nil {
		return id, fmt.Errorf("file intake submission in project %s: %w", f.ProjectID, err)
	}
	return id, nil
}

func cleanSubmission(sub IntakeSubmission) (IntakeSubmission, error) {
	var err error
	if sub.Title, err = intakeLine(sub.Title, "title", MaxIntakeTitle, true); err != nil {
		return sub, err
	}
	sub.Description = typedText(sub.Description)
	if !utf8.ValidString(sub.Description) || utf8.RuneCountInString(sub.Description) > MaxIntakeDescription {
		return sub, fmt.Errorf("%w: the description is at most %d characters", apperrs.ErrInvalid, MaxIntakeDescription)
	}
	if strings.ContainsFunc(strings.ReplaceAll(sub.Description, "\r", ""), fence.Hidden) {
		return sub, fmt.Errorf("%w: the description holds characters that cannot be seen", apperrs.ErrInvalid)
	}
	if sub.Email, err = intakeLine(sub.Email, "email", MaxIntakeEmail, false); err != nil {
		return sub, err
	}
	if sub.Email != "" {
		a, err := mail.ParseAddress(sub.Email)
		if err != nil || a.Address != sub.Email {
			return sub, fmt.Errorf("%w: the email is not an address", apperrs.ErrInvalid)
		}
	}
	if sub.PageURL, err = intakePage(sub.PageURL); err != nil {
		return sub, err
	}
	if sub.PageURL != "" {
		sub.Description = strings.TrimSpace(sub.Description + "\n\nSent from <" + sub.PageURL + ">")
	}
	return sub, checkIntakeFiles(sub.Files)
}

// intakePage is the web address of the page a report was sent from, "" for none.
func intakePage(raw string) (string, error) {
	if utf8.RuneCountInString(raw) > MaxIntakePageURL {
		// The reader never typed it and cannot shorten it, and what follows the path is what makes one this long.
		raw = raw[:strings.IndexAny(raw+"?", "?#")]
	}
	if u, err := url.Parse(raw); err == nil && utf8.RuneCountInString(raw) > MaxIntakePageURL {
		raw = (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
	}
	line, err := intakeLine(raw, "page address", MaxIntakePageURL, false)
	if err != nil || line == "" {
		return "", err
	}
	u, err := url.Parse(line)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%w: the page address is not a web address", apperrs.ErrInvalid)
	}
	return u.String(), nil
}

// checkIntakeFiles admits images a browser shows and never runs, by their bytes rather than the name or type sent.
func checkIntakeFiles(files []IntakeFile) error {
	if len(files) > MaxIntakeFiles {
		return fmt.Errorf("%w: at most %d files", apperrs.ErrInvalid, MaxIntakeFiles)
	}
	for _, file := range files {
		if len(file.Data) > MaxIntakeFileBytes || !intakeImages[http.DetectContentType(file.Data)] {
			return fmt.Errorf("%w: each file is a PNG, JPEG, GIF or WebP image of at most %d MB", apperrs.ErrInvalid, MaxIntakeFileBytes>>20)
		}
	}
	return nil
}

// intakeLine is one line of at most maxRunes characters.
func intakeLine(raw, what string, maxRunes int, required bool) (string, error) {
	line := strings.TrimSpace(raw)
	switch {
	case required && line == "":
		return "", fmt.Errorf("%w: the %s is required", apperrs.ErrInvalid, what)
	case !utf8.ValidString(line) || utf8.RuneCountInString(line) > maxRunes:
		return "", fmt.Errorf("%w: the %s is at most %d characters", apperrs.ErrInvalid, what, maxRunes)
	case strings.ContainsAny(line, fence.LineBreaks):
		return "", fmt.Errorf("%w: the %s is one line", apperrs.ErrInvalid, what)
	case strings.ContainsFunc(line, fence.Hidden):
		return "", fmt.Errorf("%w: the %s holds characters that cannot be seen", apperrs.ErrInvalid, what)
	}
	return line, nil
}

func (s *Service) requireIntake(ctx context.Context, projectID string, action permissions.Action) error {
	if s.intake == nil {
		return fmt.Errorf("%w: intake forms are not available on this server", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(projectID) == "" {
		return fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, action); err != nil {
		return fmt.Errorf("intake form of project %s: %w", projectID, err)
	}
	return nil
}

// withIntakeURL sets the form's address while it is on, a path alone when the instance has no address yet.
func (s *Service) withIntakeURL(ctx context.Context, f *IntakeForm) {
	f.Public, f.URL = f.Site != "", ""
	if !f.Public {
		return
	}
	f.URL = IntakePath + f.Site
	if s.intake.instanceURL == nil {
		return
	}
	if base, err := s.intake.instanceURL(ctx); err == nil && base != "" {
		f.URL = strings.TrimRight(base, "/") + f.URL
	}
}
