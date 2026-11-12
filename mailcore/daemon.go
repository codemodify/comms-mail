package mailcore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"goframework.io/app-plugin/client/ensure"
	"goframework.io/app-plugin/client/ensure/userservice"
)

// Starting comms-maild. The window needs the daemon; rather than tell the
// user to start it by hand, it starts it, through goframework's
// app-plugin/client/ensure (R115): the user's service first when the socket
// is the default (the systemd user unit `comms-maild install` put in place,
// or any user service system-service knows), else the comms-maild beside
// the window's own program or on PATH, detached, its output appended to
// comms-maild.out beside its own log, waited for until its socket answers,
// one start for windows starting together. `comms-maild install` also
// starts it at every login, so mail syncs and notifies with no window open.

// ErrDaemonRunning is the error of a second comms-maild on the same socket.
var ErrDaemonRunning = errors.New("a comms-maild is already running")

// ServiceName is the systemd user unit comms-maild installs as.
const ServiceName = "comms-maild.service"

// DaemonName is comms-maild's program.
const DaemonName = "comms-maild"

// ensureDaemon is ensure.Daemon; tests stand in for it.
var ensureDaemon = ensure.Daemon

// EnsureDaemon connects to the daemon on sock, starting it first when
// nothing answers there; starting, when given, is told that it is being
// started (not when it answered at once). Its error is a sentence for the
// window: "comms-maild not found next to this program or on PATH", or
// comms-maild's exit and last words with its log.
func EnsureDaemon(sock string, starting func()) (*Client, error) {
	return EnsureDaemonFor(context.Background(), sock, "", starting)
}

// EnsureDaemonFor is EnsureDaemon for the front end named name ("gui",
// "tui", "wui"), within ctx.
func EnsureDaemonFor(ctx context.Context, sock, name string, starting func()) (*Client, error) {
	dial := func(wait time.Duration) (*Client, error) {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		return Connect(ctx, ClientOptions{Address: sock, Name: name})
	}
	if cli, err := dial(300 * time.Millisecond); err == nil {
		return cli, nil
	}
	options := ensure.Options{
		Name:    DaemonName,
		Address: sock,
		Env:     []string{EnvSock + "=" + sock},
		Output:  filepath.Join(DataDir(), "logs", "comms-maild.out"), // comms-maild.log is the daemon's own
		Lock:    sock + ".start.lock",
		Timeout: 15 * time.Second,
	}
	if sock == DefaultSocket() {
		options.Service = userservice.Starter(DaemonName) // comms-maild.service under systemd; the same name elsewhere
	}
	if starting != nil {
		options.Starting = func(ensure.How) { starting() }
	}
	if _, err := ensureDaemon(ctx, options); err != nil {
		return nil, err
	}
	return dial(10 * time.Second)
}

// ---- start at login ---------------------------------------------------------

func systemdUserDir() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".config")
	}
	return filepath.Join(base, "systemd", "user")
}

func autostartFile() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".config")
	}
	return filepath.Join(base, "autostart", "comms-maild.desktop")
}

// ServiceInstalled reports whether the systemd user unit is in place.
func ServiceInstalled() bool {
	_, err := os.Stat(filepath.Join(systemdUserDir(), ServiceName))
	return err == nil
}

// systemctl runs systemctl with args (tests stand in for it: they must
// never touch the real user manager).
var systemctl = func(args ...string) ([]byte, error) {
	return exec.Command("systemctl", args...).CombinedOutput()
}

// hasUserSystemd reports whether a systemd user manager runs this session.
var hasUserSystemd = func() bool {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	_, err := systemctl("--user", "show-environment")
	return err == nil
}

// serviceUnit is the systemd user unit that runs exe.
func serviceUnit(exe string) string {
	return `[Unit]
Description=comms-mail daemon — mail accounts, sync and sending
Documentation=https://github.com/codemodify/comms-mail/blob/dev/docs/mail.md

[Service]
ExecStart=` + systemdQuote(exe) + `
Restart=on-failure
RestartSec=5
# A second daemon on the same socket exits 3: restarting it would only
# clash again.
RestartPreventExitStatus=3

[Install]
WantedBy=default.target
`
}

// autostartEntry is the XDG autostart entry that runs exe at login, for a
// desktop without a systemd user session.
func autostartEntry(exe string) string {
	return `[Desktop Entry]
Type=Application
Name=comms-mail daemon
Comment=Mail accounts, sync and sending for comms-mail
Exec=` + desktopQuote(exe) + `
NoDisplay=true
X-GNOME-Autostart-enabled=true
`
}

func systemdQuote(s string) string {
	if !strings.ContainsAny(s, " \t\"'\\") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func desktopQuote(s string) string {
	if !strings.ContainsAny(s, " \t\"'\\`$") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\\\`, `"`, `\"`, "`", "\\`", "$", `\$`).Replace(s) + `"`
}

// InstallService makes comms-maild (the program at exe) start at every
// login: a systemd user unit, enabled — started now too, unless a daemon
// already answers on the socket — or, with no systemd user session, an
// XDG autostart entry. It says what it did.
func InstallService(exe string) (string, error) {
	if !filepath.IsAbs(exe) {
		return "", fmt.Errorf("comms-maild: %q is not an absolute path", exe)
	}
	running := false
	if cli, err := DialWait(DefaultSocket(), 300*time.Millisecond); err == nil {
		running = true
		cli.Close()
	}
	if hasUserSystemd() {
		dir := systemdUserDir()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		unit := filepath.Join(dir, ServiceName)
		if err := WriteFileAtomic(unit, []byte(serviceUnit(exe)), 0o644); err != nil {
			return "", err
		}
		if out, err := systemctl("--user", "daemon-reload"); err != nil {
			return "", fmt.Errorf("systemctl daemon-reload: %v: %s", err, out)
		}
		args := []string{"--user", "enable", ServiceName}
		if !running {
			args = []string{"--user", "enable", "--now", ServiceName}
		}
		if out, err := systemctl(args...); err != nil {
			return "", fmt.Errorf("systemctl enable: %v: %s", err, out)
		}
		msg := "Installed " + unit + "; comms-maild starts at every login."
		if running {
			msg += " A comms-maild is running now; the service takes over at the next login (or stop that one and run: systemctl --user start comms-maild)."
		} else {
			msg += " Started it now."
		}
		return msg, nil
	}
	p := autostartFile()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	if err := WriteFileAtomic(p, []byte(autostartEntry(exe)), 0o644); err != nil {
		return "", err
	}
	return "Installed " + p + "; comms-maild starts at every login (no systemd user session here, so an autostart entry).", nil
}

// UninstallService undoes InstallService (a running daemon keeps running).
func UninstallService() (string, error) {
	var done []string
	unit := filepath.Join(systemdUserDir(), ServiceName)
	if _, err := os.Stat(unit); err == nil {
		_, _ = systemctl("--user", "disable", ServiceName)
		if err := os.Remove(unit); err != nil {
			return "", err
		}
		_, _ = systemctl("--user", "daemon-reload")
		done = append(done, "removed "+unit)
	}
	if _, err := os.Stat(autostartFile()); err == nil {
		if err := os.Remove(autostartFile()); err != nil {
			return "", err
		}
		done = append(done, "removed "+autostartFile())
	}
	if len(done) == 0 {
		return "comms-maild was not set to start at login.", nil
	}
	return strings.Join(done, "; ") + ". comms-maild no longer starts at login.", nil
}
