package session

import (
	"fmt"
	"strings"
	"time"
)

type Turn struct {
	Time  time.Time
	Cwd   string
	Parts []Part
}

func (t Turn) Render() string {
	return renderParts(t.Parts, nil)
}

func (t Turn) Speech() string {
	var b strings.Builder
	for _, p := range t.Parts {
		if p.Kind == "text" {
			b.WriteString(p.Body)
			b.WriteString("\n\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func renderParts(parts []Part, skip map[string]bool) string {
	var b strings.Builder
	for _, p := range parts {
		if skip[p.Kind] {
			continue
		}
		switch p.Kind {
		case "tool":
			fmt.Fprintf(&b, "[tool: %s] %s\n", p.Name, p.Body)
		case "result":
			fmt.Fprintf(&b, "[result] %s\n", p.Body)
		default:
			fmt.Fprintf(&b, "[%s] %s\n", p.Kind, p.Body)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

type Event struct {
	Turn  *Turn
	Human string
}

type Collector struct {
	cur *Turn
}

func (c *Collector) Add(e Entry) Event {
	parts := e.Parts()
	if len(parts) == 0 {
		return Event{}
	}

	if e.IsPrompt() {
		ev := Event{Turn: c.Flush()}
		for _, p := range parts {
			if p.Kind == "prompt" {
				ev.Human = p.Body
				break
			}
		}
		return ev
	}

	if c.cur == nil {
		c.cur = &Turn{Time: e.Timestamp, Cwd: e.Cwd}
	}
	c.cur.Parts = append(c.cur.Parts, parts...)

	for _, p := range parts {
		if p.Kind == "text" {
			return Event{Turn: c.Flush()}
		}
	}
	return Event{}
}

func (c *Collector) Flush() *Turn {
	t := c.cur
	c.cur = nil
	if t == nil || len(t.Parts) == 0 {
		return nil
	}
	return t
}

func (c *Collector) Pending() bool {
	return c.cur != nil && len(c.cur.Parts) > 0
}
