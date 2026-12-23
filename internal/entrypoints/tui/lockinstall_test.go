package tui_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/tui"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

const lockRepo = "acme/skills"

// otherMachine is another machine's global lock, whose GitHub skills are
// published in acme/skills. It is written under the home, so that its "~/"
// path is the same in every run.
type otherMachine struct {
	t       *testing.T
	m       *machine
	names   []string
	entries map[string]map[string]any
}

func publishOther(m *machine, names ...string) *otherMachine {
	m.t.Helper()
	dir := filepath.Join(m.t.TempDir(), "src")
	for _, n := range names {
		writeTree(m.t, filepath.Join(dir, "skills", n), map[string]string{
			"SKILL.md": "---\nname: " + n + "\ndescription: " + n + "\n---\nUse " + n + ".\n",
		})
	}
	m.gh.AddRepo(lockRepo, "main")
	o := &otherMachine{t: m.t, m: m, names: names, entries: map[string]map[string]any{}}
	if len(names) > 0 {
		commit := m.gh.Commit(m.t, lockRepo, "main", dir)
		for _, n := range names {
			tree, err := treehash.Dir(filepath.Join(dir, "skills", n))
			if err != nil {
				m.t.Fatal(err)
			}
			o.entries[n] = map[string]any{
				"source": lockRepo, "sourceType": "github", "skillPath": "skills/" + n + "/SKILL.md",
				"skillFolderHash": tree.SHA, "commit": commit,
			}
		}
	}
	return o
}

func (o *otherMachine) add(name string, e map[string]any) {
	o.names = append(o.names, name)
	o.entries[name] = e
}

// write puts the lock at ~/copy/.skill-lock.json and returns that path.
func (o *otherMachine) write(version int) string {
	o.t.Helper()
	var parts []string
	for _, n := range o.names {
		k, _ := json.Marshal(n)
		v, err := json.Marshal(o.entries[n])
		if err != nil {
			o.t.Fatal(err)
		}
		parts = append(parts, string(k)+":"+string(v))
	}
	o.m.h.WriteFile("copy/.skill-lock.json", fmt.Sprintf(`{"version":%d,"skills":{%s}}`, version, strings.Join(parts, ",")))
	return "~/copy/.skill-lock.json"
}

func webEntry() map[string]any {
	return map[string]any{"source": "uizze.sh", "sourceType": "well-known", "sourceBaseUrl": "https://uizze.sh"}
}

// openSource opens the source field of Instalar.
func openSource(t *testing.T, mc *machine, width, height int) *tui.Model {
	t.Helper()
	m := openSized(t, mc.newApp(), width, height)
	pressRun(m, "3")
	pressRun(m, "enter")
	return m
}

// openLock types path in the source field and reads the lock.
func openLock(t *testing.T, mc *machine, path string, width, height int) *tui.Model {
	t.Helper()
	m := openSource(t, mc, width, height)
	typeText(m, path)
	pressRun(m, "enter")
	return m
}

func (m *machine) staged() bool { return m.exists(".agents/.skillhub/staging") }

func has(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("the screen lacks %q:\n%s", w, got)
		}
	}
}

// fits fails when a screen is taller than height or a line wider than width.
func fits(t *testing.T, got string, width, height int) {
	t.Helper()
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) > height {
		t.Errorf("the screen takes %d lines, want at most %d:\n%s", len(lines), height, got)
	}
	for _, l := range lines {
		if n := len([]rune(strings.TrimRight(l, " "))); n > width {
			t.Errorf("a line takes %d columns, want at most %d: %q", n, width, l)
		}
	}
}

func TestLockInstallThreeSkillsAndUndoWithZ(t *testing.T) {
	mc := newMachine(t)
	o := publishOther(mc, "lk01", "lk02", "lk03")
	o.add("pinned", map[string]any{"source": lockRepo, "sourceType": "github", "skillPath": "skills/lk01/SKILL.md", "ref": "v2"})
	o.add("web-one", webEntry())
	path := o.write(3)
	lock0, err := os.ReadFile(mc.p.SkillsLockFile())
	if err != nil {
		t.Fatal(err)
	}

	m := openLock(t, mc, path, 100, 40)
	got := screen(m)
	has(t, got, "~/copy/.skill-lock.json · 5 skills", "Marcadas: 3 (máximo 25", "Versión: actual",
		"[x] lk01", "github "+lockRepo, "se puede instalar", "[ ] pinned", "no instalable: fija el ref v2",
		"[ ] web-one", "web uizze.sh", "web: márcala si la quieres")

	// Only an installable row can be marked, and the other one says why.
	pressRun(m, "end")
	pressRun(m, "up")
	pressRun(m, " ")
	has(t, screen(m), "[ ] pinned", "! no instalable: fija el ref v2")
	pressRun(m, "home")
	pressRun(m, " ")
	has(t, screen(m), "[ ] lk01", "Marcadas: 2 ")
	pressRun(m, " ")
	has(t, screen(m), "[x] lk01", "Marcadas: 3 ")

	pressRun(m, "enter")
	got = screen(m)
	has(t, got, "Paso 2 de 4", "Revisión: 3 skills", "> lk01  igual que en la otra máquina",
		"Versión: commit ", "Riesgo: ", "Qué trae esta skill")
	if !mc.staged() {
		t.Fatal("the review has nothing staged")
	}
	if mc.exists(".agents/skills/lk01") {
		t.Fatal("preparing installed something")
	}

	// enter shows the whole content; pressing it again never approves.
	pressRun(m, "down")
	pressRun(m, "enter")
	has(t, screen(m), "Contenido de lk02", "Revisión de lk02", "+Use lk02.")
	pressRun(m, "enter")
	has(t, screen(m), "Revisión: 3 skills")

	pressRun(m, "i")
	has(t, screen(m), "Paso 3 de 4", "[x] Claude Code")
	pressRun(m, "enter")
	got = screen(m)
	has(t, got, "Paso 4 de 4", "¿Instalar 3 skills?", "Se instalan: lk01, lk02, lk03.", "[s] Sí")
	if mc.exists(".agents/skills/lk01") {
		t.Fatal("the plan installed something before it was confirmed")
	}

	pressRun(m, "s")
	has(t, screen(m), "Listo: instaladas 3 skills: lk01, lk02, lk03.", "z ")
	for _, n := range []string{"lk01", "lk02", "lk03"} {
		if !mc.exists(".agents/skills/"+n) || !mc.exists(".claude/skills/"+n) {
			t.Errorf("%s is not installed", n)
		}
	}
	if mc.staged() {
		t.Error("staging left behind")
	}

	// History says how many and which.
	pressRun(m, "h")
	has(t, screen(m), "Instalaste 3 skills: lk01, lk02 y lk03")
	pressRun(m, "esc")

	pressRun(m, "z")
	has(t, screen(m), "¿Deshacer", "3 skills: lk01, lk02, lk03")
	pressRun(m, "s")
	for _, n := range []string{"lk01", "lk02", "lk03"} {
		if mc.exists(".agents/skills/"+n) || mc.exists(".claude/skills/"+n) {
			t.Errorf("%s is still installed", n)
		}
	}
	after, err := os.ReadFile(mc.p.SkillsLockFile())
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(lock0) {
		t.Errorf("the lock is not back as it was:\n%s", after)
	}
}

func TestLockInstallSourceField(t *testing.T) {
	mc := newMachine(t)
	mc.deps = func(d *app.Deps) { d.ProjectDir = t.TempDir() }
	mc.publishTool()
	m := openSource(t, mc, 100, 40)
	// The wrapped help loses its line breaks before it is compared.
	flat := strings.Join(strings.Fields(strings.ReplaceAll(screen(m), "│", "")), " ")
	has(t, flat, "Origen (GitHub, sitio o lock):", "la ruta de su lock de npx skills, que empiece por /, ~/, ./ o ../.")

	for _, size := range [][2]int{{80, 24}, {100, 24}} {
		fits(t, screen(openSource(t, mc, size[0], size[1])), size[0], size[1])
	}

	// What is not a path stays what it was.
	for _, src := range []string{"acme/tools", "acme/tools@tidy", "https://github.com/acme/tools", "tidy search"} {
		m := openLock(t, mc, src, 100, 40)
		if got := screen(m); strings.Contains(got, "skill-lock") || strings.Contains(got, "lock no existe") || strings.Contains(got, "el archivo") {
			t.Errorf("%q was read as a lock:\n%s", src, got)
		}
	}
	// Each of the four starts is a path, and a missing file says so. The
	// relative ones are read from where the app runs.
	for _, src := range []string{"/nowhere/lock.json", "~/nowhere.json", "./nowhere.json", "../nowhere.json"} {
		m := openLock(t, mc, src, 100, 40)
		has(t, screen(m), "No existe el archivo "+src)
	}
}

func TestLockInstallRefusesAnotherLockVersion(t *testing.T) {
	mc := newMachine(t)
	path := publishOther(mc, "lk01").write(2)
	m := openLock(t, mc, path, 80, 24)
	has(t, screen(m), "lock no tiene la versión 3")
	if mc.staged() {
		t.Error("staging left behind")
	}
}

// startPreparing marks the list and presses enter without running what
// prepares.
func startPreparing(t *testing.T, mc *machine, path string) (*tui.Model, tea.Cmd) {
	t.Helper()
	m := openLock(t, mc, path, 80, 24)
	cmd := press(m, "enter")
	has(t, screen(m), "Preparando 2 skills...")
	return m, cmd
}

func TestLockInstallCancelWhilePreparing(t *testing.T) {
	mc := newMachine(t)
	path := publishOther(mc, "lk01", "lk02").write(3)
	before := mc.hash()
	m, cmd := startPreparing(t, mc, path)
	pressRun(m, "esc")
	has(t, screen(m), "Operación cancelada.", "[x] lk01")
	runSyncCmd(m, cmd)
	has(t, screen(m), "[x] lk02")
	if mc.staged() || mc.hash() != before {
		t.Error("canceling left something behind")
	}
}

// A preparation that had finished when the user canceled or left is discarded
// on disk when its result arrives.
func TestLockInstallLateResultIsDiscarded(t *testing.T) {
	for _, leave := range []string{"esc", "1"} {
		t.Run(leave, func(t *testing.T) {
			mc := newMachine(t)
			path := publishOther(mc, "lk01", "lk02").write(3)
			m, cmd := startPreparing(t, mc, path)
			msgs := undelivered(cmd)
			if !mc.staged() {
				t.Fatal("nothing was staged")
			}
			pressRun(m, leave)
			for _, msg := range msgs {
				next, c := m.Update(msg)
				*m = *next.(*tui.Model)
				runSyncCmd(m, c)
			}
			if mc.staged() {
				t.Error("the late batch stayed staged")
			}
			if got := screen(m); strings.Contains(got, "Revisión:") {
				t.Errorf("a late result changed the screen:\n%s", got)
			}
		})
	}
}

// undelivered runs a command and returns its messages without delivering them.
func undelivered(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case nil:
		return nil
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, undelivered(c)...)
		}
		return out
	default:
		if fmt.Sprintf("%T", msg) == "spinner.TickMsg" {
			return nil
		}
		return []tea.Msg{msg}
	}
}

// Leaving the app or the screens of a prepared batch leaves nothing staged.
func TestLockInstallLeavingDiscards(t *testing.T) {
	steps := map[string][]string{
		"back from the review":     {"enter", "esc"},
		"quit on the review":       {"enter", "ctrl+c"},
		"quit on the content":      {"enter", "enter", "ctrl+c"},
		"quit on the agents":       {"enter", "i", "ctrl+c"},
		"quit on the confirmation": {"enter", "i", "enter", "ctrl+c"},
		"confirmation declined":    {"enter", "i", "enter", "n"},
	}
	for name, keys := range steps {
		t.Run(name, func(t *testing.T) {
			mc := newMachine(t)
			path := publishOther(mc, "lk01", "lk02").write(3)
			m := openLock(t, mc, path, 80, 24)
			for _, k := range keys {
				if k == "ctrl+c" {
					m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
					continue
				}
				pressRun(m, k)
			}
			if mc.staged() {
				t.Error("staging left behind")
			}
			if mc.exists(".agents/skills/lk01") {
				t.Error("something was installed")
			}
			if last := keys[len(keys)-1]; last != "ctrl+c" {
				has(t, screen(m), "[x] lk01", "Marcadas: 2 ")
			}
		})
	}
}

// Quitting while the preparation runs or just ended leaves nothing staged.
func TestLockInstallQuitWithTheResultUndelivered(t *testing.T) {
	mc := newMachine(t)
	path := publishOther(mc, "lk01", "lk02").write(3)
	m, cmd := startPreparing(t, mc, path)
	undelivered(cmd)
	m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if mc.staged() {
		t.Error("staging left behind")
	}
}

func TestLockInstallPartialAndNothingPrepared(t *testing.T) {
	gone := func(name string) map[string]any {
		return map[string]any{"source": "acme/gone", "sourceType": "github", "skillPath": "skills/" + name + "/SKILL.md"}
	}
	t.Run("partial", func(t *testing.T) {
		mc := newMachine(t)
		o := publishOther(mc, "lk01")
		o.add("viejo", gone("viejo"))
		m := openLock(t, mc, o.write(3), 80, 24)
		pressRun(m, "enter")
		has(t, screen(m), "Revisión: 1 skill · 1 queda fuera", "quedó fuera:")
		pressRun(m, "down")
		has(t, screen(m), "> viejo")
		fits(t, screen(m), 80, 24)
		pressRun(m, "i")
		pressRun(m, "enter")
		has(t, screen(m), "¿Instalar 1 skill?")
		pressRun(m, "s")
		has(t, screen(m), "Listo: instaladas 1 skill: lk01.")
		if !mc.exists(".agents/skills/lk01") || mc.exists(".agents/skills/viejo") {
			t.Error("the wrong skills were installed")
		}
	})
	t.Run("nothing", func(t *testing.T) {
		mc := newMachine(t)
		o := publishOther(mc)
		o.add("viejo", gone("viejo"))
		o.entries["viejo"]["source"] = "acme/gone"
		m := openLock(t, mc, o.write(3), 80, 24)
		pressRun(m, "enter")
		has(t, screen(m), "quedó fuera:", "No se pudo preparar ninguna skill")
		pressRun(m, "i")
		has(t, screen(m), "Revisión: 0 skills")
		if mc.staged() {
			t.Error("staging left behind")
		}
		pressRun(m, "esc")
		has(t, screen(m), "[x] viejo")
	})
}

// A batch that cannot be applied goes back to the list with the reason.
func TestLockInstallFailedApplyReturnsToTheList(t *testing.T) {
	mc := newMachine(t)
	path := publishOther(mc, "lk01", "lk02").write(3)
	m := openLock(t, mc, path, 100, 40)
	for _, k := range []string{"enter", "i", "enter"} {
		pressRun(m, k)
	}
	// A folder of the user takes one of the names after the plan was shown.
	mc.h.WriteFile(".agents/skills/lk02/SKILL.md", "mine\n")
	pressRun(m, "s")
	got := screen(m)
	has(t, got, "Desde ~/copy/.skill-lock.json", "[x] lk01", "✗ ", "Ya existe una de esas skills", "lk02")
	if mc.exists(".agents/skills/lk01") || mc.staged() {
		t.Error("the batch was not discarded")
	}
}

func TestLockInstallRecordedVersion(t *testing.T) {
	mc := newMachine(t)
	o := publishOther(mc, "lk01", "lk02")
	delete(o.entries["lk02"], "commit")
	m := openLock(t, mc, o.write(3), 100, 40)
	pressRun(m, "v")
	has(t, screen(m), "Versión: registrada en el lock", "puede venir de un fork", "quedará fuera: el lock no registra su commit")
	pressRun(m, "enter")
	has(t, screen(m), "versión registrada", "Revisión: 1 skill · 1 queda fuera", "no registra el commit")
	if got := screen(m); strings.Contains(got, "--recorded") {
		t.Errorf("the TUI names a CLI flag:\n%s", got)
	}
}

func TestLockInstallTwoHundredRows(t *testing.T) {
	mc := newMachine(t)
	o := publishOther(mc)
	for i := range 200 {
		n := fmt.Sprintf("sk%03d", i)
		o.add(n, map[string]any{"source": lockRepo, "sourceType": "github", "skillPath": "skills/" + n + "/SKILL.md"})
	}
	m := openLock(t, mc, o.write(3), 80, 24)
	has(t, screen(m), "200 skills", "Marcadas: 25 (máximo 25", "se marcaron las primeras 25", "[x] sk000")
	fits(t, screen(m), 80, 24)
	pressRun(m, "end")
	got := screen(m)
	has(t, got, "> [ ] sk199", "–200 de 200")
	fits(t, got, 80, 24)
	pressRun(m, " ")
	has(t, screen(m), "Ya hay 25 marcadas", "> [ ] sk199")
	for range 3 {
		pressRun(m, "pgup")
		fits(t, screen(m), 80, 24)
	}
}

func TestLockInstallHostileText(t *testing.T) {
	mc := newMachine(t)
	o := publishOther(mc, "lk01")
	o.add("bad\x1b[2J\nname", map[string]any{"source": "x\x1b]0;t\x07/y", "sourceType": "github\x1b[31m", "skillPath": "a"})
	o.add("ref", map[string]any{"source": lockRepo, "sourceType": "github", "skillPath": "skills/lk01/SKILL.md", "ref": "v\x1b[2J\n2"})
	m := openLock(t, mc, o.write(3), 80, 24)
	for range 3 {
		view := m.View().Content
		for _, bad := range []string{"\x1b[2J", "\x1b]0;", "\x07"} {
			if strings.Contains(view, bad) {
				t.Fatalf("the screen holds %q", bad)
			}
		}
		fits(t, screen(m), 80, 24)
		pressRun(m, "down")
	}
}

// Every step fits 80x24, with 25 long names too.
func TestLockInstallFits80x24(t *testing.T) {
	mc := newMachine(t)
	var names []string
	for i := range 25 {
		names = append(names, fmt.Sprintf("a-rather-long-skill-name-%02d", i))
	}
	m := openLock(t, mc, publishOther(mc, names...).write(3), 80, 24)
	for _, k := range []string{"", "enter", "enter", "pgdown", "esc", "pgdown", "i", "enter", "v", "v", "s"} {
		if k != "" {
			pressRun(m, k)
		}
		t.Logf("after %q:\n%s", k, screen(m))
		fits(t, screen(m), 80, 24)
	}
	if !mc.exists(".agents/skills/" + names[24]) {
		t.Error("the batch was not installed")
	}
}

func TestLockInstallInEnglish(t *testing.T) {
	useEnglish(t)
	mc := newMachine(t)
	o := publishOther(mc, "lk01")
	o.add("web-one", webEntry())
	m := openSource(t, mc, 80, 24)
	has(t, screen(m), "Source (GitHub, website or lock):")
	fits(t, screen(m), 80, 24)
	typeText(m, o.write(3))
	pressRun(m, "enter")
	var all strings.Builder
	for _, k := range []string{"", "down", "enter", "enter", "esc", "i", "enter", "s", "h"} {
		if k != "" {
			pressRun(m, k)
		}
		fits(t, screen(m), 80, 24)
		all.WriteString(screen(m))
	}
	got := all.String()
	has(t, got, "Marked: 1 (at most 25", "website: mark it if you want it", "Review: 1 skill", "Content of lk01",
		"Choose the agents", "Install 1 skill?", "Done: installed 1 skill: lk01.", "You installed lk01")
	for _, spanish := range []string{"Marcadas", "Revisión", "Listo", "márcala"} {
		if strings.Contains(got, spanish) {
			t.Errorf("Spanish %q left in English", spanish)
		}
	}
}

// The list, the review and the confirmation at 80 and 100 columns.
func TestGoldenLockInstall(t *testing.T) {
	for _, width := range []int{80, 100} {
		mc := newMachine(t)
		o := publishOther(mc, "go-testing-pro", "tui-design", "zz-old")
		o.add("ui-taste", webEntry())
		o.add("deploy", map[string]any{"source": lockRepo, "sourceType": "github", "skillPath": "skills/tui-design/SKILL.md", "ref": "v2"})
		o.add("viejo", map[string]any{"source": "acme/gone", "sourceType": "github", "skillPath": "skills/viejo/SKILL.md"})
		o.entries["zz-old"]["skillFolderHash"] = strings.Repeat("0", 40)
		m := openLock(t, mc, o.write(3), width, 24)
		for _, step := range []struct {
			name string
			keys []string
		}{
			{"List", nil},
			{"Review", []string{"enter"}},
			{"Confirm", []string{"i", "enter"}},
		} {
			for _, k := range step.keys {
				pressRun(m, k)
			}
			got := screen(m)
			fits(t, got, width, 24)
			t.Run(fmt.Sprintf("%s%d", step.name, width), func(t *testing.T) {
				teatest.RequireEqualOutput(t, stable(mc, got))
			})
		}
	}
}
