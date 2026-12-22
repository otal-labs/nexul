package httpx

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestReply_WritesTheErrorOrTheValueNeverBoth(t *testing.T) {
	t.Parallel()
	refused := fmt.Errorf("%w: stack-1", apperrs.ErrNotFound)
	for name, tc := range map[string]struct {
		end  func(w http.ResponseWriter)
		code int
		body string
	}{
		"a value":                {func(w http.ResponseWriter) { Reply(w, http.StatusCreated, map[string]int{"n": 1}, nil) }, http.StatusCreated, `{"n":1}`},
		"a value with an error":  {func(w http.ResponseWriter) { Reply(w, http.StatusCreated, map[string]int{"n": 1}, refused) }, http.StatusNotFound, ""},
		"nothing":                {func(w http.ResponseWriter) { NoContent(w, nil) }, http.StatusNoContent, ""},
		"nothing, with an error": {func(w http.ResponseWriter) { NoContent(w, refused) }, http.StatusNotFound, ""},
	} {
		rec, wanted := httptest.NewRecorder(), httptest.NewRecorder()
		tc.end(rec)
		assert.Equal(t, tc.code, rec.Code, name)
		if tc.code == http.StatusNotFound {
			WriteError(wanted, refused)
			tc.body = wanted.Body.String()
		}
		assert.Equal(t, tc.body, rec.Body.String(), name)
	}
}
