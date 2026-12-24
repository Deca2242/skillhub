package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// This file is the rule of Deps.RefuseCloneWrites: where git clones are not
// written yet (macOS, whose ACLs and attributes are unproven), no change to
// one is planned or run. Version 2 plans are checked here; the version 1 flow
// gets the same error through updates.Deps.CloneRefusal.

// ErrCloneUnsupported reports a change to a git clone where clones are only
// reviewed and shown.
var ErrCloneUnsupported = errors.New("git clones cannot be changed on this system yet")

// ErrCloneACLs reports a git clone that could be removed but for ACLs that
// cannot be read (macOS).
var ErrCloneACLs = errors.New("this system cannot read the ACLs of a git clone")

// cloneRefusal is what the version 1 flow refuses clones with; nil allows.
func (d Deps) cloneRefusal() error {
	if d.RefuseCloneWrites {
		return ErrCloneUnsupported
	}
	return nil
}

// refuseCloneRequest refuses, before planning, a request that names a clone:
// its planner would refuse some of them with another reason.
func (a *App) refuseCloneRequest(req Request) error {
	if !a.d.RefuseCloneWrites {
		return nil
	}
	var dir string
	switch req.Action {
	case ActionRemove:
		if strings.HasPrefix(req.Key, domain.GitID("")) {
			return fmt.Errorf("%w: %s", ErrCloneUnsupported, req.Key)
		}
		dir = a.d.Paths.StoreDir()
	case ActionDisable:
		dir = a.d.Paths.StoreDir()
	case ActionEnable:
		dir = a.d.Paths.ParkedDir()
	default:
		return nil
	}
	// Only a plain key names a folder; anything else is left to the planner.
	if req.Key == "" || req.Key != filepath.Base(req.Key) || strings.Contains(req.Key, ":") {
		return nil
	}
	return a.refuseInClone(filepath.Join(dir, req.Key))
}

// refuseInClone refuses a path that is a clone or lies inside one: it, or a
// folder above it and below the home, holds .git. The home itself does not
// count, or versioned dotfiles would freeze every skill. Looking at the disk
// also gets a volume that ignores case right, and sees a skills folder that is
// itself a clone.
func (a *App) refuseInClone(path string) error {
	for dir := path; dir != a.d.Paths.Home() && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		git, err := a.d.Files.Exists(filepath.Join(dir, ".git"))
		if err != nil {
			return fmt.Errorf("look for .git in %s: %w", dir, err)
		}
		if git {
			return fmt.Errorf("%w: %s is in the clone %s", ErrCloneUnsupported, path, dir)
		}
	}
	return nil
}

// refuseClonePlan refuses a plan that removes or restores a clone, or moves or
// removes a folder inside one.
func (a *App) refuseClonePlan(plan engine.Plan) error {
	if !a.d.RefuseCloneWrites {
		return nil
	}
	for _, s := range plan.Steps {
		var touched []string
		switch s.Kind {
		case engine.StepRemoveClone, engine.StepRestoreClone:
			return fmt.Errorf("%w: %s", ErrCloneUnsupported, s.Path)
		case engine.StepMove:
			touched = []string{s.Src, s.Dst}
		case engine.StepRemoveTree, engine.StepRestoreTree:
			touched = []string{s.Path}
		}
		for _, p := range touched {
			if err := a.refuseInClone(p); err != nil {
				return err
			}
		}
	}
	return nil
}
