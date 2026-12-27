package backups

import (
	"context"
	"errors"
	"fmt"
	"os"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// The checks a bucket's key is put through before it is saved: one per thing a backup, a restore and retention need
// the key to be allowed to do.
const (
	CheckList   = "list"
	CheckWrite  = "write"
	CheckRead   = "read"
	CheckDelete = "delete"
)

// ErrCheckOnOwnDevice keeps a token from aiming a request signed with the saved key at an address of its choice.
var ErrCheckOnOwnDevice = fmt.Errorf("%w: check a bucket in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// Check runs one named check of a form's values against the bucket and stores nothing; it needs instance:write. A
// refusal comes back as invalid with the storage's own reason, so the form says which permission the key lacks.
func (s *Service) Check(own identity.OwnDevice, check string, p Patch) (string, error) {
	ctx := own.Context()
	if err := s.require(ctx, permissions.InstanceWrite); err != nil {
		return "", err
	}
	cur, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return "", err
	}
	next, err := apply(cur, p)
	if err != nil {
		return "", err
	}
	if !next.Configured() {
		return "", fmt.Errorf("%w: the checks need the endpoint, the bucket, the access key id and the secret access key", apperrs.ErrInvalid)
	}
	bucket, err := s.open(ctx, next)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, reachTimeout)
	defer cancel()
	detail, err := runCheck(ctx, bucket, check)
	if err != nil && !errors.Is(err, apperrs.ErrInvalid) {
		return "", fmt.Errorf("%w: %s", apperrs.ErrInvalid, reason(err))
	}
	return detail, err
}

func runCheck(ctx context.Context, bucket Bucket, check string) (string, error) {
	if check == CheckList {
		found, err := bucket.List(ctx)
		if err != nil || len(found) == 0 {
			return "", err
		}
		return fmt.Sprintf("%d backups are here already and will join the list", len(found)), nil
	}
	if check != CheckWrite && check != CheckRead && check != CheckDelete {
		return "", fmt.Errorf("%w: check is one of %s, %s, %s or %s", apperrs.ErrInvalid, CheckList, CheckWrite, CheckRead, CheckDelete)
	}
	return "", probe(ctx, bucket, check)
}

// probe uploads a few bytes under a name no backup has, then reads or deletes them as the check asks; each check
// brings its own probe, so they run side by side.
func probe(ctx context.Context, bucket Bucket, check string) error {
	file, err := os.CreateTemp("", "nexul-backup-check-*")
	if err != nil {
		return fmt.Errorf("write the probe: %w", err)
	}
	defer func() { _ = os.Remove(file.Name()) }() //nolint:errcheck // best-effort: a temp file the system clears anyway
	if _, err := file.WriteString("nexul backup check"); err != nil {
		return errors.Join(fmt.Errorf("write the probe: %w", err), file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("write the probe: %w", err)
	}
	name := fmt.Sprintf("nexul-check-%s-%s.tmp", check, ids.New())
	if err := bucket.Put(ctx, name, file.Name(), check); err != nil {
		return err
	}
	if check == CheckDelete {
		return bucket.Delete(ctx, name)
	}
	//nolint:errcheck // best-effort from here: a key that cannot delete fails the delete check, which says the probes were left
	defer func() { _ = bucket.Delete(context.WithoutCancel(ctx), name) }()
	if check == CheckWrite {
		return nil
	}
	stored, err := bucket.Get(ctx, name, file.Name()+".read")
	defer func() { _ = os.Remove(file.Name() + ".read") }() //nolint:errcheck // best-effort: a temp file the system clears anyway
	if err == nil && stored != check {
		return errors.New("the storage did not return the checksum stored with the object, so a download could not be checked")
	}
	return err
}

// open dials the bucket a form names, reading a secret reference from its manager now.
func (s *Service) open(ctx context.Context, st Settings) (Bucket, error) {
	if kind, ref := secretref.Parse(st.SecretAccessKey); s.cfg.Secrets != nil && kind == secretref.Reference {
		secret, err := s.cfg.Secrets.Read(ctx, st.SecretAccessKey)
		if err != nil {
			return nil, fmt.Errorf("%w: secret access key: %s", apperrs.ErrInvalid, secretref.Reason(secretref.ManagerName(ref.Scheme), err))
		}
		st.SecretAccessKey = secret
	}
	bucket, err := s.cfg.Dial(st)
	if err != nil {
		return nil, fmt.Errorf("%w: the bucket could not be reached: %s", apperrs.ErrInvalid, reason(err))
	}
	return bucket, nil
}
