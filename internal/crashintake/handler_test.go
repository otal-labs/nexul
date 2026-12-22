package crashintake

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestHandler_Intake_AFailureSaysWhetherToSendTheReportAgain(t *testing.T) {
	report, err := json.Marshal(validPost())
	require.NoError(t, err)
	body := `{"project_id":"p1",` + strings.TrimPrefix(string(report), "{")
	tests := []struct {
		name       string
		findErr    error
		status     int
		code, says string
	}{
		{"the server's own failure", errors.New("disk I/O error"), http.StatusServiceUnavailable, "SEND_AGAIN", "safe to send it again"},
		{"a refusal", fmt.Errorf("%w: tickets:read required", apperrs.ErrForbidden), http.StatusForbidden, "FORBIDDEN", "tickets:read required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newTestService(&fakeDesk{findErr: tt.findErr}, newFakeNotes(), fakeFixes{})
			rec := httptest.NewRecorder()
			NewHandler(svc).Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/crash-reports", strings.NewReader(body)))

			assert.Equal(t, tt.status, rec.Code)
			assert.Contains(t, rec.Body.String(), `"code":"`+tt.code+`"`)
			assert.Contains(t, rec.Body.String(), tt.says)
			assert.NotContains(t, rec.Body.String(), "disk I/O")
		})
	}
}
