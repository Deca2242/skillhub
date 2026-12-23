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
	// The AI summary (docs/design-v3.md section 8): the address without
	// credentials, the model and the name of the key variable, never a key.
	AIBaseURL string `json:"ai_base_url"`
	AIModel   string `json:"ai_model"`
	AIKeyEnv  string `json:"ai_key_env"`
}

func toSettingsShowJSON(s domain.Settings, ai app.AIConfig) settingsShowJSON {
	ignore := make([]string, len(s.Ignore))
	copy(ignore, s.Ignore)
	return settingsShowJSON{
		CheckInterval:        formatDuration(s.CheckInterval),
		CheckIntervalSeconds: int64(s.CheckInterval.Seconds()),
		Notifications:        s.Notifications,
		Ignore:               ignore,
		AIBaseURL:            text.WithoutCredentials(ai.BaseURL),
		AIModel:              ai.Model,
		AIKeyEnv:             ai.KeyEnv,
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
		Short: text.CLISettingsShowS,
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
			ai, err := a.AISettings()
			if err != nil {
				return err
			}
			if showJSON {
				return writeJSON(cmd.OutOrStdout(), toSettingsShowJSON(s, ai))
			}
			printSettings(cmd, s, ai)
			return nil
		},
	}
	show.Flags().BoolVar(&showJSON, "json", false, text.CLIFlagJSON)
	var dryRun bool
	set := &cobra.Command{
		Use:               "set <key> <value> [--dry-run]",
		Short:             text.CLISettingsSetS,
		Example:           text.CLISettingsSetExample,
		Args:              exactArgs(2),
		ValidArgsFunction: r.completeSettingArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			s, err := a.SetSettingContext(r.ctx, args[0], args[1], dryRun)
			switch {
			case errors.Is(err, app.ErrUnknownSetting):
				return fail(text.CLIMsgUnknownSetting, text.SafeLine(args[0]))
			case errors.Is(err, app.ErrInvalidSettingValue) && strings.HasPrefix(args[0], "ai_"):
				reason, _ := app.AIReason(err)
				return failText(text.AIInvalidSetting(args[0], args[1], reason))
			case errors.Is(err, domain.ErrIntervalTooShort):
				return failText(text.CLIMsgIntervalTooShort)
			case errors.Is(err, app.ErrInvalidSettingValue):
				return fail(text.CLIMsgInvalidSetting, args[0], text.SafeLine(args[1]))
			case err != nil:
				return err
			}
			ai, err := a.AISettings()
			if err != nil {
				return err
			}
			if dryRun {
				ai = withAISetting(ai, args[0], args[1])
			}
			printSettings(cmd, s, ai)
			if dryRun {
				fmt.Fprint(cmd.OutOrStdout(), text.CLIMsgDryRun)
			} else {
				fmt.Fprint(cmd.OutOrStdout(), text.CLIMsgSaved)
			}
			return nil
		},
	}
	set.Flags().BoolVar(&dryRun, "dry-run", false, text.CLIFlagDryRun)
	return group("settings", text.CLISettingsShort, show, set)
}

// withAISetting is ai with the setting key as "settings set" would save it;
// any other key leaves ai as it is.
func withAISetting(ai app.AIConfig, key, value string) app.AIConfig {
	value = strings.TrimSpace(value)
	switch key {
	case app.KeyAIBaseURL:
		ai.BaseURL = value
	case app.KeyAIModel:
		ai.Model = value
	case app.KeyAIKeyEnv:
		ai.KeyEnv = value
	}
	return ai
}

// printSettings prints the summary "settings show" and "settings set" share.
// Of the AI key it prints the name of its variable, never the key.
func printSettings(cmd *cobra.Command, s domain.Settings, ai app.AIConfig) {
	ignore := text.CLIMsgNone
	if len(s.Ignore) > 0 {
		items := make([]string, len(s.Ignore))
		for i, item := range s.Ignore {
			items[i] = text.SafeLine(item)
		}
		ignore = strings.Join(items, ", ")
	}
	fmt.Fprintf(cmd.OutOrStdout(), text.CLIFmtSettings, formatDuration(s.CheckInterval), yesNo(s.Notifications), ignore)
	fmt.Fprint(cmd.OutOrStdout(), text.SettingsAI(ai.BaseURL, ai.Model, ai.KeyEnv))
}

func (r *runner) backgroundCmd() *cobra.Command {
	var statusJSON bool
	status := &cobra.Command{
		Use:   "status [--json]",
		Short: text.CLIBgStatusShort,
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
			on := text.CLIMsgBgOff
			if st.Enabled {
				on = text.CLIMsgBgOn
			}
			fmt.Fprintf(out, text.CLIFmtBgStatus, on, yesNo(st.Installed), yesNo(st.Active))
			if !st.Enabled {
				fmt.Fprint(out, text.CLIMsgBgHowTo)
			}
			return nil
		},
	}
	status.Flags().BoolVar(&statusJSON, "json", false, text.CLIFlagJSON)
	var enableDry, disableDry bool
	enable := &cobra.Command{
		Use:   "enable [--dry-run]",
		Short: text.CLIBgEnableShort,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			if r.env.Executable == "" {
				return failText(text.CLIMsgNoExecutable)
			}
			out := cmd.OutOrStdout()
			if enableDry {
				fmt.Fprintf(out, text.CLIFmtBgEnablePlan, a.BackgroundDir(), r.env.Executable)
				fmt.Fprint(out, text.CLIMsgDryRun)
				return nil
			}
			if err := a.EnableBackground(r.ctx, r.env.Executable); err != nil {
				return err
			}
			fmt.Fprint(out, text.CLIMsgBgEnabled)
			return nil
		},
	}
	enable.Flags().BoolVar(&enableDry, "dry-run", false, text.CLIFlagDryRun)
	disable := &cobra.Command{
		Use:   "disable [--dry-run]",
		Short: text.CLIBgDisableShort,
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := r.facade(cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if disableDry {
				fmt.Fprint(out, text.CLIMsgBgDisablePl)
				fmt.Fprint(out, text.CLIMsgDryRun)
				return nil
			}
			if err := a.DisableBackground(r.ctx); err != nil {
				return err
			}
			fmt.Fprint(out, text.CLIMsgBgDisabled)
			return nil
		},
	}
	disable.Flags().BoolVar(&disableDry, "dry-run", false, text.CLIFlagDryRun)
	return group("background", text.CLIBackgroundShort, status, enable, disable)
}
