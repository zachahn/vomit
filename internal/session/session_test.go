package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseSkipsBookkeeping(t *testing.T) {
	for _, line := range []string{
		`{"type":"mode","mode":"normal"}`,
		`{"type":"ai-title","aiTitle":"whatever"}`,
		`{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"hi"}]}}`,
		`not json`,
		``,
	} {
		if _, ok := Parse([]byte(line)); ok {
			t.Errorf("Parse(%q) = ok, want skipped", line)
		}
	}
}

func TestPartsFromAssistant(t *testing.T) {
	line := `{"type":"assistant","message":{"role":"assistant","content":[
		{"type":"thinking","thinking":"hmm"},
		{"type":"text","text":"Looking now."},
		{"type":"tool_use","name":"Bash","input":{"command":"ls"}}]}}`

	e, ok := Parse([]byte(line))
	if !ok {
		t.Fatal("Parse failed")
	}
	parts := e.Parts()
	if len(parts) != 2 {
		t.Fatalf("got %d parts, want 2", len(parts))
	}
	if parts[0].Kind != "text" || parts[0].Body != "Looking now." {
		t.Errorf("part 0 = %+v", parts[0])
	}
	if parts[1].Kind != "tool" || parts[1].Name != "Bash" {
		t.Errorf("part 1 = %+v", parts[1])
	}
	if !strings.Contains(parts[1].Body, `"command":"ls"`) {
		t.Errorf("tool input = %q", parts[1].Body)
	}
}

func TestIsPrompt(t *testing.T) {
	prompt := `{"type":"user","message":{"role":"user","content":"do the thing"}}`
	result := `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`

	e, _ := Parse([]byte(prompt))
	if !e.IsPrompt() {
		t.Error("typed prompt should be a prompt")
	}
	e, _ = Parse([]byte(result))
	if e.IsPrompt() {
		t.Error("tool result should not be a prompt")
	}
}

func TestCollectorSplitsOnPrompt(t *testing.T) {
	lines := []string{
		`{"type":"user","message":{"role":"user","content":"first ask"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"working"}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"done"}]}}`,
		`{"type":"user","message":{"role":"user","content":"second ask"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"more"}]}}`,
	}

	var col Collector
	var turns []*Turn
	var said []string
	for _, l := range lines {
		e, ok := Parse([]byte(l))
		if !ok {
			t.Fatalf("Parse(%q) failed", l)
		}
		ev := col.Add(e)
		if ev.Turn != nil {
			turns = append(turns, ev.Turn)
		}
		if ev.Human != "" {
			said = append(said, ev.Human)
		}
	}
	if turn := col.Flush(); turn != nil {
		turns = append(turns, turn)
	}

	if len(said) != 2 || said[0] != "first ask" || said[1] != "second ask" {
		t.Errorf("human messages = %q, want both asks", said)
	}

	if len(turns) != 3 {
		t.Fatalf("got %d turns, want 3", len(turns))
	}
	if turns[0].Speech() != "working" {
		t.Errorf("turn 0 speech = %q", turns[0].Speech())
	}
	if turns[2].Speech() != "more" {
		t.Errorf("turn 2 = %+v", turns[2])
	}
}

func TestCollectorSplitsOnEachStatement(t *testing.T) {
	lines := []string{
		`{"type":"user","message":{"role":"user","content":"go"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Reading it now."}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"Read","input":{"file_path":"/x"}}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"nope","is_error":true}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"That file is missing."}]}}`,
	}

	var col Collector
	var turns []*Turn
	for _, l := range lines {
		e, ok := Parse([]byte(l))
		if !ok {
			t.Fatalf("Parse(%q) failed", l)
		}
		if ev := col.Add(e); ev.Turn != nil {
			turns = append(turns, ev.Turn)
		}
	}
	if last := col.Flush(); last != nil {
		turns = append(turns, last)
	}

	if len(turns) != 2 {
		t.Fatalf("got %d turns, want 2", len(turns))
	}
	if turns[0].Speech() != "Reading it now." || len(turns[0].Actions()) != 0 {
		t.Errorf("turn 0 = %q with %+v", turns[0].Speech(), turns[0].Actions())
	}
	if turns[1].Speech() != "That file is missing." {
		t.Errorf("turn 1 speech = %q", turns[1].Speech())
	}
	got := turns[1].Actions()
	if len(got) != 1 || got[0].Verb != "read" || !got[0].Failed {
		t.Errorf("turn 1 actions = %+v, want one failed read", got)
	}
}

func TestQueuedMessageWaitsUntilItArrives(t *testing.T) {
	lines := []string{
		`{"type":"queue-operation","operation":"enqueue","content":"stop and fix the test"}`,
		`{"type":"queue-operation","operation":"remove","content":"stop and fix the test"}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"ok"}]}}`,
		`{"type":"user","message":{"role":"user","content":"stop and fix the test"}}`,
	}

	var col Collector
	var order []string
	for _, l := range lines {
		e, ok := Parse([]byte(l))
		if !ok {
			continue
		}
		ev := col.Add(e)
		if ev.Turn != nil {
			order = append(order, "turn:"+ev.Turn.Speech())
		}
		if ev.Human != "" {
			order = append(order, "you:"+ev.Human)
		}
	}

	want := []string{"turn:ok", "you:stop and fix the test"}
	if len(order) != len(want) {
		t.Fatalf("events = %q, want %q", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Errorf("event %d = %q, want %q", i, order[i], want[i])
		}
	}
}

func TestHarnessNoticesAreNotEchoedAsYours(t *testing.T) {
	line := `{"type":"user","message":{"role":"user","content":"A session-scoped Stop hook is now active with condition: \"ship it\"."}}`
	e, _ := Parse([]byte(line))
	if parts := e.Parts(); len(parts) != 0 {
		t.Errorf("parts = %+v, want the notice dropped", parts)
	}
	if e.IsPrompt() {
		t.Error("a harness notice is not something the human typed")
	}
}

func TestQueueRecordsAreSkipped(t *testing.T) {
	if _, ok := Parse([]byte(`{"type":"queue-operation","operation":"enqueue","content":"x"}`)); ok {
		t.Error("an enqueue record should be skipped")
	}
	if _, ok := Parse([]byte(`{"type":"queue-operation","operation":"remove","content":"x"}`)); ok {
		t.Error("a remove record should be skipped")
	}
}

func TestPromptKeepsHumanTextWhole(t *testing.T) {
	line := `{"type":"user","message":{"role":"user","content":"line one\nline two<system-reminder>\nignore me\n</system-reminder>"}}`
	e, _ := Parse([]byte(line))
	parts := e.Parts()
	if len(parts) != 1 {
		t.Fatalf("got %d parts, want 1", len(parts))
	}
	if parts[0].Body != "line one\nline two" {
		t.Errorf("prompt = %q", parts[0].Body)
	}
}

func TestPromptKeepsLongTextUntruncated(t *testing.T) {
	long := strings.Repeat("word ", 1000)
	line := `{"type":"user","message":{"role":"user","content":"` + strings.TrimSpace(long) + `"}}`
	e, _ := Parse([]byte(line))
	parts := e.Parts()
	if len(parts) != 1 {
		t.Fatalf("got %d parts, want 1", len(parts))
	}
	if strings.Contains(parts[0].Body, "truncated") {
		t.Error("a typed prompt must not be truncated")
	}
	if len(parts[0].Body) != len(strings.TrimSpace(long)) {
		t.Errorf("prompt length = %d, want %d", len(parts[0].Body), len(strings.TrimSpace(long)))
	}
}

func TestPromptFoldsSlashCommand(t *testing.T) {
	line := `{"type":"user","message":{"role":"user","content":"<command-name>/goal</command-name><command-message>goal</command-message><command-args>ship the thing</command-args>"}}`
	e, _ := Parse([]byte(line))
	parts := e.Parts()
	if len(parts) != 1 || parts[0].Body != "/goal ship the thing" {
		t.Errorf("parts = %+v, want the typed slash command", parts)
	}
}

func TestRenderLabelsParts(t *testing.T) {
	turn := Turn{Parts: []Part{
		{Kind: "text", Body: "hmm"},
		{Kind: "tool", Name: "Read", Body: `{"file_path":"/x"}`},
		{Kind: "result", Body: "ERROR: nope"},
	}}
	want := "[text] hmm\n[tool: Read] {\"file_path\":\"/x\"}\n[result] ERROR: nope"
	if got := turn.Render(); got != want {
		t.Errorf("Render() =\n%s\nwant\n%s", got, want)
	}
}

func escapeForTest(path string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, path)
}

func TestProjectDirResolvesAgainstTheFilesystem(t *testing.T) {
	root := t.TempDir()
	for _, under := range []string{
		"Projects/spice-harvester",
		"Projects/Sites/spice.example.com",
		"Projects/Sietch Tabr",
	} {
		want := filepath.Join(root, under)
		if err := os.MkdirAll(want, 0o755); err != nil {
			t.Fatal(err)
		}
		name := escapeForTest(want)
		if got := unescapeProjectDir(name); got != want {
			t.Errorf("unescapeProjectDir(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestProjectDirPicksAPathThatExists(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"spice-harvester", "spice/harvester"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	got := unescapeProjectDir(escapeForTest(filepath.Join(root, "spice-harvester")))
	if _, err := os.Stat(got); err != nil {
		t.Errorf("unescapeProjectDir gave %q, which does not exist: %v", got, err)
	}
}

func TestProjectDirKeepsTheNameWhenNothingMatches(t *testing.T) {
	name := "-nowhere-such-path"
	if got := unescapeProjectDir(name); got != name {
		t.Errorf("unescapeProjectDir(%q) = %q, want the name back", name, got)
	}
}

func writeSessionForTest(t *testing.T, root, project, id string, modified time.Time) {
	t.Helper()
	dir := filepath.Join(root, "projects", project)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"summary\",\"summary\":\""+id+"\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
}

func TestLatestPicksTheNewestSession(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)

	now := time.Now()
	writeSessionForTest(t, root, "-tmp-old", "aaaaaaaa-old", now.Add(-2*time.Hour))
	writeSessionForTest(t, root, "-tmp-new", "bbbbbbbb-new", now.Add(-1*time.Minute))
	writeSessionForTest(t, root, "-tmp-mid", "cccccccc-mid", now.Add(-30*time.Minute))

	got, err := Latest()
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "bbbbbbbb-new" {
		t.Errorf("Latest() = %q, want %q", got.ID, "bbbbbbbb-new")
	}
}

func TestLatestSaysSoWhenThereAreNoSessions(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := Latest(); err == nil {
		t.Fatal("Latest() on an empty root returned no error")
	}
}
