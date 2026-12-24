//go:build darwin && realmac

package launchd_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/launchd"
	"github.com/Deca2242/skillhub/internal/adapters/proc"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

const realWait = 60 * time.Second

func realLaunchctl(t *testing.T, args ...string) ports.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := proc.New().Run(ctx, ports.Command{Name: "launchctl", Args: args})
	if err != nil {
		t.Fatalf("launchctl %q: %v", args, err)
	}
	return res
}

// waitNotLoaded asserts the assumption that print exits 113 for a job that is
// not loaded. bootout may finish after it returns, so it polls, and logs the
// first other answer.
func waitNotLoaded(t *testing.T, target, when string) {
	t.Helper()
	deadline := time.Now().Add(realWait)
	for first := true; ; first = false {
		res := realLaunchctl(t, "print", target)
		if res.ExitCode == 113 {
			return
		}
		if first {
			t.Logf("%s: print %s first exited %d", when, target, res.ExitCode)
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: ASSUMPTION \"launchctl print exits 113 for a job that is not loaded\" failed: print %s exited %d: %s",
				when, target, res.ExitCode, res.Stderr)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// waitMarker waits for the job to have written its marker.
func waitMarker(t *testing.T, marker, target string) string {
	t.Helper()
	deadline := time.Now().Add(realWait)
	for {
		data, err := os.ReadFile(marker)
		if err == nil {
			return string(data)
		}
		if time.Now().After(deadline) {
			res := realLaunchctl(t, "print", target)
			t.Fatalf("the job did not run within %v (%v); print exited %d:\n%s%s", realWait, err, res.ExitCode, res.Stdout, res.Stderr)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// The life of the agent against the real launchd. The label is the real one,
// the adapter has no other: the runner is disposable.
func TestRealMacLaunchdAgent(t *testing.T) {
	testsupport.RequireRealMac(t)

	home := testsupport.NewHome(t)
	p := home.Paths()
	// The checkout is under the runner's real home, where proc refuses to run.
	t.Chdir(t.TempDir())

	uid := strconv.Itoa(os.Getuid())
	target := "gui/" + uid + "/" + launchd.Label
	plist := filepath.Join(p.LaunchAgentsDir(), launchd.PlistName)

	// Which domains exist here; the adapter uses gui.
	gui := realLaunchctl(t, "print", "gui/"+uid).ExitCode
	t.Logf("print gui/%s exited %d, print user/%s exited %d", uid, gui, uid, realLaunchctl(t, "print", "user/"+uid).ExitCode)
	if gui != 0 {
		t.Fatalf("ASSUMPTION \"the domain gui/<uid> works on the runner\" failed: print exited %d", gui)
	}
	if res := realLaunchctl(t, "print", target); res.ExitCode == 0 {
		t.Fatalf("%s is already loaded; refusing to replace an agent this test did not load", target)
	}
	waitNotLoaded(t, target, "before enable")

	// The job: it records its arguments and PATH, then moves the file in place.
	marker := filepath.Join(t.TempDir(), "marker")
	if strings.Contains(marker, "'") {
		t.Fatalf("marker path %q cannot be quoted", marker)
	}
	job := home.WriteFileMode(".local/bin/skillhub-probe",
		"#!/bin/sh\nprintf '%s\\n' \"$@\" \"$PATH\" > '"+marker+".tmp' && /bin/mv '"+marker+".tmp' '"+marker+"'\n", 0o755)

	s := launchd.New(p, proc.New(), fs.NewFileOps(p.Guard()), os.Getuid())
	ctx := context.Background()
	t.Cleanup(func() {
		realLaunchctl(t, "bootout", target) // fails when nothing is loaded.
		if err := os.Remove(plist); err != nil && !os.IsNotExist(err) {
			t.Errorf("remove the plist: %v", err)
		}
	})

	status := func(when string, want ports.BackgroundStatus) {
		t.Helper()
		got, err := s.Status(ctx)
		if err != nil || got != want {
			t.Fatalf("%s: Status() = %+v, %v; want %+v", when, got, err, want)
		}
	}
	on := ports.BackgroundStatus{Installed: true, Enabled: true, Active: true}
	enable := func(when string) {
		t.Helper()
		if err := s.Enable(ctx, job); err != nil {
			t.Fatalf("%s: ASSUMPTION \"launchd bootstraps a plist under a fake HOME into gui/<uid>\" (or bootstrap right after bootout) failed: Enable() = %v", when, err)
		}
		status(when, on)
		want := "check\n--if-due\n--notify\n/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin\n"
		if got := waitMarker(t, marker, target); got != want {
			t.Errorf("%s: the job saw %q, want %q", when, got, want)
		}
	}

	enable("enable")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	enable("enable again") // replaces the loaded agent, which runs again.

	// Installed but not loaded: the adapter must read 113 as such.
	if res := realLaunchctl(t, "bootout", target); res.ExitCode != 0 {
		t.Fatalf("bootout %s exited %d: %s", target, res.ExitCode, res.Stderr)
	}
	waitNotLoaded(t, target, "after bootout")
	status("after bootout", ports.BackgroundStatus{Installed: true})
	if err := s.Enable(ctx, job); err != nil {
		t.Fatalf("Enable() of an installed, unloaded agent = %v", err)
	}
	status("enable after bootout", on)

	if err := s.Disable(ctx); err != nil {
		t.Fatalf("Disable() = %v", err)
	}
	waitNotLoaded(t, target, "after disable")
	status("after disable", ports.BackgroundStatus{})
	if _, err := os.Lstat(plist); !os.IsNotExist(err) {
		t.Errorf("the plist stayed: %v", err)
	}
	if err := s.Disable(ctx); err != nil {
		t.Errorf("Disable() again = %v", err)
	}
}
