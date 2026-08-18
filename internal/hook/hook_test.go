package hook

import (
	"strings"
	"testing"
)

const sample = `{
  "session_id": "s-1",
  "transcript_path": "/tmp/t.jsonl",
  "cwd": "/tmp",
  "permission_mode": "auto",
  "hook_event_name": "MessageDisplay",
  "turn_id": "t-1",
  "message_id": "m-1",
  "index": 2,
  "final": true,
  "delta": "the tail of it"
}`

func TestReadMessageDisplay(t *testing.T) {
	in, err := ReadMessageDisplay(strings.NewReader(sample))
	if err != nil {
		t.Fatalf("ReadMessageDisplay = %v", err)
	}
	if in.SessionID != "s-1" || in.TurnID != "t-1" || in.MessageID != "m-1" {
		t.Errorf("identifiers = %q %q %q", in.SessionID, in.TurnID, in.MessageID)
	}
	if in.Index != 2 || !in.Final {
		t.Errorf("index = %d, final = %t", in.Index, in.Final)
	}
	if in.Delta != "the tail of it" {
		t.Errorf("delta = %q", in.Delta)
	}
}

func TestReadRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"not json", "hello"},
		{"another event", `{"hook_event_name":"Stop","message_id":"m-1"}`},
		{"no message id", `{"hook_event_name":"MessageDisplay"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ReadMessageDisplay(strings.NewReader(c.in)); err == nil {
				t.Error("ReadMessageDisplay accepted it")
			}
		})
	}
}

func TestDisplayWritesHookOutput(t *testing.T) {
	var out strings.Builder
	if err := Display(&out, "plain english"); err != nil {
		t.Fatalf("Display = %v", err)
	}
	got := strings.TrimSpace(out.String())
	want := `{"hookSpecificOutput":{"hookEventName":"MessageDisplay","displayContent":"plain english"}}`
	if got != want {
		t.Errorf("Display wrote %s, want %s", got, want)
	}
}

func TestDisplayCanHideTheDelta(t *testing.T) {
	var out strings.Builder
	if err := Display(&out, ""); err != nil {
		t.Fatalf("Display = %v", err)
	}
	if !strings.Contains(out.String(), `"displayContent":""`) {
		t.Errorf("Display wrote %s, want an empty displayContent", out.String())
	}
}

func TestUnchangedOmitsHookSpecificOutput(t *testing.T) {
	var out strings.Builder
	if err := Unchanged(&out); err != nil {
		t.Fatalf("Unchanged = %v", err)
	}
	if got := strings.TrimSpace(out.String()); got != "{}" {
		t.Errorf("Unchanged wrote %s, want {}", got)
	}
}
