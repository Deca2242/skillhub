// Package cli is the command-line entry point: the Cobra commands of
// docs/design.md section 9 over the use-case facade of internal/app.
//
// Every write is a user action: check never applies, and updates apply asks
// for a confirmation that covers only the candidates it printed, unless
// --yes. While an operation is interrupted every command warns, and apply,
// skip and undo refuse until recover.
package cli

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/critical"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/updates"
)

// Exit codes are part of the interface (docs/design.md section 9).
const (
	exitOK = 0
	// exitPending is check --exit-code with updates pending.
	exitPending = 1
	exitError   = 2
)

// Env is what the composition root hands the command line.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Interactive is true when stdin and stdout are a terminal: only then
	// does a command ask for a confirmation.
	Interactive bool
	// Executable is the path of the running binary, which background enable
	// points the timer at.
	Executable string
	// Version is the formatted build version shown by the root command.
	Version string
	// NewApp builds the facade; commands that need it call it once.
	NewApp func() (*app.App, error)
	// TUI runs the terminal UI and returns its exit code.
	TUI func(stdout, stderr io.Writer) int
	// Signals receives SIGINT and SIGTERM for this run; nil disables signal
	// handling.
	Signals <-chan os.Signal
	// StopSignals stops delivering OS signals before entering the TUI.
	StopSignals func()
	// Exit terminates the process immediately on a second signal outside a
	// critical section; defaults to os.Exit when Signals is non-nil.
	Exit func(int)
}

// exitError carries an exit code; msg, when set, is printed to stderr.
type codeError struct {
	code int
	msg  string
}

func (e *codeError) Error() string { return e.msg }

// fail is an error exit with a message for the user.
func fail(format string, args ...any) error {
	return &codeError{code: exitError, msg: fmt.Sprintf(format, args...)}
}

// failText is fail for a fixed text, which is not a format: text.X values are
// variables because the catalog is chosen at start.
func failText(msg string) error { return &codeError{code: exitError, msg: msg} }

// silent is an exit code whose reason was already printed.
func silent(code int) error { return &codeError{code: code} }

// runner holds one run's state.
type runner struct {
	env Env
	// terminal is stdout before wrapping, for the TUI.
	terminal io.Writer
	ctx      context.Context
	ctrl     *interruptController
	in       *bufio.Reader
	app      *app.App
	warned   bool
}

// Run runs the command line args and returns the exit code.
func Run(args []string, env Env) int {
	if env.Stdin == nil {
		env.Stdin = strings.NewReader("")
	}
	// The TUI gets the real output: it needs to know it is a terminal.
	terminal := env.Stdout
	stopping := make(chan struct{})
	env.Stdout, env.Stderr = guardOutput(env.Stdout, stopping), guardOutput(env.Stderr, stopping)
	errOut := env.Stderr
	if env.Signals != nil && errOut != nil {
		errOut = &syncWriter{w: errOut}
		env.Stderr = errOut
	}
	ctx, ctrl := newInterruptController(env.Signals, env.StopSignals, env.Exit, errOut, stopping)
	defer ctrl.stop()
	ctx = critical.With(ctx, ctrl)
	r := &runner{env: env, terminal: terminal, ctx: ctx, ctrl: ctrl, in: bufio.NewReader(env.Stdin)}
	root := r.root()
	root.SetArgs(args)
	if env.Stdin != nil {
		root.SetIn(env.Stdin)
	}
	if env.Stdout != nil {
		root.SetOut(env.Stdout)
	}
	if env.Stderr != nil {
		root.SetErr(env.Stderr)
	}
	executedCmd, err := root.ExecuteC()
	if err == nil {
		if ctrl.wasCutShort() {
			return ctrl.exitCode()
		}
		return exitOK
	}
	var ce *codeError
	if errors.As(err, &ce) {
		if ce.msg != "" {
			fmt.Fprintln(env.Stderr, text.CLIMsgErrorPrefix+ce.msg)
		}
		if ctrl.wasCutShort() {
			return ctrl.exitCode()
		}
		return ce.code
	}
	fmt.Fprintln(env.Stderr, text.CLIMsgErrorPrefix+explainCmd(executedCmd, err))
	if ctrl.wasCutShort() || (ctrl.signaled() && isInterruptedErr(err)) {
		return ctrl.exitCode()
	}
	return exitError
}

// explainCmd translates Cobra's flag-validation errors in context before
// falling back to explain.
func explainCmd(cmd *cobra.Command, err error) string {
	msg := err.Error()
	if inner, ok := strings.CutPrefix(msg, `required flag(s) "`); ok {
		if names, ok := strings.CutSuffix(inner, `" not set`); ok {
			parts := strings.Split(names, `", "`)
			if len(parts) == 1 && cmd != nil && (cmd.Name() == "link" || cmd.Name() == "unlink") && (parts[0] == "to" || parts[0] == "from") {
				return text.NeedsHarness(cmd.CommandPath(), parts[0])
			}
			formatted := strings.Join(parts, ", --")
			if cmd != nil {
				return fmt.Sprintf(text.CLIMsgBadFlag, fmt.Sprintf(text.CLIMsgRequiredFlag, formatted), cmd.CommandPath())
			}
			return fmt.Sprintf(text.CLIMsgRequiredFlag, formatted)
		}
	}
	if inner, ok := strings.CutPrefix(msg, "if any flags in the group ["); ok {
		if group, missing, ok := strings.Cut(inner, "] are set they must all be set; missing ["); ok {
			missing = strings.TrimSuffix(missing, "]")
			if (group == "yes plan" || group == "plan yes") && missing == "plan" {
				return text.YesNeedsPlan
			}
			if (group == "yes plan" || group == "plan yes") && missing == "yes" {
				return text.PlanWithoutYes
			}
			if cmd != nil {
				return fmt.Sprintf(text.CLIMsgBadFlag, fmt.Sprintf(text.CLIMsgFlagGroupMissing, group, missing), cmd.CommandPath())
			}
			return fmt.Sprintf(text.CLIMsgFlagGroupMissing, group, missing)
		}
	}
	return explain(err)
}

// explain turns an error of the facade into a sentence for the user.
func explain(err error) string {
	var amb *app.AmbiguousError
	if msg, ok := text.CatalogError(err); ok {
		return msg
	}
	switch {
	case errors.As(err, &amb):
		ids := make([]string, len(amb.IDs))
		for i, id := range amb.IDs {
			ids[i] = text.SafeLine(id)
		}
		return fmt.Sprintf(text.CLIMsgAmbiguous, text.SafeLine(amb.Ref)) + "\n  " + strings.Join(ids, "\n  ")
	case errors.Is(err, context.Canceled), errors.Is(err, critical.ErrRefused):
		return text.CLIMsgCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return text.CLIMsgDeadlineExceeded
	case errors.Is(err, updates.ErrInterrupted):
		return text.CLIMsgInterruptedRefuse
	case errors.Is(err, updates.ErrV2OperationPending):
		return text.V2OperationPending
	case errors.Is(err, app.ErrCloneUnsupported):
		return text.CloneUnsupported
	case errors.Is(err, ports.ErrStateLocked):
		return text.CLIMsgStateLocked
	default:
		return fmt.Sprintf(text.CLIMsgError, text.SafeLine(fmt.Sprint(err)))
	}
}

// facade builds the App once and warns about an interrupted operation; every
// command that reads skillhub's state goes through it.
func (r *runner) facade(errOut io.Writer, warn bool) (*app.App, error) {
	if r.app == nil {
		a, err := r.env.NewApp()
		if err != nil {
			return nil, fail(text.CLIMsgCompose, text.SafeLine(fmt.Sprint(err)))
		}
		r.app = a
	}
	if warn && !r.warned {
		r.warned = true
		op, ok, err := r.app.Interrupted()
		if err != nil {
			return nil, err
		}
		if ok {
			if errOut == nil {
				errOut = r.env.Stderr
			}
			if errOut != nil {
				fmt.Fprintf(errOut, text.CLIMsgInterruptedWarning,
					opKind(op.Kind), text.SafeLine(op.Target), formatTime(op.StartedAt))
			}
		}
	}
	return r.app, nil
}

// warnUnread prints, on errOut, a line for every directory or entry the app
// could not read and what is shown meanwhile (docs/design-v3.md, rule R6).
// The output on stdout does not change, so a script reading it still can.
func (r *runner) warnUnread(errOut io.Writer, unread []app.ReadWarning) {
	if len(unread) == 0 {
		return
	}
	if errOut == nil {
		errOut = r.env.Stderr
	}
	if errOut == nil {
		return
	}
	for _, w := range unread {
		fmt.Fprintln(errOut, text.UnreadWarning(w))
	}
	fmt.Fprintln(errOut, text.UnreadNote)
}

// confirm asks a yes/no question on the terminal; anything but yes is no.
func (r *runner) confirm(out io.Writer, question string) bool {
	if r.ctx.Err() != nil {
		return false
	}
	fmt.Fprint(out, question+text.CLIMsgConfirmYN)
	line, err := readLineCancelable(r.ctx, r.in, r.env.Stdin)
	if r.ctx.Err() != nil || (err != nil && !errors.Is(err, io.EOF)) {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "s", "si", "sí", "y", "yes":
		return true
	}
	return false
}

// refuseInterrupted refuses a command that changes something while an
// operation is interrupted, before it prints any plan.
func (r *runner) refuseInterrupted(a *app.App) error {
	_, ok, err := a.Interrupted()
	if err != nil {
		return err
	}
	if ok {
		return failText(text.CLIMsgInterruptedRefuse)
	}
	return nil
}

func (r *runner) root() *cobra.Command {
	root := &cobra.Command{
		Use:           "skillhub",
		Short:         text.CLIRootShort,
		Long:          text.CLIRootLong,
		Version:       r.env.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fail(text.CLIMsgUnknownCommand, args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	if r.env.Stdin != nil {
		root.SetIn(r.env.Stdin)
	}
	if r.env.Stdout != nil {
		root.SetOut(r.env.Stdout)
	}
	if r.env.Stderr != nil {
		root.SetErr(r.env.Stderr)
	}
	root.PersistentFlags().BoolP("help", "h", false, text.CLIHelpFlagUsage)
	if root.Version != "" {
		root.Flags().BoolP("version", "v", false, text.CLIVersionFlagUsage)
		root.SetVersionTemplate(text.CLIVersionTemplate)
	}
	root.SetUsageTemplate(text.CLIUsageTemplate)
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return fail(text.CLIMsgBadFlag, translateFlagError(err), cmd.CommandPath())
	})
	root.SetHelpCommand(&cobra.Command{
		Use:   "help [comando]",
		Short: text.CLIHelpShort,
		RunE: func(cmd *cobra.Command, args []string) error {
			target, _, err := cmd.Root().Find(args)
			if err != nil || target == nil {
				return fail(text.CLIMsgUnknownCommand, strings.Join(args, " "))
			}
			return target.Help()
		},
	})
	root.AddGroup(
		&cobra.Group{ID: text.CLIGroupInspectionID, Title: text.CLIGroupInspectionTitle},
		&cobra.Group{ID: text.CLIGroupUpdatesID, Title: text.CLIGroupUpdatesTitle},
		&cobra.Group{ID: text.CLIGroupManagementID, Title: text.CLIGroupManagementTitle},
		&cobra.Group{ID: text.CLIGroupConfigID, Title: text.CLIGroupConfigTitle},
	)
	root.AddCommand(
		withGroup(text.CLIGroupInspectionID, r.scanCmd()),
		withGroup(text.CLIGroupInspectionID, r.historyCmd()),
		withGroup(text.CLIGroupInspectionID, r.doctorCmd()),
		withGroup(text.CLIGroupUpdatesID, r.checkCmd()),
		withGroup(text.CLIGroupUpdatesID, r.updatesCmd()),
		withGroup(text.CLIGroupUpdatesID, r.undoCmd()),
		withGroup(text.CLIGroupUpdatesID, r.recoverCmd()),
		withGroup(text.CLIGroupManagementID, r.skillsCmd()),
		withGroup(text.CLIGroupManagementID, r.projectCmd()),
		withGroup(text.CLIGroupManagementID, r.tuiCmd()),
		withGroup(text.CLIGroupConfigID, r.settingsCmd()),
		withGroup(text.CLIGroupConfigID, r.backgroundCmd()),
	)
	root.InitDefaultCompletionCmd()
	localizeCompletionCmd(root)
	forEach(root, func(c *cobra.Command) { c.DisableFlagsInUseLine = true })
	return root
}

func withGroup(id string, c *cobra.Command) *cobra.Command {
	c.GroupID = id
	return c
}

func localizeCompletionCmd(root *cobra.Command) {
	comp, _, err := root.Find([]string{"completion"})
	if err != nil || comp == nil || comp.Name() != "completion" {
		return
	}
	comp.Short = text.CLICompletionShort
	comp.Long = fmt.Sprintf(text.CLICompletionLong, root.Name())
	for _, sub := range comp.Commands() {
		sub.Short = fmt.Sprintf(text.CLICompletionShellDesc, sub.Name())
		sub.Long = fmt.Sprintf(text.CLICompletionShellDesc, sub.Name())
		if f := sub.Flags().Lookup("no-descriptions"); f != nil {
			f.Usage = text.CLICompletionNoDesc
		}
	}
}

// translateFlagError puts pflag's English error prefixes in Spanish.
func translateFlagError(err error) string {
	msg := err.Error()
	for _, p := range text.CLIFlagErrorPrefixes {
		if rest, ok := strings.CutPrefix(msg, p[0]); ok {
			return p[1] + rest
		}
	}
	return msg
}

func forEach(c *cobra.Command, fn func(*cobra.Command)) {
	fn(c)
	for _, sub := range c.Commands() {
		forEach(sub, fn)
	}
}

// group is a command that only holds subcommands.
func group(use, short string, subs ...*cobra.Command) *cobra.Command {
	c := &cobra.Command{
		Use:   use,
		Short: short,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fail(text.CLIMsgUnknownCommand, cmd.Name()+" "+args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	c.AddCommand(subs...)
	return c
}

// exactArgs and minArgs are cobra's validators with Spanish messages.
func exactArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != n {
			return fail(text.CLIMsgArgsExact, cmd.CommandPath(), n, len(args))
		}
		return nil
	}
}

func (r *runner) tuiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: text.CLITuiShort,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := r.ctx.Err(); err != nil {
				return err
			}
			r.ctrl.disarm()
			if code := r.env.TUI(cmp.Or(r.terminal, cmd.OutOrStdout()), cmd.ErrOrStderr()); code != exitOK {
				return silent(code)
			}
			return nil
		},
	}
}
