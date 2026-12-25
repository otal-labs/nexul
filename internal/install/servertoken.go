package install

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"
)

const serverUsage = "usage: nexul server 1password [--remove]   (the token is read from standard input)\n" +
	"       nexul server restore [--yes] <backup file>\n" +
	"       nexul server owner-link [--owner <login>]"

var errNoServer = errors.New("no Nexul server is installed on this machine; run nexul install")

// runServer is `nexul server <manager>`: one subcommand per secrets manager, like `nexul runner`.
func (h *Host) runServer(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == "restore" {
		return h.runServerRestore(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "owner-link" {
		return h.runServerOwnerLink(ctx, args[1:])
	}
	if len(args) < 1 || args[0] != "1password" {
		return errors.New(serverUsage)
	}
	fs := flag.NewFlagSet("server 1password", flag.ContinueOnError)
	fs.SetOutput(h.Out)
	remove := fs.Bool("remove", false, "remove the server's 1Password token instead of setting one")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New("unexpected argument: the token is read from standard input, never taken from the command line")
	}
	if *remove {
		return h.SetServerToken(ctx, "")
	}
	if err := h.checkUser(); err != nil {
		return err
	}
	token, err := h.readStdinToken()
	if err != nil {
		return err
	}
	return h.SetServerToken(ctx, token)
}

// SetServerToken stores token as the server's 1Password token, or removes it when token is empty, and restarts the
// server to pick it up. It lands in the install's 0600 .env, which every upgrade rewrites and keeps, and in the unit's
// env the server reads; it never goes into a command's arguments.
func (h *Host) SetServerToken(ctx context.Context, token string) error {
	if err := h.checkUser(); err != nil {
		return err
	}
	release, err := h.onlyOne(ctx, "nexul server 1password")
	if err != nil {
		return err
	}
	defer release()
	prev, err := h.loadInstall()
	if err != nil {
		return err
	}
	u, err := h.loadUnit(unitName(kindServer, ""))
	if err != nil {
		return err
	}
	if prev == nil || u == nil {
		return errNoServer
	}
	if _, held := prev.Env[opTokenEnv]; held || token != "" {
		if err := writeEnvFile(filepath.Join(prev.Dir, ".env"), withToken(prev.Env, opTokenEnv, token)); err != nil {
			return err
		}
		u.Pending = true // a removal counts too when only the settings held the token
	}
	return h.setUnitToken(ctx, u, opTokenEnv, "the server", token)
}

// runServerRestore is `nexul server restore <backup file>`: the installed server checks the file and stages it, then
// is restarted, which swaps the copy in before it opens the database. The database it replaces is kept in
// data/backups.
func (h *Host) runServerRestore(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("server restore", flag.ContinueOnError)
	fs.SetOutput(h.Out)
	yes := fs.Bool("yes", false, "restore without asking")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New(serverUsage)
	}
	if err := h.checkUser(); err != nil {
		return err
	}
	u, err := h.loadUnit(unitName(kindServer, ""))
	if err != nil {
		return err
	}
	if u == nil {
		return errNoServer
	}
	dbPath := u.Env["NEXUL_DB_PATH"]
	h.printf("This replaces everything in %s with %s and restarts the server.\n", dbPath, fs.Arg(0))
	h.printf("The database it replaces is moved into %s, not deleted.\n", filepath.Join(filepath.Dir(dbPath), "backups"))
	if err := h.confirmRestore(*yes); err != nil {
		return err
	}
	release, err := h.onlyOne(ctx, "nexul server restore")
	if err != nil {
		return err
	}
	defer release()
	out, err := h.Exec.Run(ctx, u.Exec, "restore", "--yes", "--db", dbPath, fs.Arg(0))
	if err != nil {
		return fmt.Errorf("the file was refused and nothing was changed: %w", err)
	}
	h.printf("%s\n", out)
	// The server reads what root just staged, so it must own it.
	if u.User != "" {
		if err := h.giveToServiceUser(ctx, filepath.Join(filepath.Dir(dbPath), "restore")); err != nil {
			return err
		}
	}
	if err := h.services().install(ctx, *u); err != nil {
		return err
	}
	h.printf("Restarted the server on the restored database.\n")
	return nil
}

// runServerOwnerLink is `nexul server owner-link`: the installed server's own binary makes a sign-in link for an Owner who
// can't sign in, straight in the database, whether the server runs or not (ADR 0602).
func (h *Host) runServerOwnerLink(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("server owner-link", flag.ContinueOnError)
	owner := fs.String("owner", "", "the login of the Owner the link signs in; asked for when there are several")
	if err := h.parse(fs, args); err != nil {
		return err
	}
	if err := h.checkUser(); err != nil {
		return err
	}
	u, err := h.loadUnit(unitName(kindServer, ""))
	if err != nil {
		return err
	}
	if u == nil {
		return errNoServer
	}
	command := []string{"owner-link", "--db", u.Env["NEXUL_DB_PATH"]}
	if *owner == "" && h.Interactive {
		out, err := h.Exec.Run(ctx, u.Exec, append(command, "--list")...)
		if err != nil {
			return err
		}
		logins := strings.Fields(out)
		if len(logins) > 1 {
			h.printf("Several people are Owner: %s\n", strings.Join(logins, ", "))
			if *owner, err = h.prompt("Whose link", logins[0]); err != nil {
				return err
			}
		}
	}
	if *owner != "" {
		command = append(command, "--owner", *owner)
	}
	out, err := h.Exec.Run(ctx, u.Exec, command...)
	if err != nil {
		return err
	}
	h.printf("%s\n", out)
	return nil
}

// confirmRestore asks for the word itself: a restore replaces the whole database, so a stray y must not start one.
func (h *Host) confirmRestore(yes bool) error {
	if yes {
		return nil
	}
	if !h.Interactive {
		return errors.New("pass --yes to restore without a terminal to confirm on")
	}
	answer, err := h.prompt("Type restore to go on", "")
	if err != nil {
		return err
	}
	if answer != "restore" {
		return errors.New("restore cancelled; nothing was changed")
	}
	return nil
}
