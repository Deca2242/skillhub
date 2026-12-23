// Command skillhub manages the agent skills the user installed. This is the
// composition root: it builds Paths from the environment and every real
// adapter, and hands them to an entry point.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/Deca2242/skillhub/internal/adapters/clock"
	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/git"
	"github.com/Deca2242/skillhub/internal/adapters/github"
	"github.com/Deca2242/skillhub/internal/adapters/httpsget"
	"github.com/Deca2242/skillhub/internal/adapters/launchd"
	"github.com/Deca2242/skillhub/internal/adapters/notify"
	"github.com/Deca2242/skillhub/internal/adapters/openaicompat"
	"github.com/Deca2242/skillhub/internal/adapters/proc"
	"github.com/Deca2242/skillhub/internal/adapters/projectlock"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/skillssh"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/adapters/systemd"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/entrypoints/cli"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/version"
)

func main() {
	// The language is chosen once, here, before the CLI or the TUI builds any
	// text. run does not choose it, so it stays the default catalog in tests.
	text.UseLanguage(chooseLanguage(os.Getenv))
	if runtime.GOOS == "darwin" {
		text.UseLaunchd()
	}
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// chooseLanguage picks the interface language: the setting in settings.toml
// when there is one, otherwise the locale in getenv (docs/design-v3.md
// section 9). A settings file that cannot be read is ignored here; the commands
// that need the settings report it.
func chooseLanguage(getenv func(string) string) string {
	setting := ""
	if p, err := paths.FromOS(); err == nil {
		setting, _ = settings.New(p).Language() //nolint:errcheck // an unreadable file falls back to the locale.
	}
	return text.LanguageFrom(setting, getenv)
}

// run starts the entry point args ask for. With no command, in a terminal,
// skillhub opens the terminal UI (docs/design.md section 9).
func run(args []string, stdin *os.File, stdout, stderr *os.File) int {
	return runWith(args, stdin, stdout, stderr, compose)
}

func runWith(args []string, stdin *os.File, stdout, stderr *os.File, newApp func() (*app.App, error)) int {
	interactive := isTerminal(stdin) && isTerminal(stdout)
	if len(args) == 0 && interactive {
		args = []string{"tui"}
	}
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	// A closed terminal must not cut a write; under nohup SIGHUP stays ignored.
	if !signal.Ignored(syscall.SIGHUP) {
		signal.Notify(sigCh, syscall.SIGHUP)
	}
	stopSignals := func() { signal.Stop(sigCh) }
	defer stopSignals()
	return cli.Run(args, cli.Env{
		Stdin: stdin, Stdout: stdout, Stderr: stderr,
		Interactive: interactive,
		Executable:  exe,
		Version:     version.String(),
		Signals:     sigCh,
		StopSignals: stopSignals,
		NewApp:      newApp,
		TUI: func(out, errOut io.Writer) int {
			a, err := newApp()
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 2
			}
			return tui.Run(a, stdin, out, errOut)
		},
	})
}

// isTerminal reports whether f is a character device, such as a terminal.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// compose builds the facade over the real adapters. Every command a real
// tool runs goes through the one process runner.
func compose() (*app.App, error) {
	return composeWith(func(p paths.Paths) ports.ProcessRunner { return proc.NewWithGuard(p.Guard()) })
}

// platform is what depends on the operating system.
type platform struct {
	background    ports.BackgroundService
	backgroundDir string
	notifier      ports.Notifier
	// refuseCloneWrites keeps git clones read only: their ACLs and attributes
	// are unproven on macOS.
	refuseCloneWrites bool
}

// platformFor chooses by goos: launchd and osascript on macOS, systemd and
// notify-send everywhere else. uid names the user's launchd domain.
func platformFor(goos string, p paths.Paths, runner ports.ProcessRunner, files ports.FileOps, uid int) platform {
	if goos == "darwin" {
		return platform{
			background:        launchd.New(p, runner, files, uid),
			backgroundDir:     p.LaunchAgentsDir(),
			notifier:          notify.NewAppleScript(runner),
			refuseCloneWrites: true,
		}
	}
	return platform{
		background:    systemd.New(p, runner, files),
		backgroundDir: p.SystemdUserDir(),
		notifier:      notify.New(runner),
	}
}

// composeWith is compose over the process runner newRunner builds.
func composeWith(newRunner func(paths.Paths) ports.ProcessRunner) (*app.App, error) {
	p, err := paths.FromOS()
	if err != nil {
		return nil, fmt.Errorf("resolve the paths: %w", err)
	}
	runner := newRunner(p)
	files := fsadapter.NewFileOps(p.Guard())
	agents, err := data.LoadAgents(p, files)
	if err != nil {
		return nil, fmt.Errorf("load the agents table: %w", err)
	}
	gh, err := github.New(runner, p)
	if err != nil {
		return nil, fmt.Errorf("prepare GitHub: %w", err)
	}
	// One lock store: version 1 rewrites entries through it, and the engine
	// takes it both as its lock and as the one that drops an empty lock.
	lock := skillslock.New(p, files)
	st := statefile.New(p)
	web, err := httpsget.New(runner)
	if err != nil {
		return nil, fmt.Errorf("prepare the website reader: %w", err)
	}
	system := platformFor(runtime.GOOS, p, runner, files, os.Getuid())
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	// Copying skills into the project (docs/design-v3.md 6.3): the lock of the
	// project, the lock of any other project (read only) and the confined copy
	// of a skill folder, which may be a link.
	sources := fsadapter.NewSourceOps(p.Guard())
	return app.New(app.Deps{
		Paths:         p,
		Agents:        agents,
		Files:         files,
		Dirs:          fsadapter.NewScanner(p.Guard()),
		Lock:          lock,
		ManagedLock:   lock,
		Links:         fsadapter.NewLinkOps(p.Guard()),
		State:         st,
		Insights:      st,
		Settings:      settings.New(p),
		GitHub:        gh,
		Git:           git.New(runner),
		Notifier:      system.notifier,
		Background:    system.background,
		BackgroundDir: system.backgroundDir,

		RefuseCloneWrites: system.refuseCloneWrites,
		Clock:             clock.System{},
		Catalog:           catalogFor(runner, os.Getenv),
		Web:               web,
		ProjectDir:        cwd,
		Project:           fsadapter.NewProjectOps(p.Guard()),
		AI:                aiFor(runner, os.LookupEnv),
		AINotice:          st,
		Language:          text.Language(),
		ProjectLock:       projectlock.New(p, cwd, files, files),
		ReadForeignLock:   func(path string) (domain.SkillsLock, error) { return skillslock.ReadForeign(files, path) },
		OpenProjectLock:   func(dir string) projectcopy.Lock { return projectlock.New(p, dir, files, files) },
		StageSkill: func(from, to string) (projectcopy.Staged, error) {
			got, err := sources.StageSkill(from, to)
			return projectcopy.Staged{TreeSHA: got.TreeSHA, ContentHash: got.ContentHash}, err
		},
	})
}

// aiFor wires the optional AI summary (docs/design-v3.md section 8): an
// OpenAI-compatible API reached by curl through runner, whose output is
// bounded to the size of an answer. lookup reads the variable ai_key_env
// names, only when a summary is asked for; the key is never added to curl's
// environment.
func aiFor(runner ports.ProcessRunner, lookup func(string) (string, bool)) app.AI {
	if r, ok := runner.(proc.Runner); ok {
		runner = r.WithMaxOutputBytes(openaicompat.MaxResponseBytes + 64)
	}
	return app.AI{
		New: func(baseURL, model, keyEnv string) (app.Summarizer, error) {
			c, err := openaicompat.New(runner, openaicompat.Config{BaseURL: baseURL, Model: model, KeyEnv: keyEnv}, lookup)
			if err != nil {
				return nil, err
			}
			return c, nil
		},
		CheckBaseURL: openaicompat.CheckBaseURL,
		CheckKeyEnv:  openaicompat.CheckKeyEnv,
	}
}

// catalogFor builds the skills.sh catalog over runner. SKILLS_API_URL, the
// variable the official CLI reads, replaces the base URL. An unsafe one
// fails only the catalog calls, so every other command keeps working.
func catalogFor(runner ports.ProcessRunner, getenv func(string) string) ports.Catalog {
	c, err := skillssh.New(runner, getenv("SKILLS_API_URL"))
	if err != nil {
		return brokenCatalog{err: err}
	}
	return c
}

// brokenCatalog answers every search with the error that kept the real one
// from being built.
type brokenCatalog struct{ err error }

func (b brokenCatalog) Search(context.Context, string, int) ([]ports.CatalogSkill, error) {
	return nil, b.err
}
