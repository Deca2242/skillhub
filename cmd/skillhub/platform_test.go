package main

import (
	"reflect"
	"testing"

	"github.com/Deca2242/skillhub/internal/adapters/launchd"
	"github.com/Deca2242/skillhub/internal/adapters/notify"
	"github.com/Deca2242/skillhub/internal/adapters/systemd"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func TestPlatformForChoosesByOperatingSystem(t *testing.T) {
	p := testsupport.NewHome(t).Paths()
	runner := fakes.NewProcessRunner()

	linux := platformFor("linux", p, runner, nil, 501)
	want := platform{background: systemd.New(p, runner, nil), backgroundDir: p.SystemdUserDir(), notifier: notify.New(runner)}
	if !reflect.DeepEqual(linux, want) {
		t.Errorf("linux = %#v, want %#v", linux, want)
	}
	mac := platformFor("darwin", p, runner, nil, 501)
	want = platform{background: launchd.New(p, runner, nil, 501), backgroundDir: p.LaunchAgentsDir(), notifier: notify.NewAppleScript(runner), refuseCloneWrites: true}
	if !reflect.DeepEqual(mac, want) {
		t.Errorf("darwin = %#v, want %#v", mac, want)
	}
}
