package hook

import (
	"encoding/json"
	"fmt"
	"io"
)

const MessageDisplayEvent = "MessageDisplay"

type MessageDisplay struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Cwd            string `json:"cwd"`
	PromptID       string `json:"prompt_id"`
	PermissionMode string `json:"permission_mode"`
	AgentID        string `json:"agent_id"`
	EventName      string `json:"hook_event_name"`
	TurnID         string `json:"turn_id"`
	MessageID      string `json:"message_id"`
	Index          int    `json:"index"`
	Final          bool   `json:"final"`
	Delta          string `json:"delta"`
}

func ReadMessageDisplay(r io.Reader) (MessageDisplay, error) {
	var in MessageDisplay
	body, err := io.ReadAll(r)
	if err != nil {
		return in, err
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return in, fmt.Errorf("stdin is not hook json: %w", err)
	}
	if in.EventName != "" && in.EventName != MessageDisplayEvent {
		return in, fmt.Errorf("hook event is %s, not %s", in.EventName, MessageDisplayEvent)
	}
	if in.MessageID == "" {
		return in, fmt.Errorf("hook json has no message_id")
	}
	return in, nil
}

type output struct {
	Specific *specific `json:"hookSpecificOutput,omitempty"`
}

type specific struct {
	EventName      string `json:"hookEventName"`
	DisplayContent string `json:"displayContent"`
}

func Display(w io.Writer, text string) error {
	return json.NewEncoder(w).Encode(output{
		Specific: &specific{EventName: MessageDisplayEvent, DisplayContent: text},
	})
}

func Unchanged(w io.Writer) error {
	return json.NewEncoder(w).Encode(output{})
}
