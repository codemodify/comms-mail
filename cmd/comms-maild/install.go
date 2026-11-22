package main

// Starting at login. The front ends start comms-maild when it does not
// answer (goframework's app-plugin/client/ensure, R115), the user's service
// first: userservice.Starter("comms-maild"). `install` makes that service,
// so the daemon starts at every login (mail syncs and notifies with no
// window open) and the service manager restarts it after a crash;
// `uninstall` takes it away. Both go through goframework's
// system-service-all/manage in the user's scope, so whatever the system
// runs: a systemd user unit, a launchd agent, the Windows Run key's entry,
// a crontab's @reboot line (the BSDs, OpenRC, SysV).
//
//	comms-maild install     # start at every login (and now)
//	comms-maild uninstall   # stop starting at login

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/app-plugin/client/ensure"
	"goframework.io/system-service-all/manage"
	spec "goframework.io/system-service-spec"
)

// The service managers, the system's, and whether a daemon answers; the
// tests stand in for them: they must never reach the user's own service
// manager.
var (
	newManager  = manage.New
	openManager = manage.Open
	system      = manage.System
	running     = daemonAnswers
	// supportsIn tells what the system's manager does for a scope
	// (manage.SupportsIn, R173; the system's name is the tests')
	supportsIn = func(_ string, scope spec.Scope, feature spec.Feature) bool { return manage.SupportsIn(scope, feature) }
)

// userService is the user service that runs the program at exe at every
// login, restarted 5 s after a failure (serviceOn says whether it can be).
func userService(exe string) spec.Service {
	return spec.Service{
		Name:            mailcore.DaemonName,
		Description:     "comms-mail daemon: mail accounts, sync and sending",
		Documentation:   "https://github.com/codemodify/comms-mail/blob/dev/docs/mail.md",
		Executable:      exe,
		Scope:           spec.ScopeUser,
		StartAtBoot:     true, // at login, for the user's scope
		Restart:         spec.RestartOnFailure,
		RestartDelaySec: 5,
	}
}

// serviceOn is userService as the service manager named system (manage's
// System: "systemd", "launchd", ...) can run it, asked of the manager
// before anything is made (manage.SupportsIn, R173, R183): restarted
// after a failure but not after ending because another comms-maild
// answers on the socket (exit 3, ensure.ExitAnother: restarting would
// only meet it again: RestartPreventExitStatus) where the manager can say
// both; not restarted at all where it restarts nothing for a user's
// service (the Windows Run key, cron's @reboot) or cannot tell exit 3 from
// a failure (launchd's KeepAlive: it would restart into the clash).
func serviceOn(system, exe string) spec.Service {
	service := userService(exe)
	switch {
	case !supportsIn(system, spec.ScopeUser, spec.FeatureRestartOnFailure),
		!supportsIn(system, spec.ScopeUser, spec.FeatureRestartPreventExitStatus):
		service.Restart, service.RestartDelaySec = spec.RestartNever, 0
	default:
		service.RestartPreventExitStatus = []int{ensure.ExitAnother}
	}
	return service
}

// installService makes comms-maild (the program at exe) start at every
// login, as the user's service, started now too unless a daemon already
// answers. It says what it did.
func installService(exe string) (string, error) {
	if !filepath.IsAbs(exe) {
		return "", fmt.Errorf("%q is not an absolute path", exe)
	}
	name, _ := system()
	wanted := serviceOn(name, exe)
	manager, err := newManager(wanted)
	if err != nil {
		return "", fmt.Errorf("a user service: %w", err)
	}
	answering := running()
	if err := manager.Install(); err != nil {
		return "", fmt.Errorf("installing the user service: %w", err)
	}
	msg := "Installed " + where(manager) + "; " + mailcore.DaemonName + " starts at every login."
	if answering {
		return msg + " A " + mailcore.DaemonName + " is running now, so the service was not started; it takes over at the next login, or when a window starts after that one stopped.", nil
	}
	if err := manager.Start(); err != nil {
		return "", fmt.Errorf("installed %s, but starting it: %w", where(manager), err)
	}
	return msg + " Started it now.", nil
}

// uninstallService undoes installService: the service is stopped, disabled
// and removed (a daemon it ran stops with it; the next window starts one of
// its own).
func uninstallService() (string, error) {
	manager, err := openManager(mailcore.DaemonName, spec.ScopeUser)
	if errors.Is(err, spec.ErrNotInstalled) || errors.Is(err, spec.ErrUnsupported) {
		return mailcore.DaemonName + " was not set to start at login.", nil
	}
	if err != nil {
		return "", fmt.Errorf("the user service: %w", err)
	}
	place := where(manager)
	if err := manager.Uninstall(); err != nil {
		return "", fmt.Errorf("removing the user service: %w", err)
	}
	return "Removed " + place + ". " + mailcore.DaemonName + " no longer starts at login.", nil
}

// where names the service as installed: its file where the manager has one
// (a systemd unit, a launchd plist), else its name and the manager's.
func where(manager spec.Manager) string {
	if file, ok := manager.(interface{ Path() (string, error) }); ok {
		if path, err := file.Path(); err == nil && path != "" {
			return filepath.FromSlash(path)
		}
	}
	name, err := system()
	if err != nil {
		name = "the system's"
	}
	return "the user service " + mailcore.DaemonName + " (" + name + ")"
}

// daemonAnswers reports whether a comms-maild answers on the default socket.
func daemonAnswers() bool {
	client, err := mailcore.DialWait(mailcore.DefaultSocket(), 300*time.Millisecond)
	if err != nil {
		return false
	}
	client.Close()
	return true
}
