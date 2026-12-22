package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// HostOptions are the choices a runner or automations host is installed with.
type HostOptions struct {
	Kind   string
	Server string
	Name   string
	Code   string
	// Token is a computer's signed enrollment token, which carries its code; set in place of Name and Code.
	Token     string
	StackRoot string
	GitToken  string
	// OnePasswordToken is the 1Password service account token a runner starts with, if it has one.
	OnePasswordToken string
	Version          string
	Yes              bool
	// NoShell installs a computer's runner with shell jobs off (`--no-shell`).
	NoShell bool
	// AllowShell installs a machine's runner with shell jobs on (`--allow-shell`); without it the runner refuses them.
	AllowShell bool
}

func (h *Host) runInstallHost(ctx context.Context, kind string, args []string) error {
	fs := flag.NewFlagSet("install "+kind, flag.ContinueOnError)
	o := HostOptions{Kind: kind}
	var tokenFile string
	fs.StringVar(&o.Server, "server", "", "the instance's address, e.g. https://nexul.example.com")
	fs.StringVar(&o.Name, "name", "", "this "+kind+"'s name: lower case letters, digits and dashes")
	fs.StringVar(&o.Code, "code", "", "the one-time enrollment code the instance gave you")
	if kind == kindRunner {
		fs.StringVar(&o.StackRoot, "stack-root", "", "the stack root; checkouts go in its stacks folder (default: the runner's directory)")
		fs.StringVar(&o.GitToken, "git-token", "", "a token for cloning private repositories")
		fs.StringVar(&tokenFile, "1password-token-file", "", "a file holding a 1Password service account token for this runner")
		fs.BoolVar(&o.AllowShell, "allow-shell", false, "let Nexul run commands on this runner, as the user it runs as (root on Linux)")
	}
	fs.StringVar(&o.Version, "version", "", "release to install (default: this binary's version)")
	fs.BoolVar(&o.Yes, "yes", false, "accepted for scripts; this install never asks")
	fs.BoolVar(&o.Yes, "y", false, "shorthand for --yes")
	if err := h.parse(fs, args); err != nil {
		return err
	}
	if tokenFile != "" {
		token, err := readTokenFile(tokenFile)
		if err != nil {
			return err
		}
		o.OnePasswordToken = token
	}
	return h.InstallHost(ctx, o)
}

// InstallHost installs a runner or automations host on this machine: it enrolls with the instance for its own
// credential, then runs as its own service from its own directory.
func (h *Host) InstallHost(ctx context.Context, o HostOptions) error {
	if err := h.checkUser(); err != nil {
		return err
	}
	if err := o.validate(); err != nil {
		return err
	}
	tag, err := installTag(o.Version)
	if err != nil {
		return err
	}
	release, err := h.onlyOne(ctx, "nexul install "+o.Kind)
	if err != nil {
		return err
	}
	defer release()
	h.printf("Nexul %s %s installer\n\n", tag, o.Kind)
	if o.Kind == kindRunner {
		for _, s := range h.prerequisites(ctx) {
			if err := h.step(s.label, s.run); err != nil {
				return err
			}
		}
	}
	if err := h.step("Command", h.installSelf); err != nil {
		return err
	}
	if o.Kind == kindAutomations && h.GOOS == "linux" {
		if err := h.step("User", func() (string, error) { return h.ensureServiceUser(ctx) }); err != nil {
			return err
		}
	}
	label := strings.ToUpper(o.Kind[:1]) + o.Kind[1:]
	if err := h.step(label, func() (string, error) { return h.installHost(ctx, o, tag) }); err != nil {
		return err
	}
	h.printf("\nThe %s %s is running as the %s service.\n", hostNoun(o.Kind), o.Name, unitName(o.Kind, o.Name))
	h.printf("  Remove it      nexul uninstall %s %s\n  Status         nexul status\n", o.Kind, o.Name)
	return nil
}

func (o HostOptions) validate() error {
	if !hostNamePattern.MatchString(o.Name) {
		return fmt.Errorf("--name %q is not a valid name: use 1 to 32 lower case letters, digits and dashes, starting with a letter or digit", o.Name)
	}
	if !strings.HasPrefix(o.Server, "http://") && !strings.HasPrefix(o.Server, "https://") {
		return fmt.Errorf("--server %q must be the instance's http:// or https:// address", o.Server)
	}
	if o.Code == "" {
		return errors.New("--code is required: copy the whole command from the instance's Add " + o.Kind + " dialog")
	}
	return nil
}

// installHost downloads the host's binary into its directory, trades the enrollment code for its credential and
// starts its service. A failure removes the directory again, so the next attempt starts clean.
func (h *Host) installHost(ctx context.Context, o HostOptions, tag string) (string, error) {
	u := h.newUnit(o.Kind, o.Name, tag)
	existing, err := h.loadUnit(u.Name)
	if err != nil {
		return "", err
	}
	// One that runs has worked on its settings, also when the install ended before its record could say so.
	if existing != nil && existing.Installing && !h.unitRuns(ctx, *existing) {
		return h.finishHost(ctx, *existing, o, tag)
	}
	if existing != nil {
		return h.keepHost(ctx, *existing, o)
	}
	if err := h.deleteLeftover(credentialPath(u.Dir), o.Name); err != nil {
		return "", err
	}
	if err := h.setUpHost(ctx, &u, o, tag); err != nil {
		// The code is spent once enrolled (u.Env set), so the instance drops the host and a retry can enroll again.
		if u.Env != nil {
			h.tellInstance(ctx, u)
		}
		return "", errors.Join(err, os.RemoveAll(u.Dir))
	}
	return u.Name, nil
}

// finishHost ends an install that was cut short after its code was spent, with what this command asks for: the same as
// if the first had never run, but for the credential. It refuses what only a new enrollment could change.
func (h *Host) finishHost(ctx context.Context, u Unit, o HostOptions, tag string) (string, error) {
	remove := fmt.Sprintf("remove it first with: nexul uninstall %s %s", o.Kind, o.Name)
	server, enrolledWith := strings.TrimSuffix(o.Server, "/"), u.Env["NEXUL_SERVER_URL"]
	if server != enrolledWith {
		return "", fmt.Errorf("a %s named %s is half installed here, for %s; %s", o.Kind, o.Name, enrolledWith, remove)
	}
	if o.Kind == kindRunner && o.StackRoot == "" {
		o.StackRoot = u.Dir
	}
	if root := u.Env["NEXUL_STACK_ROOT"]; root != o.StackRoot {
		return "", fmt.Errorf("a %s named %s is half installed here, with --stack-root %s; give the same one, or %s", o.Kind, o.Name, root, remove)
	}
	if u.Version != tag {
		if err := h.releaseAsset(ctx, tag, h.assetName(binaryFor(o.Kind)), u.Exec); err != nil {
			return "", err
		}
		u.Version = tag
	}
	u.Env = hostEnv(o, server, u.Env["NEXUL_CREDENTIAL_FILE"], h.ctlPath())
	return u.Name + ", finished", h.apply(ctx, u)
}

// keepHost is the command run again for a host that has worked: it ends a restart that was cut short and leaves every
// setting as it is. A command that gives another one is refused with what changes it.
func (h *Host) keepHost(ctx context.Context, u Unit, o HostOptions) (string, error) {
	here := fmt.Sprintf("a %s named %s is already installed here", o.Kind, o.Name)
	remove := fmt.Sprintf("remove it first with: nexul uninstall %s %s", o.Kind, o.Name)
	if server := u.Env["NEXUL_SERVER_URL"]; server != strings.TrimSuffix(o.Server, "/") {
		return "", fmt.Errorf("%s, for %s; %s", here, server, remove)
	}
	if how := o.otherSettings(u, remove); len(how) > 0 {
		return "", fmt.Errorf("%s, with other settings; %s", here, strings.Join(how, "; "))
	}
	if !u.Pending {
		return "", fmt.Errorf("%s; %s", here, remove)
	}
	return u.Name + ", " + u.Version + ", already installed, its restart finished", h.apply(ctx, u)
}

// otherSettings says how to change each setting the command gives that u does not have. What the command leaves out may
// have been set since, so that is no difference.
func (o HostOptions) otherSettings(u Unit, remove string) []string {
	var how []string
	if o.OnePasswordToken != "" && u.Env[opTokenEnv] != o.OnePasswordToken {
		how = append(how, "change its 1Password token with: nexul runner 1password "+o.Name)
	}
	if o.AllowShell && u.Env[shellEnvKey] != shellOn {
		how = append(how, "let it run commands with: nexul shell on "+o.Name)
	}
	for _, only := range []struct{ name, given, key string }{{"git token", o.GitToken, "NEXUL_GIT_TOKEN"}, {"stack root", o.StackRoot, "NEXUL_STACK_ROOT"}} {
		if only.given != "" && u.Env[only.key] != only.given {
			how = append(how, "its "+only.name+" changes only by adding it again; "+remove)
		}
	}
	return how
}

// deleteLeftover deletes the credential of a host whose install ended before its first record. Nothing here says for sure
// which instance gave it, so it is sent to none, and whoever runs this is told first: that instance may still list the host.
func (h *Host) deleteLeftover(credential, name string) error {
	if _, err := os.Lstat(credential); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	h.printf("\n  An earlier install of %s was cut short; if %s is still listed in the instance you first added it to, remove it there.\n  ", name, name)
	if err := removeIfPresent(credential); err != nil {
		return fmt.Errorf("delete the credential an earlier install of %s left: %w", name, err)
	}
	return nil
}

func (h *Host) setUpHost(ctx context.Context, u *Unit, o HostOptions, tag string) error {
	if err := os.MkdirAll(u.Dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", u.Dir, err)
	}
	if err := h.releaseAsset(ctx, tag, h.assetName(binaryFor(o.Kind)), u.Exec); err != nil {
		return err
	}
	server := strings.TrimSuffix(o.Server, "/")
	if o.Kind == kindRunner && o.StackRoot == "" {
		o.StackRoot = u.Dir
	}
	enrolled, err := h.enroll(ctx, server, o, tag)
	if err != nil {
		return err
	}
	credFile, err := writeCredential(u.Dir, enrolled.Credential)
	if err != nil { // the only copy is the one in hand, so this is the last moment the instance can be told
		_, derr := h.dropHost(ctx, o.Kind, server, enrolled.Credential)
		return errors.Join(err, derr)
	}
	u.Env = hostEnv(o, server, credFile, h.ctlPath())
	if o.Kind == kindAutomations && h.GOOS == "linux" {
		u.User = serviceUser
	}
	u.Installing = true
	return h.apply(ctx, *u)
}

// handOver gives a host that does not run as root its files and the right to remove itself. It may be done again.
func (h *Host) handOver(ctx context.Context, u Unit) error {
	if u.User == "" {
		return nil
	}
	if err := h.giveToServiceUser(ctx, u.Dir); err != nil {
		return err
	}
	return h.writeSudoers(ctx, u.Host)
}

// hostEnv is the env contract a runner or automations host reads.
func hostEnv(o HostOptions, server, credFile, ctl string) map[string]string {
	env := map[string]string{
		"NEXUL_SERVER_URL":      server,
		"NEXUL_CREDENTIAL_FILE": credFile,
		"NEXUL_CTL":             ctl,
	}
	if o.Kind == kindAutomations {
		env["NEXUL_AUTOMATIONS_HOST_NAME"] = o.Name
		return env
	}
	env["NEXUL_RUNNER_NAME"] = o.Name
	env["NEXUL_STACK_ROOT"] = o.StackRoot
	if o.GitToken != "" {
		env["NEXUL_GIT_TOKEN"] = o.GitToken
	}
	if o.OnePasswordToken != "" {
		env[opTokenEnv] = o.OnePasswordToken
	}
	if o.AllowShell {
		env[shellEnvKey] = shellOn
	}
	return env
}

// apiPath is the kind's collection under /api.
func apiPath(kind string) string {
	if kind == kindAutomations {
		return "/api/automation-hosts"
	}
	return "/api/runners"
}

type enrollResponse struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Credential string `json:"credential"`
}

func credentialPath(dir string) string { return filepath.Join(dir, "credential") }

// writeCredential stores a host's credential in its directory, readable by its owner alone.
func writeCredential(dir, credential string) (string, error) {
	path := credentialPath(dir)
	if err := osfile.WriteFile(path, []byte(credential+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	return path, nil
}

// enroll trades the one-time code for the host's own credential; a computer's code names its runner itself.
func (h *Host) enroll(ctx context.Context, server string, o HostOptions, tag string) (enrollResponse, error) {
	body := map[string]string{"code": o.Code, "name": o.Name, "os": h.GOOS, "arch": h.GOARCH, "version": tag}
	if o.Kind == kindRunner {
		body["stack_root"] = o.StackRoot
	}
	if o.Kind == kindComputer {
		body = map[string]string{"token": o.Token, "os": h.GOOS, "arch": h.GOARCH, "version": tag}
	}
	if hostname, err := h.Hostname(); err == nil {
		body["machine"] = hostname
	}
	resp, err := postJSON(ctx, h.HTTP, server+apiPath(o.Kind)+"/enroll", "", body)
	if err != nil {
		return enrollResponse{}, fmt.Errorf("enroll with %s: %w", server, err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // read-only response body
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return enrollResponse{}, fmt.Errorf("enroll with %s: %w", server, err)
	}
	if err := enrollRefusal(resp, data, o); err != nil {
		return enrollResponse{}, err
	}
	if resp.StatusCode/100 != 2 {
		return enrollResponse{}, fmt.Errorf("enroll with %s: the instance answered %s: %s", server, resp.Status, strings.TrimSpace(string(data)))
	}
	var got enrollResponse
	if err := json.Unmarshal(data, &got); err != nil || got.Credential == "" {
		return enrollResponse{}, fmt.Errorf("enroll with %s: the instance's answer holds no credential", server)
	}
	return got, nil
}

// enrollRefusal explains a code the instance refused. A computer's code run as a runner's, the other way round, and a
// machine the code's maker does not manage are told in the instance's own words.
func enrollRefusal(resp *http.Response, data []byte, o HostOptions) error {
	add := "Add " + o.Kind
	if o.Kind == kindComputer {
		add = "Add a computer"
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("the instance refused the enrollment code: it is unknown, already used or expired; make a new one with %s", add)
	}
	if resp.StatusCode != http.StatusConflict {
		return nil
	}
	var refusal struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	}
	_ = json.Unmarshal(data, &refusal) //nolint:errcheck // a body that is not the error envelope leaves both empty
	inItsWords := slices.Contains([]string{"computer_code", "runner_code", "machine_taken"}, refusal.Code)
	if refusal.Message != "" && (o.Kind == kindComputer || inItsWords) {
		return fmt.Errorf("the instance refused the enrollment code: %s", refusal.Message)
	}
	if o.Kind == kindComputer {
		return errors.New("the instance refused the enrollment code: it does not add a computer; make a new one with Add a computer")
	}
	if refusal.Code == "name_mismatch" {
		return fmt.Errorf("the enrollment code was made for a different name than %q; use the command exactly as the instance showed it", o.Name)
	}
	return fmt.Errorf("%s is already listed in the instance; remove it there first", o.Name)
}

func postJSON(ctx context.Context, client *http.Client, url, bearer string, body any) (*http.Response, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return client.Do(req)
}

func (h *Host) runUninstallHost(ctx context.Context, kind string, args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("usage: nexul uninstall %s <name> [--detach] [--yes]", kind)
	}
	name := args[0]
	fs := flag.NewFlagSet("uninstall "+kind, flag.ContinueOnError)
	detach := fs.Bool("detach", false, "run the removal outside the calling service and return at once")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	if err := h.parse(fs, args[1:]); err != nil {
		return err
	}
	if *detach {
		return h.detach(ctx, append([]string{"uninstall", kind}, args...))
	}
	return h.UninstallHost(ctx, kind, name, *yes)
}

// UninstallHost removes a runner or automations host from this machine and tells the instance it is gone.
func (h *Host) UninstallHost(ctx context.Context, kind, name string, yes bool) error {
	if err := h.checkUser(); err != nil {
		return err
	}
	missing := fmt.Errorf("no %s named %q is installed on this machine; nexul status lists what is", kind, name)
	if !hostNamePattern.MatchString(name) {
		return missing
	}
	u, err := h.loadUnit(unitName(kind, name))
	if err != nil {
		return err
	}
	if u == nil {
		return missing
	}
	h.printf("This removes the %s %s from this machine and from the instance.\n", hostNoun(kind), name)
	if err := h.confirm(yes); err != nil {
		return err
	}
	h.printf("\n")
	if err := h.step(u.Name, func() (string, error) { return h.removeUnit(ctx, *u) }); err != nil {
		return err
	}
	h.printf("\nThe %s %s is uninstalled.\n", hostNoun(kind), name)
	return nil
}

// removeUnit takes a unit off the machine: its service, its sudoers drop-in and its directory.
func (h *Host) removeUnit(ctx context.Context, u Unit) (string, error) {
	detail := "removed"
	if u.Kind == kindRunner || u.Kind == kindAutomations {
		detail += h.tellInstance(ctx, u)
	}
	if err := h.services().remove(ctx, u); err != nil {
		return "", err
	}
	if u.Kind == kindAutomations && h.GOOS == "linux" {
		if err := removeIfPresent(h.sudoersPath(u.Host)); err != nil {
			return "", fmt.Errorf("remove the sudoers drop-in: %w", err)
		}
	}
	if err := os.RemoveAll(u.Dir); err != nil {
		return "", fmt.Errorf("remove %s: %w", u.Dir, err)
	}
	return detail, nil
}

// tellInstance asks the instance to drop the host, best-effort: a host whose instance is gone must still come off
// this machine.
func (h *Host) tellInstance(ctx context.Context, u Unit) string {
	credential, err := os.ReadFile(u.Env["NEXUL_CREDENTIAL_FILE"])
	if err != nil {
		return "; the instance was not told (no credential)"
	}
	told, err := h.dropHost(ctx, u.Kind, u.Env["NEXUL_SERVER_URL"], strings.TrimSpace(string(credential)))
	if err != nil {
		return "; the instance was not told (" + err.Error() + ")"
	}
	return "; the instance " + told
}

// dropHost asks the instance to drop the host that holds credential, and says what it did. The credential goes to server
// and no further: a redirect could name another machine, or the same one without encryption.
func (h *Host) dropHost(ctx context.Context, kind, server, credential string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	direct := *h.HTTP
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := postJSON(ctx, &direct, server+apiPath(kind)+"/self/remove", credential, struct{}{})
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close() //nolint:errcheck // only the status matters
	if resp.StatusCode == http.StatusUnauthorized {
		return "had already removed it", nil
	}
	if resp.StatusCode/100 != 2 {
		return "", errors.New("it answered " + resp.Status)
	}
	return "was told", nil
}

// ensureServiceUser creates the nexul system user the server, OpenObserve and automations hosts run as on Linux.
func (h *Host) ensureServiceUser(ctx context.Context) (string, error) {
	if _, err := h.Exec.Run(ctx, "id", "-u", serviceUser); err == nil {
		return serviceUser + ", present", nil
	}
	if _, err := h.Exec.Run(ctx, "useradd", "--system", "--user-group", "--no-create-home", "--shell", "/usr/sbin/nologin", serviceUser); err != nil {
		return "", fmt.Errorf("create the %s user: %w", serviceUser, err)
	}
	return serviceUser + ", created", nil
}

// removeServiceUser deletes the nexul system user and its group, the reverse of ensureServiceUser.
func (h *Host) removeServiceUser(ctx context.Context) (string, error) {
	if _, err := h.Exec.Run(ctx, "id", "-u", serviceUser); err != nil {
		return serviceUser + ", not present", nil
	}
	if _, err := h.Exec.Run(ctx, "userdel", serviceUser); err != nil {
		return "", fmt.Errorf("remove the %s user: %w", serviceUser, err)
	}
	return serviceUser + ", removed", nil
}

func (h *Host) giveToServiceUser(ctx context.Context, paths ...string) error {
	_, err := h.Exec.Run(ctx, "chown", append([]string{"-R", serviceUser + ":" + serviceUser}, paths...)...)
	return err
}

func (h *Host) sudoersPath(name string) string {
	return filepath.Join(h.Paths.Sudoers, "nexul-automations-"+name)
}

// writeSudoers lets the automations host's user run exactly its own removal as root, which is what its service
// does when the instance removes it.
func (h *Host) writeSudoers(ctx context.Context, name string) error {
	// A host without sudo has no sudoers.d and no way to run the rule, so removal has to be done by hand.
	if _, err := h.LookPath("sudo"); err != nil {
		h.printf("\n  sudo is not installed here, so removing the automations host %s in Nexul cannot remove it from this machine: run nexul uninstall automations %s here as root.\n  ", name, name)
		return nil
	}
	path := h.sudoersPath(name)
	rule := fmt.Sprintf("%s ALL=(root) NOPASSWD: %s uninstall automations %s --detach\n", serviceUser, h.ctlPath(), name)
	// sudo skips drop-in names containing a dot, so the file is inert until visudo has passed it.
	tmp := path + ".new"
	if err := osfile.WriteFile(tmp, []byte(rule), 0o440); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if _, err := h.Exec.Run(ctx, "visudo", "-cf", tmp); err != nil {
		return errors.Join(fmt.Errorf("the sudoers rule did not validate: %w", err), os.Remove(tmp))
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("install %s: %w", path, err)
	}
	return nil
}

// hostNoun is how the terminal names a kind of host: "automations" alone reads as the automations themselves.
func hostNoun(kind string) string {
	if kind == kindAutomations {
		return "automations host"
	}
	return kind
}
