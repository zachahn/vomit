package session

import (
	"strings"
	"testing"
)

func turnFrom(t *testing.T, lines ...string) *Turn {
	t.Helper()
	var col Collector
	var turn *Turn
	for _, l := range lines {
		e, ok := Parse([]byte(l))
		if !ok {
			t.Fatalf("Parse(%q) failed", l)
		}
		if ev := col.Add(e); ev.Turn != nil {
			turn = ev.Turn
		}
	}
	if last := col.Flush(); last != nil {
		turn = last
	}
	if turn == nil {
		t.Fatal("no turn collected")
	}
	return turn
}

func TestActionsComeFromTheToolCalls(t *testing.T) {
	turn := turnFrom(t, `{"type":"assistant","message":{"role":"assistant","content":[
		{"type":"tool_use","id":"a","name":"Edit","input":{"file_path":"/x/Makefile","old_string":"a","new_string":"b"}},
		{"type":"tool_use","id":"b","name":"Bash","input":{"command":"make install\nwhich vomit","description":"install"}},
		{"type":"tool_use","id":"c","name":"Grep","input":{"pattern":"func main"}},
		{"type":"tool_use","id":"d","name":"SomeNewTool","input":{"query":"whatever"}}]}}`)

	got := turn.Actions()
	want := []Action{
		{Verb: "edit", Target: "/x/Makefile"},
		{Verb: "run", Target: "make install\nwhich vomit"},
		{Verb: "grep", Target: "func main"},
		{Verb: "somenewtool", Target: "whatever"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d actions, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("action %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestActionsKeepTheWholeTarget(t *testing.T) {
	long := strings.Repeat("echo hello && ", 20) + "echo done"
	turn := turnFrom(t, `{"type":"assistant","message":{"role":"assistant","content":[
		{"type":"tool_use","id":"a","name":"Bash","input":{"command":"`+long+`"}},
		{"type":"tool_use","id":"b","name":"Grep","input":{"pattern":"`+long+`"}}]}}`)

	got := turn.Actions()
	for i := range got {
		if got[i].Target != long {
			t.Errorf("target %d = %q, want the whole thing", i, got[i].Target)
		}
	}
}

func TestActionsMarkFailures(t *testing.T) {
	turn := turnFrom(t,
		`{"type":"assistant","message":{"role":"assistant","content":[
			{"type":"tool_use","id":"a","name":"Bash","input":{"command":"go test ./..."}},
			{"type":"tool_use","id":"b","name":"Read","input":{"file_path":"/x/ok.go"}}]}}`,
		`{"type":"user","message":{"role":"user","content":[
			{"type":"tool_result","tool_use_id":"a","is_error":true,"content":"FAIL"},
			{"type":"tool_result","tool_use_id":"b","content":"package main"}]}}`)

	got := turn.Actions()
	if len(got) != 2 {
		t.Fatalf("got %d actions, want 2", len(got))
	}
	if !got[0].Failed {
		t.Error("the failing command should be marked failed")
	}
	if got[1].Failed {
		t.Error("the successful read should not be marked failed")
	}
}

func TestSpeechSkipsThinking(t *testing.T) {
	turn := turnFrom(t, `{"type":"assistant","message":{"role":"assistant","content":[
		{"type":"thinking","thinking":"maybe the path is wrong"},
		{"type":"text","text":"Switched. make install now runs go install."},
		{"type":"tool_use","id":"a","name":"Bash","input":{"command":"make install"}}]}}`)

	if got := turn.Speech(); got != "Switched. make install now runs go install." {
		t.Errorf("Speech() = %q", got)
	}
	if got := turn.Actions(); len(got) != 1 || got[0].Verb != "run" {
		t.Errorf("Actions() = %+v, want one run", got)
	}
}

func TestActionsShortenPathsAgainstCwd(t *testing.T) {
	turn := turnFrom(t, `{"type":"assistant","cwd":"/Users/paul/proj","message":{"role":"assistant","content":[
		{"type":"tool_use","id":"a","name":"Read","input":{"file_path":"/Users/paul/proj/internal/session/turn.go"}},
		{"type":"tool_use","id":"b","name":"Read","input":{"file_path":"/etc/hosts"}},
		{"type":"tool_use","id":"c","name":"Bash","input":{"command":"ls /Users/paul/proj"}}]}}`)

	got := turn.Actions()
	if got[0].Target != "internal/session/turn.go" {
		t.Errorf("path under cwd = %q", got[0].Target)
	}
	if got[1].Target != "/etc/hosts" {
		t.Errorf("path outside cwd = %q", got[1].Target)
	}
	if got[2].Target != "ls /Users/paul/proj" {
		t.Errorf("command = %q", got[2].Target)
	}
}

func TestActionsListEveryCall(t *testing.T) {
	turn := turnFrom(t, `{"type":"assistant","cwd":"/p","message":{"role":"assistant","content":[
		{"type":"tool_use","id":"a","name":"Edit","input":{"file_path":"/p/Makefile"}},
		{"type":"tool_use","id":"b","name":"Edit","input":{"file_path":"/p/Makefile"}},
		{"type":"tool_use","id":"c","name":"Edit","input":{"file_path":"/p/README.md"}},
		{"type":"tool_use","id":"d","name":"Edit","input":{"file_path":"/p/Makefile"}}]}}`)

	got := turn.Actions()
	want := []Action{
		{Verb: "edit", Target: "Makefile"},
		{Verb: "edit", Target: "Makefile"},
		{Verb: "edit", Target: "README.md"},
		{Verb: "edit", Target: "Makefile"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d actions, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("action %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestActionsAreEmptyWithoutTools(t *testing.T) {
	turn := turnFrom(t, `{"type":"assistant","message":{"role":"assistant","content":[
		{"type":"text","text":"Done."}]}}`)
	if got := turn.Actions(); len(got) != 0 {
		t.Errorf("Actions() = %+v, want none", got)
	}
}
