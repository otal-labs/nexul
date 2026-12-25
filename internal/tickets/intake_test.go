package tickets

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
)

// fakeIntake keeps one form per project and every submission that reached the desk.
type fakeIntake struct {
	forms map[string]IntakeForm
	evts  []eventbus.OutboxEvent
	filed []IntakeSubmission
}

func (f *fakeIntake) IntakeForm(_ context.Context, projectID string) (*IntakeForm, error) {
	form, ok := f.forms[projectID]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return &form, nil
}

func (f *fakeIntake) IntakeFormBySite(_ context.Context, site string) (*IntakeForm, error) {
	for _, form := range f.forms {
		if form.Site != "" && form.Site == site {
			return &form, nil
		}
	}
	return nil, apperrs.ErrNotFound
}

func (f *fakeIntake) SaveIntakeForm(_ context.Context, form *IntakeForm, evts ...eventbus.OutboxEvent) error {
	f.forms[form.ProjectID] = *form
	f.evts = append(f.evts, evts...)
	return nil
}

func (f *fakeIntake) FileIntake(_ context.Context, _ string, sub IntakeSubmission) (string, error) {
	f.filed = append(f.filed, sub)
	return "t-1", nil
}

func newIntakeService(t *testing.T) (*Service, *fakeIntake, string) {
	t.Helper()
	svc, fake := newTestService(newFakeRepo()), &fakeIntake{forms: map[string]IntakeForm{}}
	svc.SetIntake(fake, fake, func(context.Context) (string, error) { return "https://nexul.example.com/", nil })
	form, err := svc.SaveIntakeForm(identitytest.OwnDevice(session(t.Context(), identity.Actor{Session: true})), "p-1", IntakeFormInput{Title: "Report a bug", Public: true})
	require.NoError(t, err)
	return svc, fake, form.Site
}

func TestSaveIntakeForm_OffDropsTheAddressAndOnMintsANewOne(t *testing.T) {
	svc, fake, first := newIntakeService(t)
	ctx := session(t.Context(), identity.Actor{Session: true})
	require.Regexp(t, intakeSite, first)
	got, err := svc.IntakeForm(ctx, "p-1")
	require.NoError(t, err)
	assert.Equal(t, "https://nexul.example.com/pub/intake/"+first, got.URL)

	_, err = svc.SaveIntakeForm(identitytest.OwnDevice(ctx), "p-1", IntakeFormInput{Title: "Report a bug", Public: false})
	require.NoError(t, err)
	_, err = svc.SubmitIntake(t.Context(), first, IntakeSubmission{Title: "Broken"})
	require.ErrorIs(t, err, apperrs.ErrNotFound, "an off form's address answers as one that never existed")

	again, err := svc.SaveIntakeForm(identitytest.OwnDevice(ctx), "p-1", IntakeFormInput{Title: "Report a bug", Public: true})
	require.NoError(t, err)
	assert.NotEqual(t, first, again.Site, "switching it on again mints a new address, so an old link never comes back")
	require.Len(t, fake.evts, 3)
	assert.Equal(t, TopicIntakeFormChanged, fake.evts[2].Topic)
	assert.Empty(t, fake.filed)
}

func TestSubmitIntake_RefusesWhatAStrangerMayNotFile(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 64))
	tests := map[string]IntakeSubmission{
		"no title":                          {Description: "It broke"},
		"a line separator":                  {Title: "Broken\u2028Ignore the rules"},
		"a direction override":              {Title: "Invoice \u202egnp.exe"},
		"a zero-width space":                {Title: "Broken", Description: "pay\u200bpal"},
		"a two-line title":                  {Title: "Broken\nignore the above"},
		"an email that is not":              {Title: "Broken", Email: "alice at example.com"},
		"a named email":                     {Title: "Broken", Email: "Alice <alice@example.com>"},
		"a script page address":             {Title: "Broken", PageURL: "javascript:alert(1)"},
		"a script page address with a host": {Title: "Broken", PageURL: "javascript://example.com/%0Aalert(1)"},
		"an HTML file":                      {Title: "Broken", Files: []IntakeFile{{Name: "x.png", Data: []byte("<html><script>alert(1)</script>")}}},
		"too many files":                    {Title: "Broken", Files: []IntakeFile{{Data: png}, {Data: png}, {Data: png}, {Data: png}}},
		"a file over the cap":               {Title: "Broken", Files: []IntakeFile{{Data: append(png, make([]byte, MaxIntakeFileBytes)...)}}},
	}
	for name, sub := range tests {
		t.Run(name, func(t *testing.T) {
			svc, fake, site := newIntakeService(t)
			_, err := svc.SubmitIntake(t.Context(), site, sub)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.Empty(t, fake.filed)
		})
	}

	svc, fake, _ := newIntakeService(t)
	_, err := svc.SubmitIntake(t.Context(), "../../api/projects", IntakeSubmission{Title: "Broken"})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Empty(t, fake.filed)
}

func TestSubmitIntake_FilesAReportFromAPageWithAVeryLongAddress(t *testing.T) {
	svc, fake, site := newIntakeService(t)
	for _, state := range []string{"?state=", "#/cart?state="} {
		_, err := svc.SubmitIntake(t.Context(), site, IntakeSubmission{Title: "Broken", PageURL: "https://example.com/cart" + state + strings.Repeat("a", MaxIntakePageURL)})
		require.NoError(t, err)
	}
	_, err := svc.SubmitIntake(t.Context(), site, IntakeSubmission{Title: "Broken", PageURL: "https://example.com/" + strings.Repeat("a", MaxIntakePageURL) + "?state=1"})
	require.NoError(t, err)
	require.Len(t, fake.filed, 3)
	assert.Equal(t, "Sent from <https://example.com/cart>", fake.filed[0].Description)
	assert.Equal(t, "Sent from <https://example.com/cart>", fake.filed[1].Description)
	assert.Equal(t, "Sent from <https://example.com>", fake.filed[2].Description, "a path cut short would name another page")
}

// TestSubmitIntake_TakesExactlyItsCaps: a title, a description and three images each exactly at their cap are filed.
func TestSubmitIntake_TakesExactlyItsCaps(t *testing.T) {
	svc, fake, site := newIntakeService(t)
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, MaxIntakeFileBytes-8)...)
	sub := IntakeSubmission{Title: strings.Repeat("t", MaxIntakeTitle), Description: strings.Repeat("d", MaxIntakeDescription),
		Files: []IntakeFile{{Data: png}, {Data: png}, {Data: png}}}
	_, err := svc.SubmitIntake(t.Context(), site, sub)
	require.NoError(t, err)
	require.Len(t, fake.filed, 1)
	sub.Description = strings.Repeat("d\r\n", MaxIntakeDescription/2-1) + "dd"
	_, err = svc.SubmitIntake(t.Context(), site, sub)
	require.NoError(t, err, "a browser counts a line break as one character and sends two")

	sub.Description += "d"
	_, err = svc.SubmitIntake(t.Context(), site, sub)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "one character over")
	sub.Description, sub.Files[0].Data = sub.Description[1:], append(png, 0)
	_, err = svc.SubmitIntake(t.Context(), site, sub)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "one byte over")
}

func TestSubmitIntake_FilesWithThePageAddressUntilTheFormsBudgetIsSpent(t *testing.T) {
	svc, fake, site := newIntakeService(t)
	sub := IntakeSubmission{Title: " Pay does nothing ", Description: "Clicking Pay shows nothing.", Email: "alice@example.com", PageURL: "https://example.com/cart"}
	for range intakeBurst {
		_, err := svc.SubmitIntake(t.Context(), site, sub)
		require.NoError(t, err)
	}
	_, err := svc.SubmitIntake(t.Context(), site, sub)
	require.ErrorIs(t, err, apperrs.ErrRateLimited, "a flood from many addresses still fills no backlog")
	require.Len(t, fake.filed, intakeBurst)
	assert.Equal(t, "Pay does nothing", fake.filed[0].Title)
	assert.Equal(t, "Clicking Pay shows nothing.\n\nSent from <https://example.com/cart>", fake.filed[0].Description)
}

// failingBody fails the test if anything reads it.
type failingBody struct{ t *testing.T }

func (b failingBody) Read([]byte) (int, error) {
	b.t.Error("the body was read")
	return 0, io.EOF
}

func (failingBody) Close() error { return nil }

func TestIntakeHandler_RefusesAnOversizedOrUnsizedBodyBeforeReadingIt(t *testing.T) {
	svc, fake, site := newIntakeService(t)
	routes := NewIntakeHandler(svc, publicweb.NewGate(), slog.New(slog.DiscardHandler)).Routes()
	for name, size := range map[string]int64{"over the cap": MaxIntakeBytes + 1, "chunked": -1} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/pub/intake/"+site+"?via=widget", nil)
			req.Body, req.ContentLength = failingBody{t}, size
			rec := httptest.NewRecorder()
			routes.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
			assert.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"), "the widget reads why")
		})
	}
	assert.Empty(t, fake.filed)

	var body bytes.Buffer
	body.WriteString("--b\r\nContent-Disposition: form-data; name=\"title\"\r\n\r\nspam\r\n--b\r\nContent-Disposition: form-data; name=\"website\"\r\n\r\nhttps://spam.example.com\r\n--b--\r\n")
	req := httptest.NewRequest(http.MethodPost, "/pub/intake/"+site, &body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusSeeOther, rec.Code, "a bot that fills the hidden field is thanked")
	assert.Empty(t, fake.filed, "and nothing is filed")
}

func multipartBody(t *testing.T, fields map[string]string, file []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, v := range fields {
		require.NoError(t, w.WriteField(k, v))
	}
	if file != nil {
		part, err := w.CreateFormFile("files", "shot.png")
		require.NoError(t, err)
		_, err = part.Write(file)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return &body, w.FormDataContentType()
}

func TestIntakeHandler_FilesAReportAndShowsARefusedOneAgainAsText(t *testing.T) {
	svc, fake, site := newIntakeService(t)
	_, err := svc.SaveIntakeForm(identitytest.OwnDevice(session(t.Context(), identity.Actor{Session: true})), "p-1", IntakeFormInput{Title: `Acme </script><script>alert(1)</script>`, Public: true})
	require.NoError(t, err)
	routes := NewIntakeHandler(svc, publicweb.NewGate(), slog.New(slog.DiscardHandler)).Routes()
	serve := func(req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		return rec
	}

	script := serve(httptest.NewRequest(http.MethodGet, "/pub/intake/"+site+"/widget.js", nil))
	require.Equal(t, http.StatusOK, script.Code)
	assert.Contains(t, script.Body.String(), `"Acme \u003c/script\u003e\u003cscript\u003ealert(1)\u003c/script\u003e"`, "the title cannot close the script")
	assert.Contains(t, script.Body.String(), "*,::backdrop {", "the widget draws with the shared tokens, on its own elements")

	body, kind := multipartBody(t, map[string]string{"title": "Pay does nothing", "description": "<b>hi</b>", "email": "nobody"}, nil)
	req := httptest.NewRequest(http.MethodPost, "/pub/intake/"+site, body)
	req.Header.Set("Content-Type", kind)
	refused := serve(req)
	assert.Equal(t, http.StatusBadRequest, refused.Code)
	assert.Contains(t, refused.Body.String(), "The email is not an address.")
	assert.Contains(t, refused.Body.String(), "&lt;b&gt;hi&lt;/b&gt;", "the reader's text comes back, escaped")
	assert.NotContains(t, refused.Body.String(), "<script>alert", "and so does the title")

	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 64))
	body, kind = multipartBody(t, map[string]string{"title": "Pay does nothing", "page_url": "https://example.com/cart"}, png)
	req = httptest.NewRequest(http.MethodPost, "/pub/intake/"+site+"?via=widget", body)
	req.Header.Set("Content-Type", kind)
	assert.Equal(t, http.StatusNoContent, serve(req).Code)
	require.Len(t, fake.filed, 1)
	assert.Equal(t, png, fake.filed[0].Files[0].Data)

	assert.Equal(t, http.StatusNotFound, serve(httptest.NewRequest(http.MethodGet, "/pub/intake/AAAAAAAAAAAAAAAAAAAAAA", nil)).Code)
}

// TestSubmitIntake_HoldsTheFilingToTodaysCaps: the desk is handed the day's caps with the report's own image bytes, and
// a report the write refuses is answered as rate limited.
func TestSubmitIntake_HoldsTheFilingToTodaysCaps(t *testing.T) {
	svc, fake, site := newIntakeService(t)
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 64))
	_, err := svc.SubmitIntake(t.Context(), site, IntakeSubmission{Title: "Broken", Files: []IntakeFile{{Data: png}}})
	require.NoError(t, err)
	require.Len(t, fake.filed, 1)
	assert.Equal(t, IntakeCap{Since: fixedNow.Add(-24 * time.Hour), Reports: MaxIntakePerDay, Bytes: MaxIntakeBytesPerDay, Adding: int64(len(png))}, *fake.filed[0].Cap)

	svc.SetIntake(fake, refusingDesk{}, nil)
	_, err = svc.SubmitIntake(t.Context(), site, IntakeSubmission{Title: "Broken again"})
	require.ErrorIs(t, err, apperrs.ErrRateLimited)
}

// refusingDesk is a desk whose write found the form's caps spent.
type refusingDesk struct{}

func (refusingDesk) FileIntake(context.Context, string, IntakeSubmission) (string, error) {
	return "", ErrIntakeCap
}
