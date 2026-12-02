package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/Deca2242/skillhub/internal/doctor"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// ReadWarning is a directory or an entry the app could not read. What is under
// it was not seen, so nothing that depends on it being absent is decided
// (docs/design-v3.md, rule R6).
type ReadWarning struct {
	// Path is the directory or entry that could not be read.
	Path string
	// Vanished is true when it was listed and was gone when it was read.
	Vanished bool
	// Cause is why, in the words of the system ("permission denied"); empty
	// when it is not known.
	Cause string
}

func readWarnings(unread []ports.Unreadable) []ReadWarning {
	if len(unread) == 0 {
		return nil
	}
	out := make([]ReadWarning, len(unread))
	for i, u := range unread {
		out[i] = ReadWarning{Path: u.Path, Vanished: u.Vanished, Cause: cause(u.Err)}
	}
	return out
}

// Inventory is the skills the app read and what it could not read.
type Inventory struct {
	Skills []domain.Skill
	Unread []ReadWarning
}

// Inventory lists the skills as Skills does and reports what could not be
// read. A directory that could not be read leaves its skills out and the rest
// stay; it never fails the listing. It only reads.
func (a *App) Inventory(ctx context.Context) (Inventory, error) {
	res, err := a.scanPartial(ctx)
	if err != nil {
		return Inventory{}, err
	}
	skills, err := a.withUpdateState(res.Skills)
	if err != nil {
		return Inventory{}, err
	}
	return Inventory{Skills: skills, Unread: readWarnings(res.Unread)}, nil
}

// DoctorReport is Doctor's findings and what could not be read to find them.
type DoctorReport struct {
	Findings []Finding
	Unread   []ReadWarning
}

// DoctorReport is Doctor with the warnings of the observation. It only reads.
func (a *App) DoctorReport(ctx context.Context) (DoctorReport, error) {
	m, err := a.v2(ctx)
	if err != nil {
		return DoctorReport{}, err
	}
	g, err := m.observe()
	if err != nil {
		return DoctorReport{}, err
	}
	rep := DoctorReport{Unread: readWarnings(g.Unread)}
	for _, f := range doctor.Detect(g) {
		rep.Findings = append(rep.Findings, findingView(f))
	}
	project, _, warned, err := a.projectFindings(ctx)
	if err != nil {
		return DoctorReport{}, err
	}
	rep.Unread = append(rep.Unread, warned...)
	for _, f := range project {
		rep.Findings = append(rep.Findings, findingView(f))
	}
	return rep, nil
}

// scanPartial is inventory.ScanPartial over the app's ports and the ignore
// list of the settings.
func (a *App) scanPartial(ctx context.Context) (inventory.Result, error) {
	settings, err := a.d.Settings.Load()
	if err != nil {
		return inventory.Result{}, fmt.Errorf("load settings: %w", err)
	}
	res, err := inventory.ScanPartial(ctx, inventory.Deps{
		Paths: a.d.Paths, Agents: a.d.Agents, Dirs: a.d.Dirs, Files: a.d.Files,
		Lock: a.d.Lock, Git: a.d.Git, HashDir: a.d.HashDir,
	}, settings.Ignore)
	if err != nil {
		return inventory.Result{}, fmt.Errorf("scan the skills: %w", err)
	}
	return res, nil
}

// cause is the last part of err's message, which names the reason ("permission
// denied") without the path the message starts with.
func cause(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	return msg
}
