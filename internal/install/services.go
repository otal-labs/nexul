package install

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// serviceManager puts a unit under the OS service manager: systemd on Linux, launchd on macOS, the SCM on Windows.
type serviceManager interface {
	// install writes the unit's service definition, enables it at boot and (re)starts it.
	install(ctx context.Context, u Unit) error
	// remove stops and disables the unit and deletes its definition; a unit already gone is not an error.
	remove(ctx context.Context, u Unit) error
	// state is the service manager's word for the unit's state, e.g. active or running.
	state(ctx context.Context, u Unit) string
	// pid names the process the unit runs as now, "" when the service manager does not say.
	pid(ctx context.Context, u Unit) string
}

func (h *Host) services() serviceManager {
	if h.GOOS == "darwin" {
		return launchd{h}
	}
	if h.GOOS == "windows" {
		return scm{h}
	}
	return systemd{h}
}

type systemd struct{ h *Host }

func (s systemd) path(u Unit) string { return filepath.Join(s.h.Paths.Services, u.Name+".service") }

func (s systemd) install(ctx context.Context, u Unit) error {
	if _, err := os.Stat(s.h.Paths.SystemdProbe); err != nil {
		return errors.New("this host is not running systemd, which the Nexul services run under")
	}
	if err := os.WriteFile(s.path(u), []byte(systemdUnit(u)), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", s.path(u), err)
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", u.Name + ".service"}, {"restart", u.Name + ".service"}} {
		if _, err := s.h.Exec.Run(ctx, "systemctl", args...); err != nil {
			return err
		}
	}
	return nil
}

func (s systemd) remove(ctx context.Context, u Unit) error {
	//nolint:errcheck // disable --now fails for a unit already gone; the removals below are what matter.
	_, _ = s.h.Exec.Run(ctx, "systemctl", "disable", "--now", u.Name+".service")
	if err := os.Remove(s.path(u)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", s.path(u), err)
	}
	_, err := s.h.Exec.Run(ctx, "systemctl", "daemon-reload")
	return err
}

func (s systemd) state(ctx context.Context, u Unit) string {
	out, _ := s.h.Exec.Run(ctx, "systemctl", "is-active", u.Name+".service") //nolint:errcheck // exits non-zero for every state but active; the output is the answer
	return firstLine(out, "unknown")
}

func (s systemd) pid(ctx context.Context, u Unit) string {
	out, _ := s.h.Exec.Run(ctx, "systemctl", "show", "--property=MainPID", u.Name+".service") //nolint:errcheck // no answer reads as not known
	return field(out, "MainPID", "=")
}

// systemdUnit is the unit file: the env file carries the settings and secrets, so the world-readable unit holds none.
func systemdUnit(u Unit) string {
	deps := "network-online.target"
	if u.Kind == kindRunner {
		deps += " docker.service"
	}
	lines := []string{
		"[Unit]",
		"Description=" + u.describe(),
		"Wants=" + deps,
		"After=" + deps,
		"",
		"[Service]",
	}
	if u.User != "" {
		lines = append(lines, "User="+u.User)
	}
	if u.User != "" && u.Kind != kindComputer { // a person's primary group need not share their name; systemd picks it
		lines = append(lines, "Group="+u.User)
	}
	lines = append(lines, "EnvironmentFile="+u.envFile(), "WorkingDirectory="+u.WorkDir, "ExecStart="+u.Exec)
	if u.Kind == kindServer {
		lines = append(lines, "AmbientCapabilities=CAP_NET_BIND_SERVICE")
		lines = append(lines, bridgeFirewall(strings.TrimPrefix(u.Env["NEXUL_HTTP_ADDR"], ":"))...)
	}
	if u.Kind == kindLogs {
		lines = append(lines, "MemoryMax=1G")
	}
	if u.Kind == kindComputer { // a removed runner exits 0; its person cannot remove the service, and a restart is refused again
		lines = append(lines, "RestartPreventExitStatus=0")
	}
	lines = append(lines, "Restart=always", "RestartSec=5", "", "[Install]", "WantedBy=multi-user.target", "")
	return strings.Join(lines, "\n")
}

// bridgeFirewall accepts the server's port from Docker's bridges while it runs, so a container such as cloudflared
// reaches it through host.docker.internal on a host whose firewall rejects other inbound traffic. "+" runs the
// command as root and "-" lets the service start on a host without iptables.
func bridgeFirewall(port string) []string {
	if port == "" {
		return nil
	}
	var lines []string
	for _, iface := range []string{"docker0", "br+"} {
		rule := fmt.Sprintf("INPUT -i %s -p tcp --dport %s -j ACCEPT", iface, port)
		lines = append(lines,
			fmt.Sprintf(`ExecStartPre=-+/bin/sh -c "iptables -C %s 2>/dev/null || iptables -I %s"`, rule, rule),
			fmt.Sprintf(`ExecStopPost=-+/bin/sh -c "iptables -D %s"`, rule))
	}
	return lines
}

type launchd struct{ h *Host }

func (l launchd) label(u Unit) string   { return "io.nexul." + u.Name }
func (l launchd) path(u Unit) string    { return filepath.Join(l.h.Paths.Services, l.label(u)+".plist") }
func (l launchd) target(u Unit) string  { return l.domain(u) + "/" + l.label(u) }
func (l launchd) logPath(u Unit) string { return filepath.Join(l.h.Paths.Logs, u.Name+".log") }

// domain is where the unit's job loads: a unit that runs as a named person is a LaunchDaemon, started at boot and
// kept past logout; every other unit is a LaunchAgent of the installing user.
func (l launchd) domain(u Unit) string {
	if u.User != "" {
		return "system"
	}
	return fmt.Sprintf("gui/%d", l.h.Getuid())
}

func (l launchd) install(ctx context.Context, u Unit) error {
	for _, dir := range []string{l.h.Paths.Services, l.h.Paths.Logs} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(l.path(u), []byte(launchdPlist(l.label(u), u, l.logPath(u))), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", l.path(u), err)
	}
	//nolint:errcheck // bootout fails when the agent is not loaded yet, which is the first install.
	_, _ = l.h.Exec.Run(ctx, "launchctl", "bootout", l.target(u))
	if _, err := l.h.Exec.Run(ctx, "launchctl", "enable", l.target(u)); err != nil {
		return err
	}
	_, err := l.h.Exec.Run(ctx, "launchctl", "bootstrap", l.domain(u), l.path(u))
	return err
}

func (l launchd) remove(ctx context.Context, u Unit) error {
	_, _ = l.h.Exec.Run(ctx, "launchctl", "bootout", l.target(u)) //nolint:errcheck // fails for an agent already unloaded
	if err := os.Remove(l.path(u)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", l.path(u), err)
	}
	return nil
}

func (l launchd) state(ctx context.Context, u Unit) string {
	out, err := l.h.Exec.Run(ctx, "launchctl", "print", l.target(u))
	if err != nil {
		return "not loaded"
	}
	return cmp.Or(field(out, "state", " = "), "unknown")
}

func (l launchd) pid(ctx context.Context, u Unit) string {
	out, _ := l.h.Exec.Run(ctx, "launchctl", "print", l.target(u)) //nolint:errcheck // no answer reads as not known
	return field(out, "pid", " = ")
}

// launchdPath is the PATH a LaunchAgent gets, which otherwise lacks Homebrew's and Docker Desktop's docker.
const launchdPath = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

// launchdPlist inlines the env because launchd has no env file; the plist is 0600 for that reason.
func launchdPlist(label string, u Unit, logPath string) string {
	env := map[string]string{"PATH": launchdPath}
	for k, v := range u.Env {
		env[k] = v
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	plistHead(&b, label, u.Exec)
	b.WriteString("  <key>EnvironmentVariables</key>\n  <dict>\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "    <key>%s</key>\n    <string>%s</string>\n", xmlText(k), xmlText(env[k]))
	}
	b.WriteString("  </dict>\n")
	fmt.Fprintf(&b, "  <key>WorkingDirectory</key>\n  <string>%s</string>\n", xmlText(u.WorkDir))
	if u.User != "" {
		fmt.Fprintf(&b, "  <key>UserName</key>\n  <string>%s</string>\n", xmlText(u.User))
	}
	b.WriteString("  <key>RunAtLoad</key>\n  <true/>\n")
	if u.Kind == kindComputer { // a removed runner exits 0; its person cannot remove the daemon, and a restart is refused again
		b.WriteString("  <key>KeepAlive</key>\n  <dict>\n    <key>SuccessfulExit</key>\n    <false/>\n  </dict>\n")
	}
	if u.Kind != kindComputer {
		b.WriteString("  <key>KeepAlive</key>\n  <true/>\n")
	}
	fmt.Fprintf(&b, "  <key>StandardOutPath</key>\n  <string>%s</string>\n", xmlText(logPath))
	fmt.Fprintf(&b, "  <key>StandardErrorPath</key>\n  <string>%s</string>\n", xmlText(logPath))
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

// plistHead begins a job's property list: its label and the command it runs.
func plistHead(b *strings.Builder, label string, command ...string) {
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`)
	fmt.Fprintf(b, "  <key>Label</key>\n  <string>%s</string>\n  <key>ProgramArguments</key>\n  <array>\n", xmlText(label))
	for _, arg := range command {
		fmt.Fprintf(b, "    <string>%s</string>\n", xmlText(arg))
	}
	b.WriteString("  </array>\n")
}

func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) //nolint:errcheck // a strings.Builder never fails a write
	return b.String()
}

// scm registers units with the Windows Service Control Manager; each runs `nexul service-host <unit>`, which
// supervises the unit's binary with its env.
type scm struct{ h *Host }

func (s scm) install(ctx context.Context, u Unit) error {
	bin := fmt.Sprintf(`"%s" service-host %s`, s.h.ctlPath(), u.Name)
	verb := "create"
	if _, err := s.h.Exec.Run(ctx, "sc.exe", "query", u.Name); err == nil {
		verb = "config"
		s.stop(ctx, u)
	}
	calls := [][]string{
		{verb, u.Name, "binPath=", bin, "start=", "auto", "DisplayName=", u.describe()},
		{"failure", u.Name, "reset=", "86400", "actions=", "restart/5000/restart/5000/restart/5000"},
		// The service host exits non-zero when its unit dies, and this makes that count as a failure to restart on.
		{"failureflag", u.Name, "1"},
		{"start", u.Name},
	}
	for _, args := range calls {
		if _, err := s.h.Exec.Run(ctx, "sc.exe", args...); err != nil {
			return err
		}
	}
	return nil
}

func (s scm) remove(ctx context.Context, u Unit) error {
	if _, err := s.h.Exec.Run(ctx, "sc.exe", "query", u.Name); err != nil {
		return nil
	}
	s.stop(ctx, u)
	_, err := s.h.Exec.Run(ctx, "sc.exe", "delete", u.Name)
	return err
}

// stop asks the service to stop and waits until it has, because sc.exe returns while it is still stopping.
func (s scm) stop(ctx context.Context, u Unit) {
	_, _ = s.h.Exec.Run(ctx, "sc.exe", "stop", u.Name) //nolint:errcheck // fails when it is already stopped
	s.h.until(ctx, func(ctx context.Context) bool { return s.state(ctx, u) == "stopped" })
}

func (s scm) state(ctx context.Context, u Unit) string {
	out, err := s.h.Exec.Run(ctx, "sc.exe", "query", u.Name)
	if err != nil {
		return "not installed"
	}
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(line, ":")
		fields := strings.Fields(v)
		if ok && strings.TrimSpace(k) == "STATE" && len(fields) >= 2 {
			return strings.ToLower(fields[1])
		}
	}
	return "unknown"
}

// pid is the service host's, which ends with the server it runs.
func (s scm) pid(ctx context.Context, u Unit) string {
	out, _ := s.h.Exec.Run(ctx, "sc.exe", "queryex", u.Name) //nolint:errcheck // no answer reads as not known
	return field(out, "PID", ":")
}

// logonTask runs a computer's runner on Windows as a Task Scheduler task of the person's own, started when they log on.
// A service under their account would need their password, which the install never asks for (ADR 0146).
type logonTask struct{ h *Host }

func (l logonTask) path(u Unit) string { return filepath.Join(u.Dir, "task.xml") }

func (l logonTask) install(ctx context.Context, u Unit) error {
	if err := os.WriteFile(l.path(u), utf16File(taskXML(u, l.h.ctlPath())), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", l.path(u), err)
	}
	if _, err := l.h.Exec.Run(ctx, "schtasks.exe", "/create", "/tn", u.Name, "/xml", l.path(u), "/f"); err != nil {
		return err
	}
	_, err := l.h.Exec.Run(ctx, "schtasks.exe", "/run", "/tn", u.Name)
	return err
}

// survivesStart gives the runner's first start a moment, since Windows Security can delete an unsigned nexul.exe as the
// task launches it, taking the task with it, which would leave an install that said it worked and never runs. The runner
// and its credential stay, so running the command again after allowing the file puts the task back.
func (l logonTask) survivesStart(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(2 * l.h.PollInterval):
	}
	dir := l.h.unitDir(computerUnit)
	for _, path := range []string{l.h.ctlPath(), filepath.Join(dir, l.h.exeName(binaryFor(kindRunner)))} {
		if !fileExists(path) {
			return fmt.Errorf("%s was deleted as the runner started, which is Windows Security quarantining it; restore it under "+
				"Windows Security > Virus & threat protection > Protection history (Actions > Allow on device), then run the command again", path)
		}
	}
	return nil
}

// state is the task's status as Task Scheduler words it, lowercased (running, ready, disabled), or not installed.
func (l logonTask) state(ctx context.Context, u Unit) string {
	out, err := l.h.Exec.Run(ctx, "schtasks.exe", "/query", "/tn", u.Name, "/fo", "csv", "/nh")
	if err != nil {
		return "not installed"
	}
	fields := strings.Split(firstLine(out, ""), ",")
	if len(fields) < 3 {
		return "unknown"
	}
	return strings.ToLower(strings.Trim(fields[len(fields)-1], `" `))
}

func (l logonTask) remove(ctx context.Context, u Unit) error {
	if _, err := l.h.Exec.Run(ctx, "schtasks.exe", "/query", "/tn", u.Name); err != nil {
		return nil
	}
	_, _ = l.h.Exec.Run(ctx, "schtasks.exe", "/end", "/tn", u.Name) //nolint:errcheck // fails when it is not running
	_, err := l.h.Exec.Run(ctx, "schtasks.exe", "/delete", "/tn", u.Name, "/f")
	return err
}

// taskXML is the person's logon task: run in their session without elevation, for as long as they stay logged on and
// on battery too, by the service host, which keeps the runner running inside it.
func taskXML(u Unit, ctl string) string {
	user := xmlText(u.User)
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>` + xmlText(u.describe()) + `</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <UserId>` + user + `</UserId>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>` + user + `</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>3</Count>
    </RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + xmlText(`"`+ctl+`"`) + `</Command>
      <Arguments>service-host ` + xmlText(u.Name) + `</Arguments>
      <WorkingDirectory>` + xmlText(u.WorkDir) + `</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`
}

// utf16File is text as Task Scheduler reads a task file: UTF-16, little-endian, with its byte order mark.
func utf16File(text string) []byte {
	units := utf16.Encode([]rune("\ufeff" + text))
	out := make([]byte, 0, 2*len(units))
	for _, u := range units {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

// field is the value of the first line of s that reads key, sep and a value.
func field(s, key, sep string) string {
	for line := range strings.Lines(s) {
		if k, v, ok := strings.Cut(line, sep); ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstLine(s, fallback string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if line == "" {
		return fallback
	}
	return line
}
