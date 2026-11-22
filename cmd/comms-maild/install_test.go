package main

import (
	"errors"
	"strings"
	"testing"

	"goframework.io/app-plugin/client/ensure"
	launchd "goframework.io/system-service-launchd/manage"
	spec "goframework.io/system-service-spec"
	systemd "goframework.io/system-service-systemd/manage"
)

// fakeManager is a user service the tests install: what was asked of it,
// recorded; none reaches the user's own service manager.
type fakeManager struct {
	spec.Manager
	service spec.Service
	calls   *[]string
	path    string
	fail    error // of Install
}

func (thisRef fakeManager) Service() spec.Service { return thisRef.service }
func (thisRef fakeManager) Install() error {
	*thisRef.calls = append(*thisRef.calls, "install")
	return thisRef.fail
}
func (thisRef fakeManager) Start() error {
	*thisRef.calls = append(*thisRef.calls, "start")
	return nil
}
func (thisRef fakeManager) Uninstall() error {
	*thisRef.calls = append(*thisRef.calls, "uninstall")
	return nil
}
func (thisRef fakeManager) Path() (string, error) { return thisRef.path, nil }

// standIn replaces the service managers, the system's name, what its
// manager does for a user's service and the daemon's check for the test,
// and puts them back at its end.
func standIn(t *testing.T, systemName string, answering bool, newer func(spec.Service) (spec.Manager, error), opener func(string, spec.Scope) (spec.Manager, error)) {
	oldNew, oldOpen, oldSystem, oldRunning := newManager, openManager, system, running
	t.Cleanup(func() { newManager, openManager, system, running = oldNew, oldOpen, oldSystem, oldRunning })
	newManager, openManager = newer, opener
	system = func() (string, error) { return systemName, nil }
	running = func() bool { return answering }
	userFeatures(t)
}

// userFeatures stands in for manage.SupportsIn as each system's manager
// answers for a user's service (R173, R183): systemd restarts on failure
// and keeps exit 3 from restarting; launchd restarts but cannot tell exit
// 3 apart; the Windows Run key and cron's @reboot (the BSDs, OpenRC, SysV)
// restart nothing.
func userFeatures(t *testing.T) {
	old := supportsIn
	t.Cleanup(func() { supportsIn = old })
	supportsIn = func(system string, scope spec.Scope, feature spec.Feature) bool {
		if scope != spec.ScopeUser {
			t.Errorf("asked of scope %v", scope)
		}
		switch system {
		case "systemd":
			return feature == spec.FeatureRestartOnFailure || feature == spec.FeatureRestartPreventExitStatus
		case "launchd":
			return feature == spec.FeatureRestartOnFailure
		}
		return false
	}
}

// install makes the user service the front ends' ensure starts
// (userservice.Starter("comms-maild")): at every login, restarted after a
// failure but not after exit 3, started now when nothing answers;
// uninstall takes it away.
func TestInstallService(t *testing.T) {
	var calls []string
	var made []spec.Service
	unit := "/home/someone/.config/systemd/user/comms-maild.service"
	standIn(t, "systemd", false, func(service spec.Service) (spec.Manager, error) {
		made = append(made, service)
		return fakeManager{service: service, calls: &calls, path: unit}, nil
	}, func(name string, scope spec.Scope) (spec.Manager, error) {
		if name != "comms-maild" || scope != spec.ScopeUser {
			t.Errorf("opened %q in scope %v", name, scope)
		}
		return fakeManager{calls: &calls, path: unit}, nil
	})

	msg, err := installService("/opt/comms mail/comms-maild")
	if err != nil {
		t.Fatal(err)
	}
	if len(made) != 1 {
		t.Fatalf("%d services made", len(made))
	}
	made0 := made[0]
	if made0.Name != "comms-maild" || made0.Executable != "/opt/comms mail/comms-maild" || made0.Scope != spec.ScopeUser ||
		!made0.StartAtBoot || made0.Restart != spec.RestartOnFailure || made0.RestartDelaySec != 5 ||
		len(made0.RestartPreventExitStatus) != 1 || made0.RestartPreventExitStatus[0] != 3 || len(made0.Extras) != 0 {
		t.Fatalf("the service: %+v", made0)
	}
	if strings.Join(calls, "|") != "install|start" || msg != "Installed "+unit+"; comms-maild starts at every login. Started it now." {
		t.Fatalf("calls %q msg %q", calls, msg)
	}

	calls = nil
	if msg, err := uninstallService(); err != nil || strings.Join(calls, "|") != "uninstall" || msg != "Removed "+unit+". comms-maild no longer starts at login." {
		t.Fatalf("uninstall: calls %q msg %q err %v", calls, msg, err)
	}

	if _, err := installService("relative/comms-maild"); err == nil {
		t.Fatal("installed a relative path")
	}
}

// A daemon answering already is left as it is: installed, not started.
func TestInstallServiceWithADaemonRunning(t *testing.T) {
	var calls []string
	standIn(t, "systemd", true, func(service spec.Service) (spec.Manager, error) {
		return fakeManager{service: service, calls: &calls, path: "/u/comms-maild.service"}, nil
	}, nil)
	msg, err := installService("/usr/bin/comms-maild")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, "|") != "install" || !strings.Contains(msg, "is running now, so the service was not started") {
		t.Fatalf("calls %q msg %q", calls, msg)
	}
}

// A manager whose user services are not restarted (the Windows Run key:
// R173) is asked for one without, as SupportsIn tells before anything is
// made: it starts at login all the same, and nothing is tried twice.
func TestInstallServiceWithoutRestarts(t *testing.T) {
	var calls []string
	var made []spec.Service
	standIn(t, "windows", false, func(service spec.Service) (spec.Manager, error) {
		made = append(made, service)
		if service.Restart != spec.RestartNever {
			return nil, spec.Unsupported("Restart", "the Run key", "does not restart a program")
		}
		return fakeManager{service: service, calls: &calls}, nil
	}, nil)
	msg, err := installService("/usr/bin/comms-maild")
	if err != nil {
		t.Fatal(err)
	}
	last := made[len(made)-1]
	if len(made) != 1 || last.Restart != spec.RestartNever || last.RestartDelaySec != 0 || !last.StartAtBoot || strings.Join(calls, "|") != "install|start" {
		t.Fatalf("made %+v, calls %q", made, calls)
	}
	// no file to name: the service and the manager
	if !strings.HasPrefix(msg, "Installed the user service comms-maild (windows); ") {
		t.Fatalf("msg %q", msg)
	}

	// another refusal is the error, said
	standIn(t, "systemd", false, func(spec.Service) (spec.Manager, error) {
		return nil, errors.New("no service manager")
	}, nil)
	if _, err := installService("/usr/bin/comms-maild"); err == nil || !strings.Contains(err.Error(), "no service manager") {
		t.Fatalf("err %v", err)
	}
}

// launchd cannot keep a job from restarting after exit 3 alone, so the
// launchd agent is asked without Restart (the workaround's case); every
// other manager gets the service as it is.
func TestTheServiceOnLaunchd(t *testing.T) {
	var made []spec.Service
	var calls []string
	standIn(t, "launchd", false, func(service spec.Service) (spec.Manager, error) {
		made = append(made, service)
		return fakeManager{service: service, calls: &calls, path: "/Users/someone/Library/LaunchAgents/comms-maild.plist"}, nil
	}, nil)
	if _, err := installService("/Applications/comms-maild"); err != nil {
		t.Fatal(err)
	}
	if len(made) != 1 || made[0].Restart != spec.RestartNever || made[0].RestartDelaySec != 0 || !made[0].StartAtBoot {
		t.Fatalf("made %+v", made)
	}
	for name, restarts := range map[string]bool{"systemd": true, "openrc": false, "sysv": false, "windows": false, "freebsd": false, "": false} {
		service := serviceOn(name, "/usr/bin/comms-maild")
		if (service.Restart == spec.RestartOnFailure) != restarts || restarts != (len(service.RestartPreventExitStatus) == 1) {
			t.Errorf("%q: Restart %v, prevented by %v", name, service.Restart, service.RestartPreventExitStatus)
		}
	}

	// the agent launchd would get (rendered, nothing written): at login, no
	// KeepAlive; with Restart it would have restarted on any failure, 3 too
	manager, err := launchd.New(serviceOn("launchd", "/Applications/comms-maild"))
	if err != nil {
		t.Fatal(err)
	}
	plist, err := manager.Render()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plist), "<key>RunAtLoad</key>") || strings.Contains(string(plist), "KeepAlive") {
		t.Fatalf("the agent:\n%s", plist)
	}
}

// Uninstalling with none installed, or no service manager, says so.
func TestUninstallServiceNotInstalled(t *testing.T) {
	for _, refusal := range []error{spec.ErrNotInstalled, spec.ErrUnsupported} {
		standIn(t, "systemd", false, nil, func(string, spec.Scope) (spec.Manager, error) { return nil, refusal })
		if msg, err := uninstallService(); err != nil || msg != "comms-maild was not set to start at login." {
			t.Fatalf("%v: msg %q err %v", refusal, msg, err)
		}
	}
}

// The unit systemd would get (rendered, nothing written): the program, at
// login (default.target), restarted on failure after 5 s, not after 3 (the
// exit of a second comms-maild, which the front ends' ensure knows too).
// The unit the hand-written code wrote said the same.
func TestTheSystemdUnit(t *testing.T) {
	if ensure.ExitAnother != 3 {
		t.Fatalf("ensure.ExitAnother is %d", ensure.ExitAnother)
	}
	userFeatures(t)
	manager, err := systemd.New(serviceOn("systemd", "/opt/comms mail/comms-maild"))
	if err != nil {
		t.Fatal(err)
	}
	unit, err := manager.Render()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`ExecStart="/opt/comms mail/comms-maild"`, "Restart=on-failure", "RestartSec=5s",
		"RestartPreventExitStatus=3", "WantedBy=default.target", "Documentation=https://github.com/codemodify/comms-mail/blob/dev/docs/mail.md"} {
		if !strings.Contains(string(unit), want) {
			t.Errorf("%q not in the unit:\n%s", want, unit)
		}
	}
}
