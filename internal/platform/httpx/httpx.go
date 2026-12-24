// Package httpx provides the JSON/error adapter helpers shared by the domain HTTP gateways (ADR 0019).
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
)

// Envelope is the error body every adapter returns.
type Envelope struct {
	Message string `json:"message"`
	Code    string `json:"code"`
	// Errors keys the message under the input that caused it, so a form can show it on that field.
	Errors map[string][]string `json:"errors,omitempty"`
	// Details is the error's structured side when it has one (DetailedError), so a client never parses the message.
	Details any `json:"details,omitempty"`
	// RequestID names the request's one log line, so a person reporting a failure can quote it.
	RequestID string `json:"request_id,omitempty"`
}

// DetailedError is a domain error that carries structured fields for the envelope's details.
type DetailedError interface {
	ErrorDetails() any
}

// WriteJSON encodes v through jsonx, so a nil slice reaches the browser as [] rather than null.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	b, err := jsonx.Marshal(v)
	if err != nil {
		noteCause(w, http.StatusInternalServerError, fmt.Errorf("encode response: %w", err))
		http.Error(w, "encode response", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b) //nolint:errcheck // a failed write only means the client went away; the status is already sent
}

// WriteError maps a domain error to its status + envelope and writes it.
func WriteError(w http.ResponseWriter, err error) {
	status, code, message := mapError(err)
	WriteJSON(w, status, Envelope{Message: message, Code: code, Details: details(status, err), RequestID: noteCause(w, status, err)})
}

// OwnDevice narrows the request to its person on their own device, or writes refusal and reports false (ADR 0309).
func OwnDevice(w http.ResponseWriter, r *http.Request, refusal error) (identity.OwnDevice, bool) {
	own, ok := identity.OwnDeviceFrom(r.Context())
	if !ok {
		WriteError(w, refusal)
	}
	return own, ok
}

// WriteFieldError is WriteError with the message also keyed under the input field that caused it.
func WriteFieldError(w http.ResponseWriter, err error, field string) {
	status, code, message := mapError(err)
	WriteJSON(w, status, Envelope{Message: message, Code: code, Errors: map[string][]string{field: {message}}, Details: details(status, err), RequestID: noteCause(w, status, err)})
}

// noteCause leaves a 5xx's err with the server's observer (logging.Observe) for its one log line, and returns the
// request's id for the body; a 4xx carries it in the header alone, so two refusals stay byte for byte the same.
func noteCause(w http.ResponseWriter, status int, err error) string {
	if status < http.StatusInternalServerError {
		return ""
	}
	if o, ok := beneath[interface{ NoteCause(error) string }](w); ok {
		return o.NoteCause(err)
	}
	return ""
}

// NoteIntended tells the server's observer (logging.Observe) that the 5xx w is about to answer is the feature working, so
// it logs no failure.
func NoteIntended(w http.ResponseWriter) {
	if o, ok := beneath[interface{ NoteIntended() }](w); ok {
		o.NoteIntended()
	}
}

// details stays empty on a 500, whose message is hidden too.
func details(status int, err error) any {
	var d DetailedError
	if status == http.StatusInternalServerError || !errors.As(err, &d) {
		return nil
	}
	return d.ErrorDetails()
}

// MaxJSONBody is the most DecodeJSON reads: above the largest body a client sends (a 10 MB image as base64), so the
// decoder never holds whatever a caller chooses to send.
const MaxJSONBody = 32 << 20

// StrangerBody is the most a route with no session reads of a JSON body: its codes and tokens are a few hundred bytes.
const StrangerBody = 64 << 10

// ErrTooLarge is a body past its route's cap, which WriteError answers 413.
var ErrTooLarge = errors.New("the request body is too large")

// DecodeJSON reads a JSON request body of at most MaxJSONBody, or the smaller cap its route set, rejecting a malformed
// body as ErrInvalid (HTTP 400) and a larger one as ErrTooLarge (HTTP 413).
func DecodeJSON(r *http.Request, v any) error {
	err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, MaxJSONBody)).Decode(v)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return ErrTooLarge
	}
	if errors.Is(err, ErrBodyCut) {
		return ErrBodyCut
	}
	if err != nil {
		return fmt.Errorf("%w: invalid json body", apperrs.ErrInvalid)
	}
	return nil
}

// LimitBody caps the body every request to next may send at maxBytes, before a byte of it is read.
func LimitBody(maxBytes int64, next http.Handler) http.Handler {
	return WithRoutes(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
		next.ServeHTTP(w, r)
	}), RoutesOf(next))
}

// Message is the text WriteError would send for err, "internal error" for one that is not a known sentinel; for a
// result that carries a failure per item.
func Message(err error) string {
	_, _, message := Answer(err)
	return message
}

func mapError(err error) (status int, code, message string) {
	status, code, message = Answer(err)
	var coded *apperrs.Coded
	if status != http.StatusInternalServerError && errors.As(err, &coded) {
		code = coded.Code
	}
	return status, code, message
}

// Answer is the status, code and text a failure is answered with by its class, 500 and "internal error" for one that has
// none: the one mapping the HTTP gateway and the MCP adapter share, so neither hides a cause the other gives.
func Answer(err error) (status int, code, message string) {
	switch {
	case errors.Is(err, apperrs.ErrNotFound):
		return http.StatusNotFound, "NOT_FOUND", withoutClasses(err)
	case errors.Is(err, apperrs.ErrConflict):
		return http.StatusConflict, "CONFLICT", withoutClasses(err)
	case errors.As(err, new(*apperrs.RefusedElsewhereError)):
		return http.StatusForbidden, "FORBIDDEN", withoutClasses(err)
	case errors.Is(err, apperrs.ErrUnauthorized):
		return http.StatusUnauthorized, "UNAUTHORIZED", withoutClasses(err)
	case errors.Is(err, apperrs.ErrForbidden):
		return http.StatusForbidden, "FORBIDDEN", withoutClasses(err)
	case errors.Is(err, apperrs.ErrInvalid):
		return http.StatusBadRequest, "INVALID", withoutClasses(err)
	case errors.Is(err, apperrs.ErrRateLimited):
		return http.StatusTooManyRequests, "RATE_LIMITED", withoutClasses(err)
	case errors.Is(err, apperrs.ErrRetryable):
		return http.StatusServiceUnavailable, "RETRYABLE", withoutClasses(err)
	case errors.Is(err, ErrTooLarge):
		return http.StatusRequestEntityTooLarge, "TOO_LARGE", ErrTooLarge.Error()
	case errors.Is(err, ErrBodyCut):
		return http.StatusRequestTimeout, "TIMEOUT", ErrBodyCut.Error()
	case errors.Is(err, apperrs.ErrFatal):
		return http.StatusUnprocessableEntity, "FATAL", withoutClasses(err)
	default:
		return http.StatusInternalServerError, "INTERNAL", "internal error"
	}
}

// ClientAddr is the client's IP: the peer's, or the one TrustProxies read from a trusted proxy's header.
func ClientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// classes are the sentinels' words a wrapped error carries before its cause, such as "fatal: retryable: ".
var classes = []error{apperrs.ErrNotFound, apperrs.ErrConflict, apperrs.ErrUnauthorized, apperrs.ErrForbidden,
	apperrs.ErrInvalid, apperrs.ErrRetryable, apperrs.ErrFatal, apperrs.ErrRateLimited}

// lostName is a not-found cause that only names a thing, such as `project p1`: without its class word it says nothing.
var lostName = regexp.MustCompile(`: not found: ((?:[a-z]+ ){1,2}(?:"[^"]*"|\S+))$`)

// withoutClasses drops every class word a cause follows, wherever a caller wrapped it, since the code already names the
// class. One that ends the message is all it says, so it stays, and a name nobody found says so after it.
func withoutClasses(err error) string {
	msg := ": " + err.Error()
	if m := lostName.FindStringSubmatch(msg); m != nil && !strings.HasPrefix(m[1], "no ") && !strings.HasPrefix(m[1], "unknown ") {
		msg += " not found"
	}
	for before := ""; before != msg; {
		before = msg
		for _, c := range classes {
			msg = strings.ReplaceAll(msg, ": "+c.Error()+": ", ": ")
		}
	}
	return msg[len(": "):]
}
