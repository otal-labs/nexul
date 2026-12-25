package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// openOrLost opens a sealed setting, "" for one never set. One sealed under another auth secret, as after a restore onto
// a new machine without its auth-secret file, is lost: it reads as never set, so its page opens and it can be entered
// again. The stored value stays until then, and opens again once the old file is back.
func openOrLost(ctx context.Context, encKey []byte, sealed, what string) (plain string, lost bool, err error) {
	if sealed == "" {
		return "", false, nil
	}
	b, err := crypto.Decrypt(encKey, sealed)
	if errors.Is(err, crypto.ErrDecrypt) {
		slog.DebugContext(ctx, "a stored secret cannot be unsealed with this auth secret; enter it again", "secret", what)
		return "", true, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("open %s: %w", what, err)
	}
	return string(b), false, nil
}

// openAllOrNone is openOrLost for a credential of several parts, which is no use without one of them: a lost part makes
// the whole of it ErrNotFound, as if it was never connected, wrapping crypto.ErrDecrypt for whoever counts the lost.
func openAllOrNone(ctx context.Context, encKey []byte, what string, sealed ...string) ([]string, error) {
	out := make([]string, len(sealed))
	for i, part := range sealed {
		plain, lost, err := openOrLost(ctx, encKey, part, what)
		if err != nil {
			return nil, err
		}
		if lost {
			return nil, fmt.Errorf("%w: %s has to be connected again: %w", apperrs.ErrNotFound, what, crypto.ErrDecrypt)
		}
		out[i] = plain
	}
	return out, nil
}
