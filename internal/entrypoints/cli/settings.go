package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

type settingsShowJSON struct {
	CheckInterval        string   `json:"check_interval"`
	CheckIntervalSeconds int64    `json:"check_interval_seconds"`
	Notifications        bool     `json:"notifications"`
	Ignore               []string `json:"ignore"`
}

func toSettingsShowJSON(s domain.Settings) settingsShowJSON {
	ignore := make([]string, len(s.Ignore))
	copy(ignore, s.Ignore)
	return settingsShowJSON{
		CheckInterval:        formatDuration(s.CheckInterval),
		CheckIntervalSeconds: int64(s.CheckInterval.Seconds()),
		Notifications:        s.Notifications,
		Ignore:               ignore,
	}
}

type backgroundStatusJSON struct {
	Installed bool `json:"installed"`
	Enabled   bool `json:"enabled"`
	Active    bool `json:"active"`
}

func (r *runner) settingsCmd() *cobra.Command {
	var showJSON bool
	show := &cobra.Command{
		Use:   "show [--json]",
		Short: settingsShowS,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			s, err := a.Settings()
			if err != nil {
				return err
			}
			if showJSON {
				return writeJSON(cmd.OutOrStdout(), toSettingsShowJSON(s))
			}
			printSettings(cmd, s)
			return nil
		},
	}
	show.Flags().BoolVar(&showJSON, "json", false, flagJSON)
	var dryRun bool
	set := &cobra.Command{
		Use:               "set <key> <value> [--dry-run]",
		Short:             settingsSetS,
		Example:           settingsSetExample,
		Args:              exactArgs(2),
		ValidArgsFunction: r.completeSettingArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			s, err := a.SetSetting(args[0], args[1], dryRun)
			switch {
			case errors.Is(err, app.ErrUnknownSetting):
				return fail(msgUnknownSetting, args[0])
			case errors.Is(err, domain.ErrIntervalTooShort):
				return fail(msgIntervalTooShort)
			case errors.Is(err, app.ErrInvalidSettingValue):
				return fail(msgInvalidSetting, args[0], args[1])
			case err != nil:
				return err
			}
			printSettings(cmd, s)
			if dryRun {
				fmt.Fprint(cmd.OutOrStdout(), msgDryRun)
			} else {
				fmt.Fprint(cmd.OutOrStdout(), msgSaved)
			}
			return nil
		},
	}
	set.Flags().BoolVar(&dryRun, "dry-run", false, flagDryRun)
	return group("settings", settingsShort, show, set)
}

func printSettings(cmd *cobra.Command, s domain.Settings) {
	ignore := msgNone
	if len(s.Ignore) > 0 {
		items := make([]string, len(s.Ignore))
		for i, item := range s.Ignore {
			items[i] = text.SafeLine(item)
		}
		ignore = strings.Join(items, ", ")
	}
	fmt.Fprintf(cmd.OutOrStdout(), fmtSettings, formatDuration(s.CheckInterval), yesNo(s.Notifications), ignore)
}

func (r *runner) backgroundCmd() *cobra.Command {
	var statusJSON bool
	status := &cobra.Command{
		Use:   "status [--json]",
		Short: bgStatusShort,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			st, err := a.BackgroundStatus(r.ctx)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if statusJSON {
				return writeJSON(out, backgroundStatusJSON{
					Installed: st.Installed,
					Enabled:   st.Enabled,
					Active:    st.Active,
				})
			}
			on := msgBgOff
			if st.Enabled {
				on = msgBgOn
			}
			fmt.Fprintf(out, fmtBgStatus, on, yesNo(st.Installed), yesNo(st.Active))
			if !st.Enabled {
				fmt.Fprint(out, msgBgHowTo)
			}
			return nil
		},
	}
	status.Flags().BoolVar(&statusJSON, "json", false, flagJSON)
	var enableDry, disableDry bool
	enable := &cobra.Command{
		Use:   "enable [--dry-run]",
		Short: bgEnableShort,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			if r.env.Executable == "" {
				return fail(msgNoExecutable)
			}
			out := cmd.OutOrStdout()
			if enableDry {
				fmt.Fprintf(out, fmtBgEnablePlan, a.Paths().SystemdUserDir(), r.env.Executable)
				fmt.Fprint(out, msgDryRun)
				return nil
			}
			if err := a.EnableBackground(r.ctx, r.env.Executable); err != nil {
				return err
			}
			fmt.Fprint(out, msgBgEnabled)
			return nil
		},
	}
	enable.Flags().BoolVar(&enableDry, "dry-run", false, flagDryRun)
	disable := &cobra.Command{
		Use:   "disable [--dry-run]",
		Short: bgDisableShort,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if disableDry {
				fmt.Fprint(out, msgBgDisablePl)
				fmt.Fprint(out, msgDryRun)
				return nil
			}
			if err := a.DisableBackground(r.ctx); err != nil {
				return err
			}
			fmt.Fprint(out, msgBgDisabled)
			return nil
		},
	}
	disable.Flags().BoolVar(&disableDry, "dry-run", false, flagDryRun)
	return group("background", backgroundShort, status, enable, disable)
}
