package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func fakeModel(t *testing.T, said string, hits *int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", said)
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func shortGatherWait(t *testing.T) {
	t.Helper()
	old := gatherWait
	gatherWait = 20 * time.Millisecond
	t.Cleanup(func() { gatherWait = old })
}

func TestMessageDisplayTranslatesAWholeMessage(t *testing.T) {
	hits := 0
	url := fakeModel(t, "plain english", &hits)
	buf := t.TempDir()

	runMessageDisplay(t, flush("m-1", 0, false, "a line\n"), "-dir", buf, "-url", url, "-model", "m")
	got := runMessageDisplay(t, flush("m-1", 1, true, "the end"), "-dir", buf, "-url", url, "-model", "m")

	if hits != 1 {
		t.Errorf("the model was called %d times, want 1", hits)
	}
	if !strings.Contains(got, "plain english") {
		t.Errorf("output = %s, want the translation", got)
	}
	if strings.Contains(got, unmodifiedMarker) {
		t.Errorf("output = %s, want no %s on a translation", got, unmodifiedMarker)
	}
}

func TestMessageDisplaySkipsTheModelWhenAFlushIsMissing(t *testing.T) {
	shortGatherWait(t)
	hits := 0
	url := fakeModel(t, "plain english", &hits)
	buf := t.TempDir()

	runMessageDisplay(t, flush("m-1", 0, false, "I am going to delete the file"), "-dir", buf, "-url", url, "-model", "m")
	got := runMessageDisplay(t, flush("m-1", 2, true, "Done."), "-dir", buf, "-url", url, "-model", "m")

	if hits != 0 {
		t.Errorf("the model was called %d times, want 0", hits)
	}
	if !strings.Contains(got, "I am going to delete the file") || !strings.Contains(got, "Done.") {
		t.Errorf("output = %s, want the partial message", got)
	}
	if !strings.Contains(got, unmodifiedMarker) {
		t.Errorf("output = %s, want it marked %s", got, unmodifiedMarker)
	}
}

func TestMessageDisplayMarksTheRawMessageWhenTheModelIsUnreachable(t *testing.T) {
	buf := t.TempDir()
	runMessageDisplay(t, flush("m-1", 0, false, "a line\n"), "-dir", buf)
	got := runMessageDisplay(t, flush("m-1", 1, true, "the end"), "-dir", buf)

	if !strings.Contains(got, unmodifiedMarker) {
		t.Errorf("output = %s, want it marked %s", got, unmodifiedMarker)
	}
}

func TestMessageDisplayKeepsTheBufferWhenTheFinalFlushCannotBeWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	shortGatherWait(t)
	hits := 0
	url := fakeModel(t, "plain english", &hits)
	buf := t.TempDir()

	runMessageDisplay(t, flush("m-1", 0, false, "a line\n"), "-dir", buf, "-url", url, "-model", "m")
	msg := filepath.Join(buf, "m-1")
	if err := os.Chmod(msg, 0o500); err != nil {
		t.Fatalf("Chmod = %v", err)
	}
	t.Cleanup(func() { os.Chmod(msg, 0o700) })

	got := runMessageDisplay(t, flush("m-1", 1, true, "the end"), "-dir", buf, "-url", url, "-model", "m")

	if hits != 0 {
		t.Errorf("the model was called %d times, want 0", hits)
	}
	if !strings.Contains(got, "a line") || !strings.Contains(got, "the end") {
		t.Errorf("output = %s, want the whole message", got)
	}
	if !strings.Contains(got, unmodifiedMarker) {
		t.Errorf("output = %s, want it marked %s", got, unmodifiedMarker)
	}
}

func TestMessageDisplayFallsBackToTheLastFlushWhenTheBufferCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads an unreadable directory")
	}
	shortGatherWait(t)
	buf := t.TempDir()

	runMessageDisplay(t, flush("m-1", 0, false, "a line\n"), "-dir", buf, "-keep")
	msg := filepath.Join(buf, "m-1")
	if err := os.Chmod(msg, 0o300); err != nil {
		t.Fatalf("Chmod = %v", err)
	}
	t.Cleanup(func() { os.Chmod(msg, 0o700) })

	got := runMessageDisplay(t, flush("m-1", 1, true, "the end"), "-dir", buf, "-keep")

	if !strings.Contains(got, "the end") {
		t.Errorf("output = %s, want the last flush", got)
	}
	if !strings.Contains(got, unmodifiedMarker) {
		t.Errorf("output = %s, want it marked %s", got, unmodifiedMarker)
	}
}
