package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/osfile"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/version"
	"github.com/otal-labs/nexul/internal/tenancy"
)

const ownerLinkUsage = "usage: nexul-server owner-link [--db <path>] [--owner <login>] [--list]"

// ownerLinkCommand prints a sign-in link for an Owner who can't sign in (ADR 0602). It goes straight to the database, so it
// works beside a running server and with no secret but the machine itself. nexul server owner-link runs it.
func ownerLinkCommand(args []string, out io.Writer) (err error) {
	fs := flag.NewFlagSet("owner-link", flag.ContinueOnError)
	fs.SetOutput(out)
	dbPath := fs.String("db", "", "the database; NEXUL_DB_PATH when left out")
	owner := fs.String("owner", "", "the login of the Owner the link signs in; needed when there are several")
	list := fs.Bool("list", false, "print the login of each Owner a link can be made for, and make none")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New(ownerLinkUsage)
	}
	if *dbPath == "" {
		*dbPath = config.DBPath()
	}
	// Opening it would make an empty one.
	if _, err := os.Stat(*dbPath); err != nil {
		return fmt.Errorf("no database at %s: %w", *dbPath, err)
	}
	if err := osfile.ActAsOwner(filepath.Dir(*dbPath)); err != nil {
		return err
	}
	db, err := storage.OpenDB(*dbPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := storage.CheckSchema(db, *dbPath, version.Version); err != nil {
		return err
	}
	// No sealed value is read here, so a key that opens none does, and nobody needs to hear that it opened none.
	store := storage.New(db, make([]byte, 32))
	ctx := logging.CtxWithLogger(context.Background(), slog.New(slog.DiscardHandler))
	svc := auth.NewService(auth.Config{Users: store.Users, Settings: store.Settings, ConnectCodes: store.ConnectCodes, OwnerLinks: ownerLinks{store: store}})
	if *list {
		owners, err := svc.OwnersToLink(ctx)
		if err != nil {
			return err
		}
		for _, o := range owners {
			_, _ = fmt.Fprintln(out, o.Login) //nolint:errcheck // terminal writes have nowhere to report failure
		}
		return nil
	}
	link, err := svc.MintOwnerLink(ctx, *owner)
	if err != nil {
		return err
	}
	return printOwnerLink(out, link)
}

// printOwnerLink fails when the link could not be shown: nothing else ever tells it.
func printOwnerLink(out io.Writer, link auth.OwnerLink) error {
	_, err := fmt.Fprintf(out, `This link signs %s in as Owner. It works once, until %s, and making another one ends it:

  %s

If that address doesn't reach this server, put %s and what follows it after one that does.
`, link.Owner.Login, link.ExpiresAt.Local().Format("15:04 MST"), link.InstanceURL+link.Path, "/login/owner")
	if err != nil {
		return fmt.Errorf("print the link: %w", err)
	}
	return nil
}

// ownerLinks is auth's view of the instance's Owners and of the audit log, for a sign-in link made on the server.
type ownerLinks struct{ store *storage.Store }

func (o ownerLinks) InstanceOwners(ctx context.Context) ([]*auth.User, error) {
	return o.store.Users.ActiveOwnersOf(ctx, tenancy.DefaultWorkspaceID)
}

// OwnerLinkMade is recorded under the server: whoever ran the command gave no name.
func (o ownerLinks) OwnerLinkMade(ctx context.Context, owner *auth.User) error {
	return o.record(ctx, integrations.AuditEntry{ActorType: "server", ActorID: "nexul-server", Action: "nexul server owner-link for " + owner.Login, Via: "server"})
}

func (o ownerLinks) OwnerLinkUsed(ctx context.Context, owner *auth.User) error {
	return o.record(ctx, integrations.AuditEntry{ActorType: "user", ActorID: owner.ID, Action: "POST /api/auth/owner-links/redeem", Via: "owner_link"})
}

func (o ownerLinks) record(ctx context.Context, entry integrations.AuditEntry) error {
	entry.ID, entry.CreatedAt = ids.New(), time.Now().UTC()
	return o.store.Audit.Append(ctx, entry)
}
