package text

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/app"
)

func assertMaxVisibleWidth(t *testing.T, lines []string, maxCols int, ignore ...string) {
	t.Helper()
	for i, line := range lines {
		skip := false
		for _, ig := range ignore {
			if line == ig {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		if w := ansi.StringWidth(line); w > maxCols {
			t.Errorf("line %d exceeds %d visible columns (%d): %q", i, maxCols, w, line)
		}
		if strings.ContainsAny(line, "\n\r") {
			t.Errorf("line %d contains raw newline or CR: %q", i, line)
		}
	}
}

func assertNoRawControls(t *testing.T, lines []string) {
	t.Helper()
	for i, line := range lines {
		for _, bad := range []string{"\x1b", "\r", "\n", "\t", "\u202e", "\u202d", "\u2066"} {
			if strings.Contains(line, bad) {
				t.Errorf("line %d contains raw hostile char %q: %q", i, bad, line)
			}
		}
	}
}

func TestCapabilityReviewLinesSpanish(t *testing.T) {
	UseLanguage(LangES)
	rc := app.ReviewCapabilities{
		CandidateID: "c1",
		Target:      "mi-skill",
		Skills: []app.SkillCapabilities{
			{
				ID: "lock:mi-skill",
				Comparison: app.CapabilityComparison{
					Changes: []app.CapabilityChange{
						{
							Capability: app.CapCommands,
							State:      app.CapabilityAppeared,
							New: []app.CapabilityItem{
								{
									Capability: app.CapCommands,
									Target:     "curl",
									Evidence:   []app.CapabilityEvidence{{Path: "SKILL.md", Line: 42}},
								},
							},
						},
						{
							Capability: app.CapNetwork,
							State:      app.CapabilityKept,
							Kept: []app.CapabilityItem{
								{Capability: app.CapNetwork, Target: "api.example.com"},
							},
							New: []app.CapabilityItem{
								{
									Capability: app.CapNetwork,
									Target:     "collect.example.com",
									Evidence:   []app.CapabilityEvidence{{Path: "SKILL.md", Line: 42}},
								},
							},
						},
						{
							Capability: app.CapExecutables,
							State:      app.CapabilityDisappeared,
							Removed: []app.CapabilityItem{
								{
									Capability: app.CapExecutables,
									Target:     "bin/old.sh",
									Evidence:   []app.CapabilityEvidence{{Path: "bin/old.sh", Line: 0}},
								},
							},
						},
						{
							Capability: app.CapScripts,
							State:      app.CapabilityChanged,
							Changed: []app.CapabilityItem{
								{
									Capability: app.CapScripts,
									Target:     "scripts/run.sh",
									Evidence:   []app.CapabilityEvidence{{Path: "scripts/run.sh", Line: 0}},
								},
							},
						},
						{
							// Kept with no new/removed/changed: must NOT be shown.
							Capability: app.CapTools,
							State:      app.CapabilityKept,
							Kept: []app.CapabilityItem{
								{Capability: app.CapTools, Target: "Bash"},
							},
						},
					},
					Mentions: []app.CapabilityItem{
						{Capability: app.CapCredentials, Target: "GITHUB_TOKEN", Mention: true},
						{Capability: app.CapNetwork, Target: "docs.example.com", Mention: true},
					},
					UnanalyzedAdded: []string{"logo.png"},
				},
			},
		},
	}

	lines := CapabilityReviewLines(rc)
	joined := strings.Join(lines, "\n")

	for _, want := range []string{
		"Qué cambia en el comportamiento: mi-skill",
		"APARECE",
		"Ejecuta comandos: curl",
		"SKILL.md:42",
		"SIGUE",
		"Usa la red. Destino nuevo:",
		"collect.example.com",
		"DESAPARECE",
		"Archivos ejecutables",
		"bin/old.sh",
		"CAMBIÓ",
		"scripts/run.sh",
		"SIN LEER",
		"1 archivo no se pudo analizar",
		"logo.png",
		"Menciona:",
		"GITHUB_TOKEN",
		"docs.example.com",
		"Sale de reglas sobre el texto; puede haber cosas que no detecte.",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "Herramientas permitidas") || strings.Contains(joined, "Bash") {
		t.Errorf("unchanged kept capability must not be shown:\n%s", joined)
	}
	assertMaxVisibleWidth(t, lines, 80, "Sin cambios detectados en las capacidades. Eso no significa que sea segura: lee el diff.")
	// Mentions must stay on a single line.
	mentionCount := 0
	for _, l := range lines {
		if strings.Contains(l, "Menciona:") {
			mentionCount++
		}
	}
	if mentionCount != 1 {
		t.Errorf("want 1 Menciona line, got %d:\n%s", mentionCount, joined)
	}
}

func TestCapabilityReviewLinesEnglish(t *testing.T) {
	useEnglish(t)
	rc := app.ReviewCapabilities{
		CandidateID:     "c1",
		Target:          "my-skill",
		LocallyModified: true,
		Skills: []app.SkillCapabilities{
			{
				ID: "lock:my-skill",
				Comparison: app.CapabilityComparison{
					Changes: []app.CapabilityChange{
						{
							Capability: app.CapNetwork,
							State:      app.CapabilityKept,
							Kept:       []app.CapabilityItem{{Capability: app.CapNetwork, Target: "a.example.com"}},
							Removed: []app.CapabilityItem{
								{
									Capability: app.CapNetwork,
									Target:     "old.example.com",
									Evidence:   []app.CapabilityEvidence{{Path: "SKILL.md", Line: 7}},
								},
							},
						},
					},
					UnanalyzedKept: []string{"blob.bin"},
				},
			},
		},
	}

	lines := CapabilityReviewLines(rc)
	joined := strings.Join(lines, "\n")

	for _, want := range []string{
		"What changes in behavior: my-skill",
		"Local edits:",
		"KEPT",
		"Uses network. Removed target:",
		"old.example.com",
		"SKILL.md:7",
		"UNREAD",
		"1 file could not be analyzed",
		"blob.bin",
		"Based on text rules; some things may go undetected.",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	assertMaxVisibleWidth(t, lines, 80, "Sin cambios detectados en las capacidades. Eso no significa que sea segura: lee el diff.")
}

func TestCapabilityReviewNoChangesExactPhrase(t *testing.T) {
	exactES := "Sin cambios detectados en las capacidades. Eso no significa que sea segura: lee el diff."
	exactEN := "No capability changes detected. That does not mean it is safe: read the diff."

	rc := app.ReviewCapabilities{
		Target: "calm",
		Skills: []app.SkillCapabilities{
			{
				ID: "lock:calm",
				Comparison: app.CapabilityComparison{
					Changes: []app.CapabilityChange{
						{
							Capability: app.CapNetwork,
							State:      app.CapabilityKept,
							Kept:       []app.CapabilityItem{{Capability: app.CapNetwork, Target: "ok.example.com"}},
						},
					},
				},
			},
		},
	}

	UseLanguage(LangES)
	esLines := CapabilityReviewLines(rc)
	if got := strings.Join(esLines, "\n"); !strings.Contains(got, exactES) {
		t.Errorf("ES missing exact phrase %q:\n%s", exactES, got)
	}
	assertMaxVisibleWidth(t, esLines, 80, exactES)

	useEnglish(t)
	enLines := CapabilityReviewLines(rc)
	if got := strings.Join(enLines, "\n"); !strings.Contains(got, exactEN) {
		t.Errorf("EN missing exact phrase %q:\n%s", exactEN, got)
	}
	assertMaxVisibleWidth(t, enLines, 80)
}

func TestCapabilityNewTargetsNeverHiddenAndBothShown(t *testing.T) {
	UseLanguage(LangES)
	// StateChanged with New AND Removed must show all three.
	// Also test a capability with empty Kept, non-empty New AND Removed (StateKept).
	rc := app.ReviewCapabilities{
		Target: "mixed",
		Skills: []app.SkillCapabilities{
			{
				ID: "lock:mixed",
				Comparison: app.CapabilityComparison{
					Changes: []app.CapabilityChange{
						{
							Capability: app.CapScripts,
							State:      app.CapabilityChanged,
							Changed:    []app.CapabilityItem{{Capability: app.CapScripts, Target: "scripts/a.sh", Evidence: []app.CapabilityEvidence{{Path: "scripts/a.sh"}}}},
							New:        []app.CapabilityItem{{Capability: app.CapScripts, Target: "scripts/new.sh", Evidence: []app.CapabilityEvidence{{Path: "scripts/new.sh"}}}},
							Removed:    []app.CapabilityItem{{Capability: app.CapScripts, Target: "scripts/old.sh", Evidence: []app.CapabilityEvidence{{Path: "scripts/old.sh"}}}},
						},
						{
							Capability: app.CapNetwork,
							State:      app.CapabilityKept,
							New:        []app.CapabilityItem{{Capability: app.CapNetwork, Target: "new.example.com", Evidence: []app.CapabilityEvidence{{Path: "SKILL.md", Line: 3}}}},
							Removed:    []app.CapabilityItem{{Capability: app.CapNetwork, Target: "gone.example.com", Evidence: []app.CapabilityEvidence{{Path: "SKILL.md", Line: 9}}}},
						},
					},
				},
			},
		},
	}

	lines := CapabilityReviewLines(rc)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{
		"scripts/a.sh",
		"scripts/new.sh",
		"scripts/old.sh",
		"new.example.com",
		"gone.example.com",
		"APARECE",
		"DESAPARECE",
		"CAMBIÓ",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	assertMaxVisibleWidth(t, lines, 80, "Sin cambios detectados en las capacidades. Eso no significa que sea segura: lee el diff.")
}

func TestCapabilityTruncationAndJSONHint(t *testing.T) {
	UseLanguage(LangES)
	var items []app.CapabilityItem
	for _, host := range []string{"a.com", "b.com", "c.com", "d.com", "e.com", "f.com", "g.com", "h.com"} {
		items = append(items, app.CapabilityItem{
			Capability: app.CapNetwork,
			Target:     host,
			Evidence:   []app.CapabilityEvidence{{Path: "SKILL.md", Line: 1}},
		})
	}
	rc := app.ReviewCapabilities{
		Target: "many",
		Skills: []app.SkillCapabilities{
			{
				ID: "lock:many",
				Comparison: app.CapabilityComparison{
					Changes: []app.CapabilityChange{
						{Capability: app.CapNetwork, State: app.CapabilityAppeared, New: items},
					},
				},
			},
		},
	}

	lines := CapabilityReviewLines(rc)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"a.com", "e.com", "3", "--json"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	for _, hidden := range []string{"f.com", "g.com", "h.com"} {
		if strings.Contains(joined, hidden) {
			t.Errorf("expected %q to be truncated:\n%s", hidden, joined)
		}
	}
	assertMaxVisibleWidth(t, lines, 80, "Sin cambios detectados en las capacidades. Eso no significa que sea segura: lee el diff.")
}

func TestCapabilityHostileTextAndWidthCap(t *testing.T) {
	UseLanguage(LangES)
	hostile := "evil\x1b[31m\r\n\t\u202e" + strings.Repeat("界", 40)
	rc := app.ReviewCapabilities{
		Target: "skill-" + hostile,
		Skills: []app.SkillCapabilities{
			{
				ID: "lock:skill",
				Comparison: app.CapabilityComparison{
					Changes: []app.CapabilityChange{
						{
							Capability: app.CapCommands,
							State:      app.CapabilityAppeared,
							New: []app.CapabilityItem{
								{
									Capability: app.CapCommands,
									Target:     hostile,
									Evidence:   []app.CapabilityEvidence{{Path: "dir/" + hostile + ".sh", Line: 12}},
								},
							},
						},
					},
					Mentions: []app.CapabilityItem{
						{Capability: app.CapCredentials, Target: "TOK_" + hostile, Mention: true},
					},
					UnanalyzedAdded: []string{"bin/" + hostile},
				},
			},
		},
	}

	lines := CapabilityReviewLines(rc)
	assertNoRawControls(t, lines)
	assertMaxVisibleWidth(t, lines, 80, "Sin cambios detectados en las capacidades. Eso no significa que sea segura: lee el diff.")

	errLines := CapabilitiesErrorLines("skill-"+hostile, errors.New("boom\x1b[2K\r\n\u202e"+strings.Repeat("x", 100)))
	assertNoRawControls(t, errLines)
	assertMaxVisibleWidth(t, errLines, 80)
	if strings.Contains(strings.Join(errLines, "\n"), "Sin cambios") {
		t.Errorf("error lines must never say no changes:\n%s", strings.Join(errLines, "\n"))
	}
}

func TestInstallCapabilityLines(t *testing.T) {
	profiles := []app.SkillProfile{
		{
			ID: "my-skill",
			Items: []app.CapabilityItem{
				{
					Capability: app.CapNetwork,
					Target:     "example.com",
					Evidence:   []app.CapabilityEvidence{{Path: "SKILL.md", Line: 5}},
				},
			},
			Mentions: []app.CapabilityItem{
				{Capability: app.CapCredentials, Target: "API_KEY", Mention: true},
			},
			Unanalyzed: []string{"icon.png"},
		},
	}

	UseLanguage(LangES)
	esLines := InstallCapabilityLines(profiles)
	es := strings.Join(esLines, "\n")
	for _, want := range []string{"Qué trae esta skill", "TRAE", "Usa la red: example.com", "SKILL.md:5", "Menciona:", "API_KEY", "SIN LEER", "icon.png", "Sale de reglas sobre el texto; puede haber cosas que no detecte."} {
		if !strings.Contains(es, want) {
			t.Errorf("ES missing %q:\n%s", want, es)
		}
	}
	assertMaxVisibleWidth(t, esLines, 80)

	useEnglish(t)
	enLines := InstallCapabilityLines(profiles)
	en := strings.Join(enLines, "\n")
	for _, want := range []string{"What this skill brings", "BRINGS", "Uses network: example.com", "Mentions:", "UNREAD", "icon.png"} {
		if !strings.Contains(en, want) {
			t.Errorf("EN missing %q:\n%s", want, en)
		}
	}
	assertMaxVisibleWidth(t, enLines, 80)
}

func TestCapabilityCloneOutsideChanges(t *testing.T) {
	UseLanguage(LangES)
	rc := app.ReviewCapabilities{
		Target: "git:my-clone",
		Skills: []app.SkillCapabilities{
			{ID: "git:my-clone/skills/a", Folder: "skills/a"},
		},
		Outside: &app.CapabilityComparison{
			Changes: []app.CapabilityChange{
				{
					Capability: app.CapExecutables,
					State:      app.CapabilityAppeared,
					New: []app.CapabilityItem{
						{Capability: app.CapExecutables, Target: "hooks/post.sh", Evidence: []app.CapabilityEvidence{{Path: "hooks/post.sh"}}},
					},
				},
			},
		},
	}
	lines := CapabilityReviewLines(rc)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"skills/a", "Fuera de las carpetas de skills", "hooks/post.sh", "APARECE"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q:\n%s", want, joined)
		}
	}
	assertMaxVisibleWidth(t, lines, 80, "Sin cambios detectados en las capacidades. Eso no significa que sea segura: lee el diff.")
}

func TestCapabilitySummaryLine(t *testing.T) {
	UseLanguage(LangES)
	rc := app.ReviewCapabilities{
		Target: "lock:alpha",
		Skills: []app.SkillCapabilities{
			{
				ID: "lock:alpha",
				Comparison: app.CapabilityComparison{
					Changes: []app.CapabilityChange{
						{
							Capability: app.CapCommands,
							State:      app.CapabilityAppeared,
							New:        []app.CapabilityItem{{Capability: app.CapCommands, Target: "curl"}},
						},
					},
				},
			},
		},
	}
	line := CapabilitySummaryLine(rc)
	if !strings.Contains(line, "lock:alpha") || !strings.Contains(line, "APARECE") || !strings.Contains(line, "curl") {
		t.Errorf("unexpected summary line: %q", line)
	}
	assertMaxVisibleWidth(t, []string{line}, 80)

	errLine := CapabilitySummaryErrorLine("lock:alpha", errors.New("disk error"))
	if !strings.Contains(errLine, "no se pudo analizar") || strings.Contains(errLine, "sin cambios") {
		t.Errorf("unexpected summary error line: %q", errLine)
	}
	assertMaxVisibleWidth(t, []string{errLine}, 80)
}
