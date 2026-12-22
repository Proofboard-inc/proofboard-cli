//go:build linux

package commands

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestDiscoverIDEWorkspacesFromRunningProcess(t *testing.T) {
	repoDir := t.TempDir()
	gitInit := exec.Command("git", "init", "--initial-branch=main")
	gitInit.Dir = repoDir
	if output, err := gitInit.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, output)
	}

	// The fake IDE is a script, not a renamed copy of /bin/sleep. On systems
	// whose sleep is a multi-call binary (uutils coreutils, as on current
	// Ubuntu runners, or busybox) a copy named "pbide" dispatches on its own
	// name, prints "unknown program" and exits at once. The test then raced the
	// exit: it passed when ps caught the process alive and failed (a zombie
	// with no /proc cwd) when it did not, which is why it failed in the full
	// suite and passed alone. A script keeps the process name "pbide" (the
	// kernel names a #! process after the script) and stays alive until killed.
	fakeIDE := filepath.Join(t.TempDir(), "pbide")
	script := "#!/bin/sh\nwhile :; do sleep 1; done\n"
	if err := os.WriteFile(fakeIDE, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake IDE: %v", err)
	}

	process := exec.Command(fakeIDE)
	process.Dir = repoDir
	if err := process.Start(); err != nil {
		t.Fatalf("start fake IDE: %v", err)
	}
	t.Cleanup(func() {
		_ = process.Process.Kill()
		_ = process.Wait()
	})

	deadline := time.Now().Add(2 * time.Second)
	for {
		workspaces, discoverErr := discoverIDEWorkspaces(context.Background(), []string{"pbide"})
		if discoverErr != nil {
			t.Fatalf("discover IDE workspaces: %v", discoverErr)
		}
		for _, workspace := range workspaces {
			if workspace == repoDir {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("running IDE workspace %q not found in %#v", repoDir, workspaces)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestDesktopNotificationsRequireLinuxDesktopSession(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	if desktopNotificationsAvailable() {
		t.Fatal("desktop notifications reported available without a Linux desktop session")
	}

	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/tmp/proofboard-test-session-bus")
	if !desktopNotificationsAvailable() {
		t.Fatal("desktop notifications reported unavailable with a session bus")
	}
}
