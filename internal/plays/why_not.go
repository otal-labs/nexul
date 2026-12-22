package plays

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

var (
	// lacksRight is a gate's own refusal: the permission's id and nothing a person could act on.
	lacksRight = regexp.MustCompile(`^[a-z_]+:[a-z_]+ required\b`)
	// lostSight is a read of the play or of what it runs on that its person is refused as not found, by id.
	lostSight = regexp.MustCompile(`^get (play|ticket|doc|project|case) `)
)

// whyNot is why a run of personID's did not start or go on, in a sentence for whoever reads its target: a goal's piece, a
// pipeline, an attempt, a case and any queued run keep it as their reason.
func (r *Runner) whyNot(ctx context.Context, personID, playLabel string, on TargetType, err error) string {
	status, _, said := httpx.Answer(err)
	if status == http.StatusInternalServerError {
		return err.Error()
	}
	if errors.Is(err, apperrs.ErrForbidden) && lacksRight.MatchString(said) {
		return fmt.Sprintf("%s may no longer run %s here; someone who manages the play or their roles can let them again", r.login(ctx, personID), playLabel)
	}
	if errors.Is(err, apperrs.ErrNotFound) && lostSight.MatchString(said) {
		return fmt.Sprintf("%s can no longer open this %s or the play %s", r.login(ctx, personID), on, playLabel)
	}
	return said
}
