package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/zachahn/vomit/internal/config"
)

func runScrub(t *testing.T, input string, args ...string) string {
	t.Helper()

	got, err := runScrubErr(t, input, args...)
	if err != nil {
		t.Fatalf("cmdScrub = %v", err)
	}
	return got
}

func runScrubErr(t *testing.T, input string, args ...string) (string, error) {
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
	runErr := cmdScrub(context.Background(), args)
	os.Stdin, os.Stdout = oldIn, oldOut
	in.Close()

	body, err := os.ReadFile(out.Name())
	out.Close()
	if err != nil {
		t.Fatalf("ReadFile = %v", err)
	}
	return strings.TrimSpace(string(body)), runErr
}

func runScrubIdleErr(t *testing.T, args ...string) (string, error) {
	t.Helper()

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("Open = %v", err)
	}
	defer in.Close()
	out, err := os.CreateTemp(t.TempDir(), "stdout-*")
	if err != nil {
		t.Fatalf("CreateTemp = %v", err)
	}

	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, out
	runErr := cmdScrub(context.Background(), args)
	os.Stdin, os.Stdout = oldIn, oldOut

	body, err := os.ReadFile(out.Name())
	out.Close()
	if err != nil {
		t.Fatalf("ReadFile = %v", err)
	}
	return strings.TrimSpace(string(body)), runErr
}

func runScrubIdle(t *testing.T, args ...string) string {
	t.Helper()

	got, err := runScrubIdleErr(t, args...)
	if err != nil {
		t.Fatalf("cmdScrub = %v", err)
	}
	return got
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

func TestScrubHidesEveryFlushBeforeTheLast(t *testing.T) {
	buf := t.TempDir()
	got := runScrub(t, flush("m-1", 0, false, "a line\n"), "-claude", "-dir", buf, "-keep")
	if !strings.Contains(got, `"displayContent":"*(vmt) buffering...*"`) {
		t.Errorf("output = %s, want the buffering notice", got)
	}

	got = runScrub(t, flush("m-1", 1, false, "another line\n"), "-claude", "-dir", buf, "-keep")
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

func TestScrubShowsTheRawMessageWhenTheModelIsUnreachable(t *testing.T) {
	buf := t.TempDir()
	runScrub(t, flush("m-1", 0, false, "a line\n"), "-claude", "-dir", buf, "-keep")
	got := runScrub(t, flush("m-1", 1, true, "the end"), "-claude", "-dir", buf, "-keep")

	if !strings.Contains(got, "a line") || !strings.Contains(got, "the end") {
		t.Errorf("output = %s, want the buffered message", got)
	}
}

func TestScrubDropsTheBufferOnTheFinalFlush(t *testing.T) {
	buf := t.TempDir()
	runScrub(t, flush("m-1", 0, false, "a line\n"), "-claude", "-dir", buf)
	runScrub(t, flush("m-1", 1, true, ""), "-claude", "-dir", buf)

	if _, err := os.Stat(filepath.Join(buf, "m-1")); !os.IsNotExist(err) {
		t.Errorf("Stat = %v, want not-exist", err)
	}
}

func TestScrubKeepsTheBufferWhenAsked(t *testing.T) {
	buf := t.TempDir()
	runScrub(t, flush("m-1", 0, false, "a line\n"), "-claude", "-dir", buf, "-keep")
	runScrub(t, flush("m-1", 1, true, "the end"), "-claude", "-dir", buf, "-keep")

	entries, err := os.ReadDir(filepath.Join(buf, "m-1"))
	if err != nil {
		t.Fatalf("ReadDir = %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("buffered %d flushes, want 2", len(entries))
	}
}

func TestScrubWithoutAFormatDoesNothing(t *testing.T) {
	buf := t.TempDir()
	got := runScrub(t, flush("m-1", 0, false, "a line\n"), "-dir", buf)

	if got != "" {
		t.Errorf("output = %s, want nothing", got)
	}

	entries, err := os.ReadDir(buf)
	if err != nil {
		t.Fatalf("ReadDir = %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("buffered %d messages, want 0", len(entries))
	}
}

func TestScrubPrintsTheHookSetupWhenNothingPipesIn(t *testing.T) {
	got := runScrubIdle(t, "-claude", "-dir", t.TempDir())

	self, err := os.Executable()
	if err != nil {
		t.Fatalf("Executable = %v", err)
	}
	if !strings.Contains(got, `"MessageDisplay"`) {
		t.Errorf("output = %s, want the hook event named", got)
	}
	if strings.Contains(got, `"hookSpecificOutput"`) {
		t.Errorf("output = %s, want no hook output", got)
	}

	start := strings.Index(got, "{")
	end := strings.LastIndex(got, "}")
	if start < 0 || end < start {
		t.Fatalf("output = %s, want a json snippet", got)
	}

	var snippet struct {
		MessageDisplay []struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"MessageDisplay"`
	}
	if err := json.Unmarshal([]byte(got[start:end+1]), &snippet); err != nil {
		t.Fatalf("the printed snippet is not valid json: %v\n%s", err, got)
	}
	if len(snippet.MessageDisplay) != 1 || len(snippet.MessageDisplay[0].Hooks) != 1 {
		t.Fatalf("output = %s, want one MessageDisplay hook", got)
	}
	if want := self + " scrub -claude"; snippet.MessageDisplay[0].Hooks[0].Command != want {
		t.Errorf("command = %q, want %q", snippet.MessageDisplay[0].Hooks[0].Command, want)
	}
}

func TestScrubSurvivesJunkOnStdin(t *testing.T) {
	got := runScrub(t, "not json at all", "-claude", "-dir", t.TempDir())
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

func TestScrubTranslatesAWholeMessage(t *testing.T) {
	hits := 0
	url := fakeModel(t, "plain english", &hits)
	buf := t.TempDir()

	runScrub(t, flush("m-1", 0, false, "a line\n"), "-claude", "-dir", buf, "-url", url, "-model", "m", "-ignore-len", "0")
	got := runScrub(t, flush("m-1", 1, true, "the end"), "-claude", "-dir", buf, "-url", url, "-model", "m", "-ignore-len", "0")

	if hits != 1 {
		t.Errorf("the model was called %d times, want 1", hits)
	}
	if !strings.Contains(got, `"displayContent":" *rewrote in `) {
		t.Errorf("output = %s, want the status line finished off", got)
	}
	if !strings.Contains(got, "seconds*\\n\\nplain english") {
		t.Errorf("output = %s, want the translation under the status line", got)
	}
	if strings.Contains(got, unmodifiedMarker) {
		t.Errorf("output = %s, want no %s on a translation", got, unmodifiedMarker)
	}
}

func TestScrubStatesTheStatusOnAOneFlushMessage(t *testing.T) {
	hits := 0
	url := fakeModel(t, "plain english", &hits)

	got := runScrub(t, flush("m-1", 0, true, "a whole line\n"), "-claude", "-dir", t.TempDir(), "-url", url, "-model", "m", "-ignore-len", "0")

	if !strings.Contains(got, `"displayContent":"*(vmt) buffering...* *rewrote in `) {
		t.Errorf("output = %s, want the whole status line", got)
	}
	if !strings.Contains(got, "seconds*\\n\\nplain english") {
		t.Errorf("output = %s, want the translation under the status line", got)
	}
}

func TestScrubStatesTheStatusAboveAnUnmodifiedMessage(t *testing.T) {
	buf := t.TempDir()
	got := runScrub(t, flush("m-1", 0, true, "a whole line\n"), "-claude", "-dir", buf, "-ignore-len", "0")

	want := `"displayContent":"*(vmt) buffering...* *unmodified: no server configured`
	if !strings.Contains(got, want) {
		t.Errorf("output = %s, want %s", got, want)
	}
	if !strings.Contains(got, `\n\na whole line"`) {
		t.Errorf("output = %s, want the raw message under the status line", got)
	}
}

func TestScrubQuietSaysNothingAboutARewrite(t *testing.T) {
	hits := 0
	url := fakeModel(t, "plain english", &hits)

	got := runScrub(t, flush("m-1", 0, true, "a whole line\n"), "-claude", "-quiet", "-dir", t.TempDir(), "-url", url, "-model", "m", "-ignore-len", "0")

	if !strings.Contains(got, `"displayContent":"plain english"`) {
		t.Errorf("output = %s, want the translation on its own", got)
	}
}

func TestScrubQuietHidesTheBufferingNotice(t *testing.T) {
	got := runScrub(t, flush("m-1", 0, false, "a line\n"), "-claude", "-quiet", "-dir", t.TempDir(), "-keep")

	if !strings.Contains(got, `"displayContent":""`) {
		t.Errorf("output = %s, want an empty displayContent", got)
	}
}

func TestScrubQuietStatesTheStatusAboveAnUnmodifiedMessage(t *testing.T) {
	got := runScrub(t, flush("m-1", 0, true, "a whole line\n"), "-claude", "-quiet", "-dir", t.TempDir(), "-ignore-len", "0")

	want := `"displayContent":"*(vmt) unmodified: no server configured`
	if !strings.Contains(got, want) {
		t.Errorf("output = %s, want %s", got, want)
	}
	if !strings.Contains(got, `\n\na whole line"`) {
		t.Errorf("output = %s, want the raw message under the status line", got)
	}
}

func TestScrubQuietNeedsClaude(t *testing.T) {
	_, err := runScrubIdleErr(t, "-blurb", "-quiet")

	if err == nil || !strings.Contains(err.Error(), "-quiet only works with -claude") {
		t.Errorf("cmdScrub = %v, want it to refuse -quiet", err)
	}
}

func TestScrubSkipsTheModelWhenAFlushIsMissing(t *testing.T) {
	shortGatherWait(t)
	hits := 0
	url := fakeModel(t, "plain english", &hits)
	buf := t.TempDir()

	runScrub(t, flush("m-1", 0, false, "I am going to delete the file"), "-claude", "-dir", buf, "-url", url, "-model", "m", "-ignore-len", "0")
	got := runScrub(t, flush("m-1", 2, true, "Done."), "-claude", "-dir", buf, "-url", url, "-model", "m", "-ignore-len", "0")

	if hits != 0 {
		t.Errorf("the model was called %d times, want 0", hits)
	}
	if !strings.Contains(got, "I am going to delete the file") || !strings.Contains(got, "Done.") {
		t.Errorf("output = %s, want the partial message", got)
	}
	if !strings.Contains(got, unmodifiedMarker+" part of the message never arrived") {
		t.Errorf("output = %s, want the missing flush as the reason", got)
	}
}

func TestScrubMarksTheRawMessageWhenTheModelIsUnreachable(t *testing.T) {
	buf := t.TempDir()
	runScrub(t, flush("m-1", 0, false, "a line\n"), "-claude", "-dir", buf, "-ignore-len", "0")
	got := runScrub(t, flush("m-1", 1, true, "the end"), "-claude", "-dir", buf, "-ignore-len", "0")

	if !strings.Contains(got, unmodifiedMarker) {
		t.Errorf("output = %s, want it marked %s", got, unmodifiedMarker)
	}
	if !strings.Contains(got, "no server configured") {
		t.Errorf("output = %s, want the missing endpoint as the reason", got)
	}
}

func TestScrubReasonIsOneShortLine(t *testing.T) {
	got := reason(errors.New("first line\n  second line " + strings.Repeat("x", reasonLimit)))

	if strings.Contains(got, "\n") {
		t.Errorf("reason = %q, want one line", got)
	}
	if !strings.HasPrefix(got, "first line second line ") {
		t.Errorf("reason = %q, want the whitespace collapsed", got)
	}
	if len(got) > reasonLimit+len("…") {
		t.Errorf("reason = %q, want it cut to %d bytes", got, reasonLimit)
	}
}

func slowModel(t *testing.T, lead time.Duration, said string, hang bool) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(lead):
		case <-r.Context().Done():
			return
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", said)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if hang {
			<-r.Context().Done()
			return
		}
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestScrubWaitsOutASlowFirstToken(t *testing.T) {
	url := slowModel(t, 150*time.Millisecond, "plain english", false)
	buf := t.TempDir()

	args := []string{"-claude", "-dir", buf, "-url", url, "-model", "m", "-ignore-len", "0", "-timeout", "5s", "-stall", "40ms"}
	runScrub(t, flush("m-1", 0, false, "a line\n"), args...)
	got := runScrub(t, flush("m-1", 1, true, "the end"), args...)

	if !strings.Contains(got, "plain english") {
		t.Errorf("output = %s, want the translation", got)
	}
}

func TestScrubGivesUpWhenTheModelPassesTheBudget(t *testing.T) {
	url := slowModel(t, 300*time.Millisecond, "plain english", false)
	buf := t.TempDir()

	args := []string{"-claude", "-dir", buf, "-url", url, "-model", "m", "-ignore-len", "0", "-timeout", "40ms", "-stall", "30ms"}
	runScrub(t, flush("m-1", 0, false, "a line\n"), args...)
	got := runScrub(t, flush("m-1", 1, true, "the end"), args...)

	if !strings.Contains(got, unmodifiedMarker+" the model took longer than 40ms") {
		t.Errorf("output = %s, want the budget as the reason", got)
	}
}

func TestScrubGivesUpWhenTheModelGoesQuiet(t *testing.T) {
	url := slowModel(t, 0, "plain english", true)
	buf := t.TempDir()

	args := []string{"-claude", "-dir", buf, "-url", url, "-model", "m", "-ignore-len", "0", "-timeout", "10s", "-stall", "60ms"}
	runScrub(t, flush("m-1", 0, false, "a line\n"), args...)
	got := runScrub(t, flush("m-1", 1, true, "the end"), args...)

	if !strings.Contains(got, unmodifiedMarker+" the model sent nothing for 60ms") {
		t.Errorf("output = %s, want the stall as the reason", got)
	}
}

func blurbModel(t *testing.T, said string, system, user *string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("Decode = %v", err)
		}
		for _, m := range body.Messages {
			switch {
			case m.Role == "system" && system != nil:
				*system = m.Content
			case m.Role == "user" && user != nil:
				*user = m.Content
			}
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", said)
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func draftFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "DRAFT.md")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("WriteFile = %v", err)
	}
	return path
}

func TestScrubBlurbRewritesTheDraftOnStdin(t *testing.T) {
	var system string
	url := blurbModel(t, "a clear description", &system, nil)

	got := runScrub(t, "## Summary\nI have implemented the thing.\n", "-blurb", "-url", url, "-model", "m", "-ignore-len", "0")

	if got != "a clear description" {
		t.Errorf("output = %q, want the rewrite", got)
	}
	if system != config.BlurbPrompt.Embedded {
		t.Errorf("system prompt = %q, want the blurb prompt", system)
	}
}

func TestScrubBlurbRewritesTheDraftInAFile(t *testing.T) {
	var user string
	url := blurbModel(t, "a clear description", nil, &user)
	path := draftFile(t, "## Summary\nI have implemented the thing.\n")

	got := runScrubIdle(t, "-blurb", "-url", url, "-model", "m", "-ignore-len", "0", path)

	if got != "a clear description" {
		t.Errorf("output = %q, want the rewrite", got)
	}
	if user != "## Summary\nI have implemented the thing.\n" {
		t.Errorf("draft sent = %q, want the file", user)
	}
}

func TestScrubBlurbReadsStdinOverTheFile(t *testing.T) {
	var user string
	url := blurbModel(t, "a clear description", nil, &user)
	path := draftFile(t, "the file draft\n")

	got := runScrub(t, "the piped draft\n", "-blurb", "-url", url, "-model", "m", "-ignore-len", "0", path)

	if got != "a clear description" {
		t.Errorf("output = %q, want the rewrite", got)
	}
	if user != "the piped draft\n" {
		t.Errorf("draft sent = %q, want the piped draft", user)
	}
}

func TestScrubBlurbReportsAnUnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.md")

	_, err := runScrubIdleErr(t, "-blurb", path)

	if err == nil || !strings.Contains(err.Error(), "missing.md") {
		t.Errorf("cmdScrub = %v, want it to name the file", err)
	}
}

func TestScrubBlurbTakesOneFileAtMost(t *testing.T) {
	_, err := runScrubIdleErr(t, "-blurb", "one.md", "two.md")

	if err == nil || !strings.Contains(err.Error(), "usage:") {
		t.Errorf("cmdScrub = %v, want the usage line", err)
	}
}

func TestScrubBlurbPrintsTheUsageWhenNoDraftArrives(t *testing.T) {
	got := runScrubIdle(t, "-blurb")

	if !strings.Contains(got, "vomit scrub -blurb DRAFT.md") {
		t.Errorf("output = %s, want the usage", got)
	}
}

func TestScrubBlurbRefusesAnEmptyDraft(t *testing.T) {
	_, err := runScrubErr(t, "  \n", "-blurb")

	if err == nil || !strings.Contains(err.Error(), "nothing on stdin") {
		t.Errorf("cmdScrub = %v, want it to say stdin was empty", err)
	}
}

func TestScrubBlurbRefusesAnEmptyFile(t *testing.T) {
	path := draftFile(t, "  \n")

	_, err := runScrubIdleErr(t, "-blurb", path)

	if err == nil || !strings.Contains(err.Error(), "nothing in "+path) {
		t.Errorf("cmdScrub = %v, want it to say the file was empty", err)
	}
}

func TestScrubRefusesBothFormats(t *testing.T) {
	_, err := runScrubErr(t, "", "-claude", "-blurb")

	if err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("cmdScrub = %v, want it to refuse both flags", err)
	}
}

func TestScrubBlurbRewritesTheDraftInPlace(t *testing.T) {
	var user string
	url := blurbModel(t, "a clear description", nil, &user)
	path := draftFile(t, "## Summary\nI have implemented the thing.\n")

	got := runScrubIdle(t, "-blurb", "-in-place", "-url", url, "-model", "m", "-ignore-len", "0", path)

	if got != "" {
		t.Errorf("output = %q, want nothing on stdout", got)
	}
	if user != "## Summary\nI have implemented the thing.\n" {
		t.Errorf("draft sent = %q, want the file", user)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile = %v", err)
	}
	if string(body) != "a clear description\n" {
		t.Errorf("file = %q, want the rewrite", body)
	}
}

func TestScrubBlurbInPlaceLeavesNoTempFileBehind(t *testing.T) {
	url := blurbModel(t, "a clear description", nil, nil)
	path := draftFile(t, "the draft\n")

	runScrubIdle(t, "-blurb", "-in-place", "-url", url, "-model", "m", "-ignore-len", "0", path)

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("ReadDir = %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Errorf("directory holds %v, want only the draft", entries)
	}
}

func TestScrubBlurbInPlaceKeepsTheDraftWhenTheModelFails(t *testing.T) {
	path := draftFile(t, "the draft\n")

	_, err := runScrubIdleErr(t, "-blurb", "-in-place", path)

	if err == nil {
		t.Fatalf("cmdScrub = nil, want the missing endpoint reported")
	}
	body, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("ReadFile = %v", readErr)
	}
	if string(body) != "the draft\n" {
		t.Errorf("file = %q, want the draft untouched", body)
	}
}

func TestScrubBlurbInPlaceKeepsTheFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows does not carry unix permission bits")
	}
	url := blurbModel(t, "a clear description", nil, nil)
	path := draftFile(t, "the draft\n")
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("Chmod = %v", err)
	}

	runScrubIdle(t, "-blurb", "-in-place", "-url", url, "-model", "m", "-ignore-len", "0", path)

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat = %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestScrubBlurbInPlaceNeedsAFile(t *testing.T) {
	_, err := runScrubIdleErr(t, "-blurb", "-in-place")

	if err == nil || !strings.Contains(err.Error(), "-in-place DRAFT") {
		t.Errorf("cmdScrub = %v, want the usage line", err)
	}
}

func TestScrubBlurbInPlaceRefusesADraftOnStdin(t *testing.T) {
	path := draftFile(t, "the file draft\n")

	_, err := runScrubErr(t, "the piped draft\n", "-blurb", "-in-place", path)

	if err == nil || !strings.Contains(err.Error(), "no draft on stdin") {
		t.Fatalf("cmdScrub = %v, want it to refuse the piped draft", err)
	}
	body, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("ReadFile = %v", readErr)
	}
	if string(body) != "the file draft\n" {
		t.Errorf("file = %q, want the draft untouched", body)
	}
}

func TestScrubInPlaceNeedsBlurb(t *testing.T) {
	_, err := runScrubIdleErr(t, "-claude", "-in-place")

	if err == nil || !strings.Contains(err.Error(), "-in-place only works with -blurb") {
		t.Errorf("cmdScrub = %v, want it to refuse -in-place", err)
	}
}

func TestScrubPrintsAShortMessageAsItIs(t *testing.T) {
	hits := 0
	url := fakeModel(t, "plain english", &hits)

	got := runScrub(t, flush("m-1", 0, true, "a whole line\n"), "-claude", "-dir", t.TempDir(), "-url", url, "-model", "m")

	if hits != 0 {
		t.Errorf("the model was called %d times, want 0", hits)
	}
	if !strings.Contains(got, unmodifiedMarker+" did not revise short message") {
		t.Errorf("output = %s, want the short message noted", got)
	}
	if !strings.Contains(got, `\n\na whole line"`) {
		t.Errorf("output = %s, want the raw message under the status line", got)
	}
}

func TestScrubIgnoreLenIsInclusive(t *testing.T) {
	hits := 0
	url := fakeModel(t, "plain english", &hits)
	raw := strings.Repeat("é", 12)

	got := runScrub(t, flush("m-1", 0, true, raw), "-claude", "-dir", t.TempDir(), "-url", url, "-model", "m", "-ignore-len", "12")

	if hits != 0 {
		t.Errorf("the model was called %d times, want 0", hits)
	}
	if !strings.Contains(got, unmodifiedMarker+" did not revise short message") {
		t.Errorf("output = %s, want a message exactly at the limit left alone", got)
	}
}

func TestScrubRewritesJustPastIgnoreLen(t *testing.T) {
	hits := 0
	url := fakeModel(t, "plain english", &hits)

	got := runScrub(t, flush("m-1", 0, true, "a whole line\n"), "-claude", "-dir", t.TempDir(), "-url", url, "-model", "m", "-ignore-len", "11")

	if hits != 1 {
		t.Errorf("the model was called %d times, want 1", hits)
	}
	if !strings.Contains(got, "plain english") {
		t.Errorf("output = %s, want the translation", got)
	}
}

func TestScrubEchoPrintsEachPartAsItArrives(t *testing.T) {
	got := runScrub(t, flush("m-1", 0, false, "a line\n"), "-claude", "-echo", "-dir", t.TempDir(), "-keep")

	if !strings.Contains(got, `"displayContent":"*(vmt) original message:*\n\na line\n"`) {
		t.Errorf("output = %s, want the delta echoed back under a header", got)
	}
}

func TestScrubEchoStillRewritesOnTheFinalDelta(t *testing.T) {
	hits := 0
	url := fakeModel(t, "plain english", &hits)

	got := runScrub(t, flush("m-1", 0, true, "a whole line\n"), "-claude", "-echo", "-dir", t.TempDir(), "-url", url, "-model", "m", "-ignore-len", "0")

	if !strings.Contains(got, "seconds*\\n\\nplain english") {
		t.Errorf("output = %s, want the translation under the status line", got)
	}
	if strings.Contains(got, bufferingNotice) {
		t.Errorf("output = %s, want no buffering notice", got)
	}
}

func TestScrubEchoKeepsTheFinalDelta(t *testing.T) {
	hits := 0
	url := fakeModel(t, "plain english", &hits)

	got := runScrub(t, flush("m-1", 0, true, "a whole line\n"), "-claude", "-echo", "-dir", t.TempDir(), "-url", url, "-model", "m", "-ignore-len", "0")

	if !strings.Contains(got, `"displayContent":"*(vmt) original message:*\n\na whole line\n\n*(vmt) rewrote in `) {
		t.Errorf("output = %s, want the original above a tagged status line", got)
	}
	if !strings.Contains(got, "plain english") {
		t.Errorf("output = %s, want the translation", got)
	}
}

func TestScrubEchoKeepsTheFinalDeltaWhenUnchanged(t *testing.T) {
	got := runScrub(t, flush("m-1", 0, true, "short\n"), "-claude", "-echo", "-dir", t.TempDir())

	if !strings.Contains(got, `"displayContent":"*(vmt) original message:*\n\nshort\n\n*(vmt) unmodified: did not revise short message*`) {
		t.Errorf("output = %s, want the final delta above the reason", got)
	}
}

func TestScrubEchoNeedsClaude(t *testing.T) {
	_, err := runScrubIdleErr(t, "-blurb", "-echo")

	if err == nil || !strings.Contains(err.Error(), "-echo only works with -claude") {
		t.Errorf("cmdScrub = %v, want it to refuse -echo", err)
	}
}
