package transcript

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAsListedEarlierWindow(t *testing.T) {
	old := windowBytes
	windowBytes = 700
	t.Cleanup(func() { windowBytes = old })
	var lines []string
	parent := ""
	for i := 0; i < 4; i++ {
		u, a := fmt.Sprintf("u%d", i), fmt.Sprintf("a%d", i)
		lines = append(lines,
			fmt.Sprintf(`{"type":"user","uuid":%q,"parentUuid":%q,"message":{"role":"user","content":"repeat"}}`, u, parent),
			fmt.Sprintf(`{"type":"assistant","uuid":%q,"parentUuid":%q,"message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`, a, u, strings.Repeat("padding", 150)))
		parent = a
		if i == 0 {
			lines = append(lines, `{"type":"system","subtype":"local_command","uuid":"cmd","parentUuid":"a0","content":"<command-name>/rename</command-name><command-args>sample</command-args>"}`)
			parent = "cmd"
		}
	}
	p := filepath.Join(t.TempDir(), "earlier.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewFile(p)
	if _, err := f.Refresh(); err != nil {
		t.Fatal(err)
	}
	base := f.base
	if base == 0 {
		t.Fatal("test did not open a tail window")
	}
	for _, args := range []struct {
		prompt     string
		occ, after int
	}{{"", 1, 0}, {"repeat", 0, 0}, {"repeat", 1, -1}} {
		if _, _, ok := f.AsListed(args.prompt, args.occ, args.after); ok || f.base != base {
			t.Fatal("invalid input loaded history")
		}
	}
	occ, after, ok := f.AsListed("repeat", 4, 4)
	if !ok || occ != 4 || after != 3 {
		t.Fatalf("earlier repeat: (%d,%d,%v), want (4,3,true)", occ, after, ok)
	}
	cold := NewFile(p)
	if _, err := cold.Refresh(); err != nil {
		t.Fatal(err)
	}
	prompt, occ, after, uuid, listed, found := cold.ResolveRewindItem("u0#0")
	if prompt != "repeat" || occ != 4 || after != 4 || uuid != "u0" || !listed || !found {
		t.Fatalf("earlier ID: %q %d %d %q %v %v", prompt, occ, after, uuid, listed, found)
	}
}

func TestResolveRewindItemPreservesTextBlocks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "image-text.jsonl")
	line := `{"type":"user","uuid":"mixed","parentUuid":null,"message":{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}},{"type":"text","text":"first line"},{"type":"text","text":"second line"}]}}` + "\n"
	if err := os.WriteFile(p, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewFile(p)
	if _, err := f.Refresh(); err != nil {
		t.Fatal(err)
	}
	prompt, occ, after, uuid, listed, found := f.ResolveRewindItem("mixed#0")
	if prompt != "first line\nsecond line" || occ != 1 || after != 0 || uuid != "mixed" || !listed || !found {
		t.Fatalf("mixed message: %q %d %d %q %v %v", prompt, occ, after, uuid, listed, found)
	}
}

// Where the app's prompt sits in Claude Code's /rewind list (#5397): a slash command written as system lines is one of
// the user's messages in the app and not in Claude's list; one written as a user line (older Claude Code) is in both.
func TestAsListedLeavesOutLocalCommands(t *testing.T) {
	lines := []string{
		`{"type":"user","uuid":"u1","parentUuid":null,"timestamp":"2026-11-06T09:00:00Z","message":{"role":"user","content":"again"}}`,
		`{"type":"assistant","uuid":"a1","parentUuid":"u1","timestamp":"2026-11-06T09:00:05Z","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"one"}]}}`,
		// An older Claude Code: the command and its output as user lines (Claude lists the command).
		`{"type":"user","uuid":"o1","parentUuid":"a1","timestamp":"2026-11-06T09:00:30Z","message":{"role":"user","content":"<command-name>/model</command-name>\n            <command-message>model</command-message>\n            <command-args></command-args>"},"version":"2.1.30"}`,
		`{"type":"user","uuid":"o2","parentUuid":"o1","timestamp":"2026-11-06T09:00:30Z","message":{"role":"user","content":"<local-command-stdout>Kept model as Model 5</local-command-stdout>"},"version":"2.1.30"}`,
		`{"type":"user","uuid":"u2","parentUuid":"o2","timestamp":"2026-11-06T09:01:00Z","message":{"role":"user","content":"again"}}`,
		`{"type":"assistant","uuid":"a2","parentUuid":"u2","timestamp":"2026-11-06T09:01:05Z","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"two"}]}}`,
		// Newer: /rename as system lines (not listed).
		`{"type":"system","subtype":"local_command","uuid":"c1","parentUuid":"a2","timestamp":"2026-11-06T09:02:00Z","content":"<command-name>/rename</command-name>\n            <command-message>rename</command-message>\n            <command-args>again</command-args>","level":"info","isMeta":false,"version":"2.1.309"}`,
		`{"type":"system","subtype":"local_command","uuid":"c2","parentUuid":"c1","timestamp":"2026-11-06T09:02:00Z","content":"<local-command-stdout>Session renamed to: again</local-command-stdout>","level":"info","isMeta":false,"commandRun":{"command":"rename","args":"again"},"version":"2.1.309"}`,
		`{"type":"user","uuid":"u3","parentUuid":"c2","timestamp":"2026-11-06T09:03:00Z","message":{"role":"user","content":"again"}}`,
	}
	p := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewFile(p)
	if _, err := f.Refresh(); err != nil {
		t.Fatal(err)
	}
	// The app: again, /model, again, /rename again, again.
	for _, c := range []struct {
		name               string
		prompt             string
		occurrence, after  int
		wantOcc, wantAfter int
		ok                 bool
	}{
		{"the last one", "again", 1, 0, 1, 0, true},
		{"before /rename", "again", 2, 2, 2, 1, true},
		{"the first", "again", 3, 4, 3, 3, true},
		{"/model is listed", "/model", 1, 3, 1, 2, true},
		{"/rename is not", "/rename again", 1, 1, 0, 0, false},
		{"a count off", "again", 2, 1, 0, 0, false},
		{"not there", "again", 4, 5, 0, 0, false},
	} {
		occ, after, ok := f.AsListed(c.prompt, c.occurrence, c.after)
		if ok != c.ok || occ != c.wantOcc || after != c.wantAfter {
			t.Errorf("%s: %d, %d, %v; want %d, %d, %v", c.name, occ, after, ok, c.wantOcc, c.wantAfter, c.ok)
		}
	}
}
