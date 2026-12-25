package runner

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/hostcred"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	enrollmentTTL         = time.Hour
	instanceEnrollmentTTL = 24 * time.Hour
	credentialPrefix      = "nxr_"
	// instanceEnrollFile is read by `nexul install` to enroll the bundled runner.
	instanceEnrollFile = "runner-instance"
	// RemovedRefusal is the body a removed runner is refused with, so it uninstalls itself instead of retrying.
	RemovedRefusal = `{"error":"runner_removed"}`
)

var (
	errInvalidCode   = apperrs.WithCode("invalid_code", fmt.Errorf("%w: the enrollment code is unknown, used or expired", apperrs.ErrUnauthorized))
	errRunnerRemoved = apperrs.WithCode("runner_removed", fmt.Errorf("%w: this runner was removed", apperrs.ErrUnauthorized))
	errComputerCode  = apperrs.WithCode("computer_code", fmt.Errorf("%w: this code adds a computer; run it with nexul install computer, as Add a computer shows it", apperrs.ErrConflict))
	errRunnerCode    = apperrs.WithCode("runner_code", fmt.Errorf("%w: this code enrolls a runner, not a computer; make a new code with Add a computer", apperrs.ErrConflict))
	errCantAdd       = apperrs.WithCode("code_cant_add", fmt.Errorf("%w: the person who made this code can no longer add machines; make a new code", apperrs.ErrForbidden))
)

// errMachineTaken refuses a code whose machine now belongs to people its maker isn't one of, so a code can't land a
// runner on someone else's machine.
func errMachineTaken(name string) error {
	return apperrs.WithCode("machine_taken", fmt.Errorf("%w: the machine %s is not one the person who made this code manages; make a new code for it", apperrs.ErrConflict, name))
}

// ComputerClaims are what a computer's enrollment token carries: the instance to enroll with, the one-time code, the
// computer it adds and the code's expiry. The installer reads the server without the key; only this instance can
// check the rest.
type ComputerClaims struct {
	Server   string `json:"server"`
	Code     string `json:"code"`
	Computer string `json:"computer"`
	Exp      int64  `json:"exp"`
}

// WithEnrollDir sets the directory the bundled runner's enrollment code file lives in (<data dir>/enroll).
func (s *Service) WithEnrollDir(dir string) *Service {
	s.enrollDir = dir
	return s
}

// CreateEnrollment mints a one-hour code for a runner named name, optionally bound to machine, and renders the
// install one-liners that carry it. A runner on an existing machine takes Manage on it, and one on a new machine
// (or none named) takes Add machines.
func (s *Service) CreateEnrollment(ctx context.Context, name, machine string) (Enrollment, error) {
	if err := s.requireEnrollable(ctx, strings.TrimSpace(machine)); err != nil {
		return Enrollment{}, err
	}
	instanceURL, err := s.instanceURL(ctx)
	if err != nil {
		return Enrollment{}, fmt.Errorf("get instance url: %w", err)
	}
	if instanceURL == "" {
		return Enrollment{}, fmt.Errorf("%w: set the instance URL in settings before adding a runner", apperrs.ErrConflict)
	}
	actor, _ := identity.ActorFromCtx(ctx)
	code, minted, err := s.mintEnrollment(ctx, name, machine, actor.ID, enrollmentTTL)
	if err != nil {
		return Enrollment{}, err
	}
	return Enrollment{ID: minted.ID, Code: code, ExpiresAt: minted.ExpiresAt, Commands: installCommands(instanceURL, strings.TrimSpace(name), code)}, nil
}

// requireEnrollable is the check on a code for a runner on machine: Manage on it when it exists, else Add machines.
func (s *Service) requireEnrollable(ctx context.Context, machine string) error {
	if machine == "" || s.machines == nil {
		return s.require(ctx, permissions.MachinesCreate)
	}
	m, err := s.machines.GetByName(ctx, machine)
	if errors.Is(err, apperrs.ErrNotFound) {
		return s.require(ctx, permissions.MachinesCreate)
	}
	if err != nil {
		return fmt.Errorf("get machine %s: %w", machine, err)
	}
	return s.requireMachine(ctx, m.ID, permissions.MachinesWrite)
}

// CreatePersonalEnrollment mints a one-hour code that enrolls a personal runner for userID's computerID and renders
// the command that installs it. It takes no permission: the pairing domain mints it only for the caller's own
// computer, and a computer already reached by a runner gets no second one.
func (s *Service) CreatePersonalEnrollment(ctx context.Context, userID, computerID string) (Enrollment, error) {
	if userID == "" || computerID == "" {
		return Enrollment{}, fmt.Errorf("%w: a personal runner needs its person and computer", apperrs.ErrInvalid)
	}
	_, err := s.repo.GetByComputer(ctx, computerID)
	if err == nil {
		return Enrollment{}, fmt.Errorf("%w: this computer already has its runner; remove the computer to add it again", apperrs.ErrConflict)
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return Enrollment{}, err
	}
	instanceURL, err := s.instanceURL(ctx)
	if err != nil {
		return Enrollment{}, fmt.Errorf("get instance url: %w", err)
	}
	if instanceURL == "" {
		return Enrollment{}, fmt.Errorf("%w: set the instance URL in settings before adding a computer", apperrs.ErrConflict)
	}
	if len(s.install.TokenKey) == 0 {
		return Enrollment{}, apperrs.Fatal(fmt.Errorf("%w: the computer token key is not wired", apperrs.ErrFatal))
	}
	code := &EnrollmentCode{Name: "computer-" + strings.ToLower(rand.Text()[:8]), OwnerUserID: userID, ComputerID: computerID}
	raw, err := s.storeCode(ctx, code, enrollmentTTL)
	if err != nil {
		return Enrollment{}, err
	}
	claims := ComputerClaims{Server: strings.TrimRight(instanceURL, "/"), Code: raw, Computer: computerID, Exp: code.ExpiresAt.Unix()}
	token, err := hostcred.SignToken(claims, s.install.TokenKey)
	if err != nil {
		return Enrollment{}, err
	}
	site := cmp.Or(strings.TrimRight(s.install.SiteURL, "/"), hostcred.DefaultSite)
	unix, windows := hostcred.ComputerCommands(site, strings.TrimRight(s.install.ReleaseURL, "/"), token)
	return Enrollment{
		ID: code.ID, Token: token, ExpiresAt: code.ExpiresAt, Commands: InstallCommands{Unix: unix, Windows: windows, Foreground: hostcred.ForegroundCommand(unix)},
		StepsURL: claims.Server + ComputerStepsPath + token,
	}, nil
}

// ComputerStepsPath is where an agent on a computer reads how to install its runner; the token follows it.
const ComputerStepsPath = "/api/runners/computer-steps/"

var errStepsGone = apperrs.WithCode("steps_gone", fmt.Errorf("%w: this link was used or has expired; ask for a new one from Add a computer in Nexul", apperrs.ErrNotFound))

// ComputerSteps writes out a computer's install for an agent there, while its token's code is unused and unexpired. It
// is public: the token is the credential, and the page shows only the commands the token already makes (ADR 0295).
func (s *Service) ComputerSteps(ctx context.Context, token string) (string, error) {
	token = strings.TrimSpace(token)
	now := s.now().UTC()
	req := EnrollRequest{Token: token}
	computerID, err := s.tokenCode(&req, now)
	if err != nil || computerID == "" {
		return "", errStepsGone
	}
	code, err := s.repo.GetEnrollment(ctx, crypto.Digest(req.Code), now)
	if errors.Is(err, apperrs.ErrNotFound) || err == nil && code.ComputerID != computerID {
		return "", errStepsGone
	}
	if err != nil {
		return "", err
	}
	site := cmp.Or(strings.TrimRight(s.install.SiteURL, "/"), hostcred.DefaultSite)
	unix, windows := hostcred.ComputerCommands(site, strings.TrimRight(s.install.ReleaseURL, "/"), token)
	return fmt.Sprintf(computerSteps, code.ExpiresAt.UTC().Format("15:04 UTC"), unix, hostcred.ForegroundCommand(unix), windows), nil
}

const computerSteps = `# Add this computer to Nexul

The person you work for asked you to install the Nexul app on this computer, so their Nexul can run agent work here
through T3 Code. This page works until %s, and stops working once the computer is added.

1. Find this computer's operating system.
2. On Linux or macOS, run this from the person's own account, never as root:

   ` + "```sh" + `
   %s
   ` + "```" + `

   It uses sudo once, to install a background service that runs as that person. If sudo asks for a password you
   can't type into a prompt, stop and ask the person to run the line in their own terminal. Never ask them for the
   password, and never store it or pass it on.

   On a Linux host that is not running systemd, such as a container (it has no /run/systemd/system folder), there
   is no service to install and nothing for sudo to do. Run this instead, as the account the app is for:

   ` + "```sh" + `
   %s
   ` + "```" + `

   It installs, then stays running as the app itself, so start it in the background where it outlives your shell,
   with its output in a file. It is ready once that file says the runner runs under Nexul's own supervisor. Tell
   the person nothing starts it again after a reboot, and give them the line the output names for that.
3. On Windows, run this in PowerShell as the person, with no administrator:

   ` + "```powershell" + `
   %s
   ` + "```" + `

4. Tell the person it is done: Add a computer in Nexul turns green on its own as the computer connects and pairs.

If the command fails, show the person its output and stop. Don't share this page or the command: either one adds a
computer to the person's account.
`

func (s *Service) mintEnrollment(ctx context.Context, name, machine, enrolledBy string, ttl time.Duration) (string, *EnrollmentCode, error) {
	name = strings.TrimSpace(name)
	if !hostcred.NamePattern.MatchString(name) {
		return "", nil, fmt.Errorf("%w: a runner name is 1 to 32 lowercase letters, digits or dashes, starting with a letter or digit", apperrs.ErrInvalid)
	}
	_, err := s.repo.GetByName(ctx, name)
	if err == nil {
		return "", nil, fmt.Errorf("%w: a runner named %s is already enrolled; remove it first", apperrs.ErrConflict, name)
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return "", nil, err
	}
	code := &EnrollmentCode{Name: name, Machine: strings.TrimSpace(machine), EnrolledBy: enrolledBy}
	raw, err := s.storeCode(ctx, code, ttl)
	if err != nil {
		return "", nil, err
	}
	return raw, code, nil
}

// storeCode mints a raw code for code and stores its hash, valid for ttl.
func (s *Service) storeCode(ctx context.Context, code *EnrollmentCode, ttl time.Duration) (string, error) {
	raw, hash := hostcred.MintCode()
	now := s.now().UTC()
	code.ID, code.CodeHash, code.CreatedAt, code.ExpiresAt = ids.New(), hash, now, now.Add(ttl)
	if err := s.repo.CreateEnrollment(ctx, code, enrollmentsChanged(code)...); err != nil {
		return "", fmt.Errorf("create enrollment for %s: %w", code.Name, err)
	}
	return raw, nil
}

// ComputerRunner returns the personal runner that reaches computerID, or apperrs.ErrNotFound. The server's own seam
// for the pairing domain, which checks the computer is the caller's own, so it takes no permission.
func (s *Service) ComputerRunner(ctx context.Context, computerID string) (*Runner, error) {
	return s.repo.GetByComputer(ctx, computerID)
}

// installCommands renders the runner installer one-liners.
func installCommands(instanceURL, name, code string) InstallCommands {
	unix, windows := hostcred.InstallCommands("runner", instanceURL, name, code)
	return InstallCommands{Unix: unix, Windows: windows}
}

// Enroll trades a code for the runner's own credential: the runner record is created on its machine and the
// credential is returned once. It is the public half of enrollment, so it takes no actor.
func (s *Service) Enroll(ctx context.Context, req EnrollRequest) (Enrolled, error) {
	now := s.now().UTC()
	computerID, err := s.tokenCode(&req, now)
	if err != nil {
		return Enrolled{}, err
	}
	codeHash := crypto.Digest(strings.TrimSpace(req.Code))
	code, err := s.repo.GetEnrollment(ctx, codeHash, now)
	if errors.Is(err, apperrs.ErrNotFound) {
		return Enrolled{}, errInvalidCode
	}
	if err != nil {
		return Enrolled{}, err
	}
	if code.Personal() {
		return s.enrollPersonal(ctx, codeHash, code, req, computerID, now)
	}
	if req.Token != "" {
		return Enrolled{}, errRunnerCode
	}
	if strings.TrimSpace(req.Name) != code.Name {
		return Enrolled{}, apperrs.WithCode("name_mismatch", fmt.Errorf("%w: this code enrolls a runner named %s", apperrs.ErrConflict, code.Name))
	}
	machine := enrolledMachine(code.Machine, req.Machine, code.Name)
	machineID, created, err := s.machineFor(ctx, machine, strings.TrimSpace(req.StackRoot), code.EnrolledBy, now)
	if err != nil {
		return Enrolled{}, err
	}
	r := &Runner{ID: ids.New(), Name: code.Name, Version: req.Version, LastSeen: now, CreatedAt: now, MachineID: machineID, EnrolledBy: code.EnrolledBy}
	credential, err := s.enroll(ctx, codeHash, r, now, created)
	if err != nil {
		return Enrolled{}, err
	}
	if code.Name == instanceRunnerName {
		s.removeInstanceEnrollFile()
	}
	return Enrolled{ID: r.ID, Name: r.Name, Machine: machine, Credential: credential}, nil
}

// tokenCode checks a computer's token, signature and expiry, and moves its code into req; it returns the computer
// the token names. A request without a token is a runner's and passes through.
func (s *Service) tokenCode(req *EnrollRequest, now time.Time) (string, error) {
	if req.Token == "" {
		return "", nil
	}
	var claims ComputerClaims
	if err := hostcred.ParseToken(strings.TrimSpace(req.Token), s.install.TokenKey, &claims); err != nil || len(s.install.TokenKey) == 0 {
		return "", errInvalidCode
	}
	if claims.Exp <= now.Unix() {
		return "", errInvalidCode
	}
	req.Code = claims.Code
	return claims.Computer, nil
}

// enrollPersonal makes the person's computer runner the code is bound to, on no machine; the code names it, so the
// installer sends no name.
func (s *Service) enrollPersonal(ctx context.Context, codeHash string, code *EnrollmentCode, req EnrollRequest, computerID string, now time.Time) (Enrolled, error) {
	if req.Token == "" {
		return Enrolled{}, errComputerCode
	}
	if computerID != code.ComputerID {
		return Enrolled{}, errInvalidCode
	}
	r := &Runner{ID: ids.New(), Name: code.Name, Version: req.Version, LastSeen: now, CreatedAt: now, OwnerUserID: code.OwnerUserID, ComputerID: code.ComputerID}
	credential, err := s.enroll(ctx, codeHash, r, now, nil)
	if errors.Is(err, apperrs.ErrConflict) {
		return Enrolled{}, fmt.Errorf("%w: this computer already has its runner; remove the computer to add it again", apperrs.ErrConflict)
	}
	if err != nil {
		return Enrolled{}, err
	}
	s.publish(ctx, TopicPersonalChanged, personalChanged(r, PersonalEnrolled, strings.TrimSpace(req.Machine)))
	return Enrolled{ID: r.ID, Name: r.Name, Credential: credential}, nil
}

// enroll consumes the code, stores r and returns its new credential, once.
func (s *Service) enroll(ctx context.Context, codeHash string, r *Runner, now time.Time, created *CreatedMachine) (string, error) {
	credential, credentialHash := hostcred.MintCredential(credentialPrefix)
	err := s.repo.Enroll(ctx, codeHash, r, credentialHash, now, created)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", errInvalidCode
	}
	if created != nil && errors.Is(err, apperrs.ErrConflict) && !s.runnerNameTaken(ctx, r.Name) {
		return "", errMachineTaken(created.Machine.Name)
	}
	if err != nil {
		return "", fmt.Errorf("enroll runner %s: %w", r.Name, err)
	}
	return credential, nil
}

// machineFor resolves the machine a code's runner lands on and, for a name no machine has, the machine to create with it.
// The person who made the code is checked again here against what they hold now: Manage on a machine that exists, Add
// machines for one that doesn't, so a name taken since the code was made never lands a runner on someone else's machine.
// A code with no maker is the server's own and creates its machine unchecked.
func (s *Service) machineFor(ctx context.Context, name, stackRoot, maker string, now time.Time) (string, *CreatedMachine, error) {
	if s.machines == nil {
		return "", nil, nil
	}
	m, err := s.machines.GetByName(ctx, name)
	if err == nil {
		return m.ID, nil, s.makerManages(ctx, maker, m)
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return "", nil, fmt.Errorf("get machine %s: %w", name, err)
	}
	if err := s.makerMayAdd(ctx, maker); err != nil {
		return "", nil, err
	}
	if stackRoot == "" {
		stackRoot = defaultStackRoot
	}
	m = &Machine{ID: ids.New(), Name: name, StackRoot: stackRoot, ReportedHostname: name, FirstSeen: now, LastSeen: now}
	return m.ID, &CreatedMachine{Machine: m, Owner: maker}, nil
}

func (s *Service) makerManages(ctx context.Context, maker string, m *Machine) error {
	if maker == "" || s.creators == nil {
		return nil
	}
	held, err := s.creators.MachinePermissions(ctx, maker, m.ID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && !held.Has(permissions.MachinesWrite)) {
		return errMachineTaken(m.Name)
	}
	if err != nil {
		return fmt.Errorf("read what %s holds on machine %s: %w", maker, m.Name, err)
	}
	return nil
}

func (s *Service) makerMayAdd(ctx context.Context, maker string) error {
	if maker == "" || s.creators == nil {
		return nil
	}
	held, err := s.creators.HoldsAnywhere(ctx, maker, permissions.MachinesCreate)
	if err != nil {
		return fmt.Errorf("read whether %s adds machines: %w", maker, err)
	}
	if !held {
		return errCantAdd
	}
	return nil
}

// runnerNameTaken tells a runner name that was taken while a code was used from the machine name that was, which the
// store reports the same way.
func (s *Service) runnerNameTaken(ctx context.Context, name string) bool {
	_, err := s.repo.GetByName(ctx, name)
	return err == nil
}

// RemoveRunner revokes a runner's credential, deletes its record and, when it is connected, tells it to
// uninstall itself. It takes Manage on the runner's machine, and a runner on a machine the caller can't see is not found.
func (s *Service) RemoveRunner(ctx context.Context, id string) error {
	r, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get runner %s: %w", id, err)
	}
	if r.Personal() {
		return fmt.Errorf("get runner %s: %w", id, apperrs.ErrNotFound)
	}
	if err := s.requireMachine(ctx, r.MachineID, permissions.MachinesWrite); err != nil {
		return err
	}
	return s.remove(ctx, r)
}

// RetireComputerRunner removes the personal runner that reaches computerID, which uninstalls itself now or on its
// next connect, and voids any code still waiting to enroll one. It takes no permission: the pairing domain calls it
// only for the caller's own computer, as it removes it. A computer with no runner has nothing to retire.
func (s *Service) RetireComputerRunner(ctx context.Context, computerID string) error {
	if err := s.repo.DeleteComputerEnrollments(ctx, computerID); err != nil {
		return err
	}
	r, err := s.repo.GetByComputer(ctx, computerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get runner of computer %s: %w", computerID, err)
	}
	return s.remove(ctx, r)
}

// RevokePersonalRunners removes every personal runner userID enrolled and voids their unused codes, for an account
// that was disabled or removed. It returns nothing about them, so whoever closed the account learns no computer.
func (s *Service) RevokePersonalRunners(ctx context.Context, userID string) error {
	if err := s.repo.DeleteOwnerEnrollments(ctx, userID); err != nil {
		return err
	}
	runners, err := s.repo.ListByOwner(ctx, userID)
	if err != nil {
		return err
	}
	for _, r := range runners {
		if err := s.remove(ctx, r); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			return err
		}
	}
	return nil
}

// RemoveSelf is removal asked for by the runner itself, authenticated by its own credential; a runner that was
// already removed has nothing left to remove.
func (s *Service) RemoveSelf(ctx context.Context, credential string) error {
	cred, err := authenticate(ctx, s.repo, credential)
	if err != nil {
		return err
	}
	if cred.Revoked {
		return nil
	}
	r, err := s.repo.GetByID(ctx, cred.RunnerID)
	if err != nil {
		return fmt.Errorf("get runner %s: %w", cred.RunnerID, err)
	}
	return s.remove(ctx, r)
}

func (s *Service) remove(ctx context.Context, r *Runner) error {
	if err := s.repo.Remove(ctx, r.ID, s.now().UTC()); err != nil {
		return fmt.Errorf("remove runner %s: %w", r.ID, err)
	}
	s.live.Uninstall(ctx, r.ID)
	if r.Personal() {
		s.publish(ctx, TopicPersonalChanged, personalChanged(r, PersonalRemoved, ""))
		return nil
	}
	s.publish(ctx, TopicRunnerDisconnected, RunnerDisconnectedEvent{RunnerID: r.ID, Reason: "removed", EnrolledBy: r.EnrolledBy, MachineID: r.MachineID})
	return nil
}

// authenticate resolves a raw runner credential; an empty or unknown one is apperrs.ErrUnauthorized, while a
// revoked one is returned so the caller can say the runner was removed.
func authenticate(ctx context.Context, creds CredentialStore, raw string) (*Credential, error) {
	if raw == "" {
		return nil, apperrs.ErrUnauthorized
	}
	cred, err := creds.GetCredential(ctx, crypto.Digest(raw))
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, apperrs.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	return cred, nil
}

// WriteInstanceEnrollment keeps <enroll dir>/runner-instance in step with the bundled runner: a fresh 24-hour
// code while no runner named instance is enrolled, no file once it is. Called at boot.
func (s *Service) WriteInstanceEnrollment(ctx context.Context) error {
	_, err := s.repo.GetByName(ctx, instanceRunnerName)
	if err == nil {
		s.removeInstanceEnrollFile()
		return nil
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return err
	}
	code, _, err := s.mintEnrollment(ctx, instanceRunnerName, "", "", instanceEnrollmentTTL)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.enrollDir, 0o700); err != nil {
		return fmt.Errorf("create enroll dir: %w", err)
	}
	if err := hostcred.WriteCodeFile(filepath.Join(s.enrollDir, instanceEnrollFile), code); err != nil {
		return fmt.Errorf("write instance runner enrollment code: %w", err)
	}
	return nil
}

// removeInstanceEnrollFile is best-effort: a leftover file only holds a code that no longer enrolls anything.
func (s *Service) removeInstanceEnrollFile() {
	if s.enrollDir == "" {
		return
	}
	_ = os.Remove(filepath.Join(s.enrollDir, instanceEnrollFile)) //nolint:errcheck // best-effort: a leftover file only holds a code that no longer enrolls anything
}

// enrolledMachine picks the code's machine, then the hostname the installer reported, then the runner's own name, so
// runners installed on one host share its machine unless the code says otherwise.
func enrolledMachine(onCode, reported, name string) string {
	if m := strings.TrimSpace(onCode); m != "" {
		return m
	}
	if m := strings.TrimSpace(reported); m != "" {
		return m
	}
	return name
}
