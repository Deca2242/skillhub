// Package launchd implements ports.BackgroundService for macOS with one user
// agent in paths.Paths.LaunchAgentsDir(), which runs
// "skillhub check --if-due --notify" when it is loaded (at login, or when it
// is enabled) and every 15 minutes after that. It is the counterpart of
// package systemd and has not run on a Mac.
//
// The plist is written through ports.FileOps and launchctl runs through
// ports.ProcessRunner. Enabling the agent is a user action: no test or other
// command calls Enable on the real machine.
package launchd

import (
	"context"
	"encoding/xml"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

const defaultCommandTimeout = 10 * time.Second

var _ ports.BackgroundService = (*Service)(nil)

// Label names the agent; PlistName is its file.
const (
	Label     = "io.github.deca2242.skillhub.check"
	PlistName = Label + ".plist"
)

const plistPerm = 0o644

// agentPath is the PATH of the check. launchd agents get a minimal one and
// inherit nothing from a shell, so the places of gh, git and curl, Homebrew's
// included, are named here. No other variable is set: the plist never holds a
// secret.
const agentPath = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

// notFoundExit is what "launchctl print" exits with for a service that is not
// loaded.
const notFoundExit = 113

// Service manages the background check's user agent.
type Service struct {
	path   string
	domain string
	runner ports.ProcessRunner
	files  ports.FileOps
}

// New builds a Service for the user uid that keeps its plist in
// p.LaunchAgentsDir(), writes it through files and runs launchctl through r.
func New(p paths.Paths, r ports.ProcessRunner, files ports.FileOps, uid int) *Service {
	return &Service{
		path:   filepath.Join(p.LaunchAgentsDir(), PlistName),
		domain: "gui/" + strconv.Itoa(uid),
		runner: r,
		files:  files,
	}
}

func (s *Service) target() string { return s.domain + "/" + Label }

// Enable implements ports.BackgroundService. binary must be an absolute path.
// The plist is written first; an agent already loaded is booted out, then the
// new one is bootstrapped.
func (s *Service) Enable(ctx context.Context, binary string) error {
	plist, err := plistContent(binary)
	if err != nil {
		return err
	}
	if err := s.files.WriteFileAtomic(s.path, []byte(plist), plistPerm); err != nil {
		return fmt.Errorf("write %s: %w", PlistName, err)
	}
	if err := s.bootoutIfLoaded(ctx); err != nil {
		return err
	}
	return s.launchctl(ctx, "bootstrap", s.domain, s.path)
}

// Disable implements ports.BackgroundService. Without a plist it does
// nothing; when the loaded agent cannot be booted out, the plist stays.
func (s *Service) Disable(ctx context.Context) error {
	installed, err := s.installed()
	if err != nil || !installed {
		return err
	}
	if err := s.bootoutIfLoaded(ctx); err != nil {
		return err
	}
	if err := s.files.RemoveTree(s.path); err != nil {
		return fmt.Errorf("remove %s: %w", s.path, err)
	}
	return nil
}

// Status implements ports.BackgroundService. Without a plist launchctl is not
// asked. A loaded agent is both enabled and active: launchd has no separate
// timer.
func (s *Service) Status(ctx context.Context) (ports.BackgroundStatus, error) {
	installed, err := s.installed()
	if err != nil || !installed {
		return ports.BackgroundStatus{}, err
	}
	loaded, err := s.loaded(ctx)
	if err != nil {
		return ports.BackgroundStatus{}, err
	}
	return ports.BackgroundStatus{Installed: true, Enabled: loaded, Active: loaded}, nil
}

func (s *Service) installed() (bool, error) {
	ok, err := s.files.Exists(s.path)
	if err != nil {
		return false, fmt.Errorf("check %s: %w", s.path, err)
	}
	return ok, nil
}

func (s *Service) loaded(ctx context.Context) (bool, error) {
	res, err := s.run(ctx, "print", s.target())
	if err != nil {
		return false, err
	}
	switch res.ExitCode {
	case 0:
		return true, nil
	case notFoundExit:
		return false, nil
	}
	return false, exitError("print "+s.target(), res)
}

func (s *Service) bootoutIfLoaded(ctx context.Context) error {
	loaded, err := s.loaded(ctx)
	if err != nil || !loaded {
		return err
	}
	return s.launchctl(ctx, "bootout", s.target())
}

func (s *Service) launchctl(ctx context.Context, args ...string) error {
	res, err := s.run(ctx, args...)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return exitError(strings.Join(args, " "), res)
	}
	return nil
}

func (s *Service) run(ctx context.Context, args ...string) (ports.Result, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultCommandTimeout)
		defer cancel()
	}
	res, err := s.runner.Run(ctx, ports.Command{Name: "launchctl", Args: args})
	if err != nil {
		return ports.Result{}, fmt.Errorf("launchctl %s: %w", strings.Join(args, " "), err)
	}
	return res, nil
}

func exitError(what string, res ports.Result) error {
	msg := strings.TrimSpace(string(res.Stderr))
	if msg == "" {
		msg = strings.TrimSpace(string(res.Stdout))
	}
	return fmt.Errorf("launchctl %s exited %d: %s", what, res.ExitCode, msg)
}

// plistContent is the agent that runs binary.
func plistContent(binary string) (string, error) {
	if !filepath.IsAbs(binary) {
		return "", fmt.Errorf("launchd: binary %q is not an absolute path", binary)
	}
	// Refused, not escaped: EscapeText would turn a character XML cannot hold
	// into U+FFFD, and the agent would run another path.
	if !utf8.ValidString(binary) || strings.ContainsFunc(binary, func(r rune) bool {
		return unicode.IsControl(r) || r == 0xFFFE || r == 0xFFFF
	}) {
		return "", fmt.Errorf("launchd: binary path %q has a character a plist cannot carry", binary)
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- Written by "skillhub background enable"; "skillhub background disable" removes it. -->
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + Label + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + escape(binary) + `</string>
		<string>check</string>
		<string>--if-due</string>
		<string>--notify</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>` + agentPath + `</string>
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>StartInterval</key>
	<integer>900</integer>
</dict>
</plist>
`, nil
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) // a strings.Builder never fails.
	return b.String()
}
