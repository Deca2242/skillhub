package launchd_test

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/launchd"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func TestMain(m *testing.M) { testsupport.Main(m) }

const (
	domainTarget  = "gui/501"
	serviceTarget = "gui/501/io.github.deca2242.skillhub.check"
)

func launchctl(args ...string) ports.Command { return ports.Command{Name: "launchctl", Args: args} }

var (
	printCmd   = launchctl("print", serviceTarget)
	bootoutCmd = launchctl("bootout", serviceTarget)
	loaded     = ports.Result{}
	notLoaded  = ports.Result{ExitCode: 113, Stderr: []byte("Could not find service")}
)

type env struct {
	home    *testsupport.Home
	runner  *fakes.ProcessRunner
	service *launchd.Service
	plist   string
}

func newEnv(t *testing.T) env {
	t.Helper()
	home := testsupport.NewHome(t)
	runner := fakes.NewProcessRunner()
	p := home.Paths()
	return env{
		home:    home,
		runner:  runner,
		service: launchd.New(p, runner, fs.NewFileOps(p.Guard()), 501),
		plist:   filepath.Join(p.LaunchAgentsDir(), "io.github.deca2242.skillhub.check.plist"),
	}
}

func (e env) bootstrapCmd() ports.Command { return launchctl("bootstrap", domainTarget, e.plist) }

func (e env) install(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(e.plist), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.plist, []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e env) assertCommands(t *testing.T, want ...ports.Command) {
	t.Helper()
	line := func(cmds []ports.Command) []string {
		out := []string{}
		for _, c := range cmds {
			out = append(out, c.Name+" "+strings.Join(c.Args, " "))
		}
		return out
	}
	if got, w := line(e.runner.Commands()), line(want); !slices.Equal(got, w) {
		t.Errorf("commands = %q, want %q", got, w)
	}
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// strings of every <string> element of the plist, in order.
func plistStrings(t *testing.T, data []byte) []string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(string(data)))
	var out []string
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("the plist is not well formed XML: %v\n%s", err, data)
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "string" {
			var s string
			if err := d.DecodeElement(&s, &se); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
	}
}

func TestEnableWritesThePlistAndBootstraps(t *testing.T) {
	e := newEnv(t)
	bin := e.home.WriteFileMode(".local/bin/skill <&\"'> hub", "x", 0o755)
	e.runner.Expect(printCmd, notLoaded, nil)
	e.runner.Expect(e.bootstrapCmd(), loaded, nil)

	if err := e.service.Enable(context.Background(), bin); err != nil {
		t.Fatalf("Enable() = %v", err)
	}
	data, err := os.ReadFile(e.plist)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"io.github.deca2242.skillhub.check", bin, "check", "--if-due", "--notify",
		"/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"}
	if got := plistStrings(t, data); !reflect.DeepEqual(got, want) {
		t.Errorf("strings = %q, want %q", got, want)
	}
	for _, s := range []string{"<key>RunAtLoad</key>\n\t<true/>", "<key>StartInterval</key>\n\t<integer>900</integer>",
		"<key>EnvironmentVariables</key>", "<key>PATH</key>"} {
		if !strings.Contains(string(data), s) {
			t.Errorf("plist lacks %q:\n%s", s, data)
		}
	}
	e.assertCommands(t, printCmd, e.bootstrapCmd())
}

func TestEnableReplacesALoadedService(t *testing.T) {
	e := newEnv(t)
	e.install(t)
	e.runner.Expect(printCmd, loaded, nil)
	e.runner.Expect(bootoutCmd, loaded, nil)
	e.runner.Expect(e.bootstrapCmd(), loaded, nil)

	if err := e.service.Enable(context.Background(), "/usr/local/bin/skillhub"); err != nil {
		t.Fatalf("Enable() = %v", err)
	}
	data, err := os.ReadFile(e.plist)
	if err != nil || !strings.Contains(string(data), "/usr/local/bin/skillhub") {
		t.Errorf("plist = %s, %v", data, err)
	}
	e.assertCommands(t, printCmd, bootoutCmd, e.bootstrapCmd())
}

func TestEnableReportsAFailingLaunchctl(t *testing.T) {
	e := newEnv(t)
	e.runner.Expect(printCmd, notLoaded, nil)
	e.runner.Expect(e.bootstrapCmd(), ports.Result{ExitCode: 5, Stderr: []byte("Bootstrap failed")}, nil)

	err := e.service.Enable(context.Background(), "/usr/local/bin/skillhub")
	if err == nil || !strings.Contains(err.Error(), "Bootstrap failed") {
		t.Fatalf("Enable() = %v, want the bootstrap failure", err)
	}
}

func TestEnableRefusesAPathTheplistCannotCarry(t *testing.T) {
	for name, bin := range map[string]string{
		"relative":    "bin/skillhub",
		"newline":     "/a\nb/skillhub",
		"control":     "/a\x01b/skillhub",
		"invalid utf": "/a\xffb/skillhub",
		"not xml":     "/a\ufffeb/skillhub",
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			if err := e.service.Enable(context.Background(), bin); err == nil {
				t.Fatal("Enable() = nil, want a refusal")
			}
			if exists(t, e.plist) {
				t.Error("a plist was written")
			}
			e.assertCommands(t)
		})
	}
}

func TestDisableWithoutPlistDoesNothing(t *testing.T) {
	e := newEnv(t)
	if err := e.service.Disable(context.Background()); err != nil {
		t.Fatalf("Disable() = %v", err)
	}
	e.assertCommands(t)
}

func TestDisableBootsOutAndRemovesThePlist(t *testing.T) {
	e := newEnv(t)
	e.install(t)
	e.runner.Expect(printCmd, loaded, nil)
	e.runner.Expect(bootoutCmd, loaded, nil)
	if err := e.service.Disable(context.Background()); err != nil {
		t.Fatalf("Disable() = %v", err)
	}
	if exists(t, e.plist) {
		t.Error("the plist stayed")
	}
	e.assertCommands(t, printCmd, bootoutCmd)
}

func TestDisableOfAnUnloadedServiceRemovesThePlist(t *testing.T) {
	e := newEnv(t)
	e.install(t)
	e.runner.Expect(printCmd, notLoaded, nil)
	if err := e.service.Disable(context.Background()); err != nil {
		t.Fatalf("Disable() = %v", err)
	}
	if exists(t, e.plist) {
		t.Error("the plist stayed")
	}
	e.assertCommands(t, printCmd)
}

func TestDisableKeepsThePlistWhenBootoutFails(t *testing.T) {
	e := newEnv(t)
	e.install(t)
	e.runner.Expect(printCmd, loaded, nil)
	e.runner.Expect(bootoutCmd, ports.Result{ExitCode: 5, Stderr: []byte("busy")}, nil)
	if err := e.service.Disable(context.Background()); err == nil {
		t.Fatal("Disable() = nil, want the bootout failure")
	}
	if !exists(t, e.plist) {
		t.Error("the plist was removed")
	}
}

func TestStatus(t *testing.T) {
	tests := []struct {
		name    string
		install bool
		print   *ports.Result
		want    ports.BackgroundStatus
		wantErr bool
	}{
		{name: "no plist"},
		{name: "loaded", install: true, print: &loaded, want: ports.BackgroundStatus{Installed: true, Enabled: true, Active: true}},
		{name: "not loaded", install: true, print: &notLoaded, want: ports.BackgroundStatus{Installed: true}},
		{name: "unknown answer", install: true, print: &ports.Result{ExitCode: 1}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			if tt.install {
				e.install(t)
			}
			if tt.print != nil {
				e.runner.Expect(printCmd, *tt.print, nil)
			}
			got, err := e.service.Status(context.Background())
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("Status() = %+v, %v; want %+v, error %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}
