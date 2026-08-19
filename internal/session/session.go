package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/zachahn/vomit/internal/cut"
)

type Session struct {
	ID       string
	Path     string
	Cwd      string
	Title    string
	Modified time.Time
}

func Root() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "projects"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "projects"), nil
}

func List() ([]Session, error) {
	root, err := Root()
	if err != nil {
		return nil, err
	}
	projects, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", root, err)
	}

	var out []Session
	for _, p := range projects {
		if !p.IsDir() {
			continue
		}
		dir := filepath.Join(root, p.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			info, err := f.Info()
			if err != nil {
				continue
			}
			path := filepath.Join(dir, f.Name())
			s := Session{
				ID:       strings.TrimSuffix(f.Name(), ".jsonl"),
				Path:     path,
				Modified: info.ModTime(),
				Cwd:      unescapeProjectDir(p.Name()),
			}
			s.Title, s.Cwd = peekMeta(path, s.Cwd)
			out = append(out, s)
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Modified.After(out[j].Modified)
	})
	return out, nil
}

func Latest() (Session, error) {
	all, err := List()
	if err != nil {
		return Session{}, err
	}
	if len(all) == 0 {
		return Session{}, errors.New("no sessions found")
	}
	return all[0], nil
}

func Find(idOrPrefix string) (Session, error) {
	all, err := List()
	if err != nil {
		return Session{}, err
	}
	var matches []Session
	for _, s := range all {
		if s.ID == idOrPrefix {
			return s, nil
		}
		if strings.HasPrefix(s.ID, idOrPrefix) {
			matches = append(matches, s)
		}
	}
	switch len(matches) {
	case 0:
		return Session{}, fmt.Errorf("no session matches %q (try: vomit list)", idOrPrefix)
	case 1:
		return matches[0], nil
	default:
		var ids []string
		for _, m := range matches {
			ids = append(ids, m.ID)
		}
		return Session{}, fmt.Errorf("%q matches %d sessions: %s", idOrPrefix, len(matches), strings.Join(ids, ", "))
	}
}

func peekMeta(path, fallbackCwd string) (title, cwd string) {
	cwd = fallbackCwd
	f, err := os.Open(path)
	if err != nil {
		return "", cwd
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", cwd
	}

	const window = 256 << 10
	start := info.Size() - window
	if start < 0 {
		start = 0
	}
	buf := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && len(buf) == 0 {
		return "", cwd
	}
	if start > 0 {
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}

	type metaLine struct {
		Type    string `json:"type"`
		AITitle string `json:"aiTitle"`
		Summary string `json:"summary"`
		Cwd     string `json:"cwd"`
	}
	var meta metaLine
	for _, line := range bytes.Split(buf, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		meta = metaLine{}
		if json.Unmarshal(line, &meta) != nil {
			continue
		}
		if meta.AITitle != "" {
			title = meta.AITitle
		} else if meta.Type == "summary" && meta.Summary != "" {
			title = meta.Summary
		}
		if meta.Cwd != "" {
			cwd = meta.Cwd
		}
	}
	return title, cwd
}

type pathRoot struct {
	dir  string
	rest string
}

func unescapeProjectDir(name string) string {
	for _, r := range pathRoots(name) {
		if r.rest == "" {
			continue
		}
		if path, ok := findPath(r.dir, r.rest); ok {
			return path
		}
	}
	return name
}

func findPath(dir, rest string) (string, bool) {
	if rest == "" {
		return dir, true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		n := len(e.Name())
		if !enterable(e) || len(rest) < n || !escapedAs(rest[:n], e.Name()) {
			continue
		}
		if len(rest) == n {
			return filepath.Join(dir, e.Name()), true
		}
		if rest[n] != '-' {
			continue
		}
		if path, ok := findPath(filepath.Join(dir, e.Name()), rest[n+1:]); ok {
			return path, true
		}
	}
	return "", false
}

func enterable(e os.DirEntry) bool {
	return e.IsDir() || e.Type()&os.ModeSymlink != 0
}

func escapedAs(seg, name string) bool {
	if len(seg) != len(name) {
		return false
	}
	for i := range len(seg) {
		if seg[i] == name[i] {
			continue
		}
		if seg[i] != '-' || isWordByte(name[i]) {
			return false
		}
	}
	return true
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

type Entry struct {
	Type        string    `json:"type"`
	Timestamp   time.Time `json:"timestamp"`
	Cwd         string    `json:"cwd"`
	IsSidechain bool      `json:"isSidechain"`
	Message     struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Name      string          `json:"name"`
	ID        string          `json:"id"`
	ToolUseID string          `json:"tool_use_id"`
	Input     json.RawMessage `json:"input"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type Part struct {
	Kind  string
	Name  string
	Body  string
	ID    string
	Input json.RawMessage
	Error bool
}

func Parse(line []byte) (Entry, bool) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' {
		return Entry{}, false
	}
	var e Entry
	if err := json.Unmarshal(line, &e); err != nil {
		return Entry{}, false
	}
	if e.IsSidechain {
		return Entry{}, false
	}
	if e.Type == "assistant" || e.Type == "user" {
		return e, true
	}
	return Entry{}, false
}

const (
	maxPartBody   = 2000
	maxResultBody = 400
)

func (e Entry) Parts() []Part {
	if len(e.Message.Content) == 0 {
		return nil
	}

	var s string
	if json.Unmarshal(e.Message.Content, &s) == nil {
		if s = cleanPrompt(s); s == "" {
			return nil
		}
		return []Part{{Kind: "prompt", Body: s}}
	}

	var blocks []contentBlock
	if json.Unmarshal(e.Message.Content, &blocks) != nil {
		return nil
	}

	var parts []Part
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if e.Message.Role == "user" {
				if t := cleanPrompt(b.Text); t != "" {
					parts = append(parts, Part{Kind: "prompt", Body: t})
				}
				continue
			}
			if t := strings.TrimSpace(b.Text); t != "" {
				parts = append(parts, Part{Kind: "text", Body: t})
			}
		case "tool_use":
			parts = append(parts, Part{
				Kind:  "tool",
				Name:  b.Name,
				ID:    b.ID,
				Input: b.Input,
				Body:  truncate(compactJSON(b.Input), maxPartBody),
			})
		case "tool_result":
			body := truncate(flattenResult(b.Content), maxResultBody)
			if b.IsError {
				body = "ERROR: " + body
			}
			if body != "" || b.IsError {
				parts = append(parts, Part{
					Kind:  "result",
					ID:    b.ToolUseID,
					Body:  body,
					Error: b.IsError,
				})
			}
		}
	}
	return parts
}

func (e Entry) IsPrompt() bool {
	if e.Type != "user" {
		return false
	}
	for _, p := range e.Parts() {
		if p.Kind == "prompt" {
			return true
		}
	}
	return false
}

var injected = regexp.MustCompile(`(?s)<(system-reminder|local-command-stdout|command-message)>.*?</(system-reminder|local-command-stdout|command-message)>`)

var slashCommand = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>\s*(?:<command-args>(.*?)</command-args>)?`)

var notices = []string{
	"A session-scoped Stop hook is now active",
	"Caveat: The messages below were generated by the user while running local commands",
	"This session is being continued from a previous conversation",
	"<system-reminder>",
}

func cleanPrompt(s string) string {
	s = injected.ReplaceAllString(s, "")
	s = slashCommand.ReplaceAllString(s, "$1 $2")
	s = strings.TrimSpace(s)

	for _, n := range notices {
		if strings.HasPrefix(s, n) {
			return ""
		}
	}
	return s
}

func flattenResult(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var blocks []contentBlock
	if json.Unmarshal(raw, &blocks) == nil {
		var b strings.Builder
		for _, blk := range blocks {
			if blk.Type == "text" {
				b.WriteString(blk.Text)
			}
		}
		return strings.TrimSpace(b.String())
	}
	return strings.TrimSpace(string(raw))
}

func compactJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var buf bytes.Buffer
	if json.Compact(&buf, raw) != nil {
		return string(raw)
	}
	return buf.String()
}

func truncate(s string, n int) string {
	short := cut.Bytes(s, n)
	if short == s {
		return s
	}
	return short + " …[truncated]"
}

func ReadAll(path string) ([]Entry, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	var (
		entries []Entry
		offset  int64
	)
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && (err == nil) {
			offset += int64(len(line))
			if e, ok := Parse(line); ok {
				entries = append(entries, e)
			}
		}
		if err != nil {
			break
		}
	}
	return entries, offset, nil
}
