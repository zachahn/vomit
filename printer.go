package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/zachahn/vomit/internal/llm"
	"github.com/zachahn/vomit/internal/session"
)

type printer struct {
	w     *bufio.Writer
	body  prose
	color bool
}

func newPrinter() *printer {
	color := false
	if info, err := os.Stdout.Stat(); err == nil {
		color = info.Mode()&os.ModeCharDevice != 0
	}
	if os.Getenv("NO_COLOR") != "" {
		color = false
	}
	w := bufio.NewWriter(os.Stdout)
	return &printer{w: w, body: prose{w: w}, color: color}
}

func (p *printer) paint(code, s string) string {
	if !p.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (p *printer) dim(s string) string  { return p.paint("2", s) }
func (p *printer) bold(s string) string { return p.paint("1", s) }

func (p *printer) banner(s session.Session, client *llm.Client, modelSource, promptSource string) {
	title := s.Title
	if title == "" {
		title = "(untitled)"
	}
	fmt.Fprintf(p.w, "%s %s\n", p.bold("vomit"), p.dim(shortID(s.ID)+"  "+shortPath(s.Cwd)))
	fmt.Fprintf(p.w, "%s\n", p.dim(title))
	fmt.Fprintf(p.w, "%s\n", p.dim(client.Model+" at "+client.BaseURL+"  ("+modelSource+")"))
	fmt.Fprintf(p.w, "%s\n\n", p.dim("prompt "+promptSource))
	p.w.Flush()
}

func (p *printer) turn(t *session.Turn, raw bool) {
	head := t.Time.Local().Format("15:04:05")
	fmt.Fprintf(p.w, "\n%s\n", p.dim("── "+head+" "+strings.Repeat("─", max(0, 60-len(head)))))

	actions := t.Actions()
	for _, a := range actions {
		if a.Failed {
			fmt.Fprintf(p.w, "%s %s\n", p.dim("── "+a.Verb), p.paint("31", "failed"))
		} else {
			fmt.Fprintf(p.w, "%s\n", p.dim("── "+a.Verb))
		}
		if a.Target == "" {
			continue
		}
		for _, line := range strings.Split(a.Target, "\n") {
			fmt.Fprintf(p.w, "%s\n", p.dim(strings.TrimRight(line, " ")))
		}
	}
	if len(actions) > 0 {
		p.w.WriteString("\n")
	}

	if raw {
		for _, line := range strings.Split(t.Render(), "\n") {
			fmt.Fprintf(p.w, "%s\n", p.dim("│ "+oneLine(line, 200)))
		}
		p.w.WriteString("\n")
	}
	p.w.Flush()
}

func (p *printer) token(s string) {
	p.body.write(s)
}

func (p *printer) endTurn() {
	p.body.end()
}

type prose struct {
	w    *bufio.Writer
	open bool
	held string
}

func (t *prose) write(s string) {
	if !t.open {
		s = strings.TrimLeft(s, " \t\r\n")
		if s == "" {
			return
		}
		t.open = true
	}
	body := strings.TrimRight(s, " \t\r\n")
	if body == "" {
		t.held += s
		return
	}
	t.w.WriteString(t.held + body)
	t.held = s[len(body):]
	t.w.Flush()
}

func (t *prose) end() {
	if t.open {
		t.w.WriteString("\n")
		t.w.Flush()
	}
	t.open, t.held = false, ""
}

func (p *printer) human(text string) {
	fmt.Fprintf(p.w, "\n%s\n", p.paint("1;36", "┃ you"))
	for _, line := range strings.Split(text, "\n") {
		fmt.Fprintf(p.w, "%s %s\n", p.paint("36", "┃"), line)
	}
	p.w.Flush()
}

func (p *printer) dryRun(msg string) {
	for _, line := range strings.Split(msg, "\n") {
		fmt.Fprintf(p.w, "%s\n", p.dim("│ "+line))
	}
	p.w.Flush()
}

func (p *printer) following() {
	fmt.Fprintf(p.w, "\n%s\n", p.dim("following. ctrl-c to quit."))
	p.w.Flush()
}

func (p *printer) problem(err error) {
	fmt.Fprintf(p.w, "%s\n", p.dim("[vomit: "+err.Error()+"]"))
	p.w.Flush()
}
