package cli

import (
	"bufio"
	"context"
	"strings"

	"github.com/spf13/cobra"
)

// NewRootForTest builds the root Cobra command for tests that inspect command
// wiring or redirect cmd.ErrOrStderr() directly.
func NewRootForTest(env Env) *cobra.Command {
	if env.Stdin == nil {
		env.Stdin = strings.NewReader("")
	}
	r := &runner{env: env, ctx: context.Background(), in: bufio.NewReader(env.Stdin)}
	return r.root()
}
