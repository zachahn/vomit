package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runMessageDisplay(t *testing.T, input string, args ...string) string {
	t.Helper()

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	dir := t.TempDir()
	in, err := os.CreateTemp(dir, "stdin-*")
	if err != nil {
		t.Fatalf("CreateTemp = %v", err)
	}
	if _, err := in.WriteString(input); err != nil {
		t.Fatalf("WriteString = %v", err)
	}
	in.Seek(0, 0)
	out, err := os.CreateTemp(dir, "stdout-*")
	if err != nil {
		t.Fatalf("CreateTemp = %v", err)
	}

	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, out
	err = cmdMessageDisplay(context.Background(), args)
	os.Stdin, os.Stdout = oldIn, oldOut
	in.Close()
	if err != nil {
		t.Fatalf("cmdMessageDisplay = %v", err)
	}

	body, err := os.ReadFile(out.Name())
	out.Close()
	if err != nil {
		t.Fatalf("ReadFile = %v", err)
	}
	return strings.TrimSpace(string(body))
}

func flush(messageID string, index int, final bool, delta string) string {
	body, err := json.Marshal(map[string]any{
		"session_id":      "s-1",
		"transcript_path": "/tmp/t.jsonl",
		"cwd":             "/tmp",
		"hook_event_name": "MessageDisplay",
		"turn_id":         "t-1",
		"message_id":      messageID,
		"index":           index,
		"final":           final,
		"delta":           delta,
	})
	if err != nil {
		panic(err)
	}
	return string(body)
}

func TestMessageDisplayHidesEveryFlushBeforeTheLast(t *testing.T) {
	buf := t.TempDir()
	got := runMessageDisplay(t, flush("m-1", 0, false, "a line\n"), "-dir", buf, "-keep")
	if !strings.Contains(got, `"displayContent":""`) {
		t.Errorf("output = %s, want an empty displayContent", got)
	}

	body, err := os.ReadFile(filepath.Join(buf, "m-1", "000000.txt"))
	if err != nil {
		t.Fatalf("ReadFile = %v", err)
	}
	if string(body) != "a line\n" {
		t.Errorf("buffered %q, want %q", body, "a line\n")
	}
}

func TestMessageDisplayShowsTheRawMessageWhenTheModelIsUnreachable(t *testing.T) {
	buf := t.TempDir()
	runMessageDisplay(t, flush("m-1", 0, false, "a line\n"), "-dir", buf, "-keep")
	got := runMessageDisplay(t, flush("m-1", 1, true, "the end"), "-dir", buf, "-keep")

	if !strings.Contains(got, "a line") || !strings.Contains(got, "the end") {
		t.Errorf("output = %s, want the buffered message", got)
	}
}

func TestMessageDisplayDropsTheBufferOnTheFinalFlush(t *testing.T) {
	buf := t.TempDir()
	runMessageDisplay(t, flush("m-1", 0, false, "a line\n"), "-dir", buf)
	runMessageDisplay(t, flush("m-1", 1, true, ""), "-dir", buf)

	if _, err := os.Stat(filepath.Join(buf, "m-1")); !os.IsNotExist(err) {
		t.Errorf("Stat = %v, want not-exist", err)
	}
}

func TestMessageDisplayKeepsTheBufferWhenAsked(t *testing.T) {
	buf := t.TempDir()
	runMessageDisplay(t, flush("m-1", 0, false, "a line\n"), "-dir", buf, "-keep")
	runMessageDisplay(t, flush("m-1", 1, true, "the end"), "-dir", buf, "-keep")

	entries, err := os.ReadDir(filepath.Join(buf, "m-1"))
	if err != nil {
		t.Fatalf("ReadDir = %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("buffered %d flushes, want 2", len(entries))
	}
}

func TestMessageDisplaySurvivesJunkOnStdin(t *testing.T) {
	got := runMessageDisplay(t, "not json at all", "-dir", t.TempDir())
	if got != "{}" {
		t.Errorf("output = %s, want {}", got)
	}
}

func TestMessageDisplayLogsEachFlush(t *testing.T) {
	buf := t.TempDir()
	log := filepath.Join(buf, "hook.log")
	runMessageDisplay(t, flush("m-1", 0, false, "a line\n"), "-dir", buf, "-log", log)

	body, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("ReadFile = %v", err)
	}
	if !strings.Contains(string(body), "final=false") {
		t.Errorf("log says %q", body)
	}
}
