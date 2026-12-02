package statefile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/testsupport"
)

// The first-time notice of the AI summary (docs/design-v3.md section 8) is
// remembered per address, in skillhub's own state: never in a project.

func TestTheAINoticeIsRememberedPerAddress(t *testing.T) {
	h := testsupport.NewHome(t)
	p := h.Paths()
	s := New(p)
	const url = "https://api.example.test/v1"
	if ok, err := s.AINoticeAccepted(url); err != nil || ok {
		t.Fatalf("before accepting: %v, %v; want false, nil", ok, err)
	}
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := s.AcceptAINotice(url, at); err != nil {
		t.Fatalf("AcceptAINotice = %v", err)
	}
	if ok, err := s.AINoticeAccepted(url); err != nil || !ok {
		t.Errorf("after accepting: %v, %v; want true", ok, err)
	}
	if ok, _ := s.AINoticeAccepted("http://127.0.0.1:11434/v1"); ok {
		t.Error("accepting one address accepted another; the notice names the address")
	}
	file := filepath.Join(p.StateDir(), AINoticeFileName)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("the notice is not in the state directory: %v", err)
	}
	want := "{\n  \"version\": 1,\n  \"accepted\": {\n    \"https://api.example.test/v1\": \"2026-12-02T10:00:00Z\"\n  }\n}\n"
	if string(data) != want {
		t.Errorf("%s =\n%s\nwant\n%s", AINoticeFileName, data, want)
	}
}

func TestACorruptNoticeFileIsNotAnAcceptance(t *testing.T) {
	h := testsupport.NewHome(t)
	p := h.Paths()
	s := New(p)
	file := filepath.Join(p.StateDir(), AINoticeFileName)
	for name, content := range map[string]string{"corrupt": "{", "version": `{"version": 9, "accepted": {"x": "y"}}`} {
		t.Run(name, func(t *testing.T) {
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if ok, err := s.AINoticeAccepted("x"); ok || err == nil {
				t.Errorf("AINoticeAccepted = %v, %v; want false and an error", ok, err)
			}
			if err := s.AcceptAINotice("x", time.Now()); err == nil {
				t.Error("AcceptAINotice replaced a file it cannot read")
			}
			if data, _ := os.ReadFile(file); string(data) != content {
				t.Errorf("the file changed: %s", data)
			}
		})
	}
}
