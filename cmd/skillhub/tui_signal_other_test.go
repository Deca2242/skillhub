//go:build !linux

package main

import (
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
)

// The pseudoterminal these children need is opened the Linux way.
func runTUIChild(t *testing.T, _ func() (*app.App, error)) int {
	t.Skip("needs a Linux pseudoterminal")
	return 0
}

func runHangupChild(t *testing.T, _ string, _ func() (*app.App, error)) int {
	t.Skip("needs a Linux pseudoterminal")
	return 0
}

func runOutputChild(t *testing.T, _, _ string, _ func() (*app.App, error)) int {
	t.Skip("needs a Linux pseudoterminal")
	return 0
}

func writeAftermath(*statefile.Store) {}
