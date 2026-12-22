package tenancy

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func HashInvitationToken(raw string) (string, error) {
	token, err := uuid.Parse(raw)
	if err != nil || token.Version() != 4 {
		return "", fmt.Errorf("%w: invalid invitation token", apperrs.ErrInvalid)
	}
	return crypto.Digest(token.String()), nil
}
