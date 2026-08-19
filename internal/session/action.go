package session

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
)

type Action struct {
	Verb   string
	Target string
	Failed bool
}

type verbSpec struct {
	Verb string
	Keys []string
}

var toolVerbs = map[string]verbSpec{
	"Read":         {"read", []string{"file_path", "notebook_path"}},
	"Write":        {"write", []string{"file_path"}},
	"Edit":         {"edit", []string{"file_path"}},
	"NotebookEdit": {"edit", []string{"notebook_path"}},
	"Bash":         {"run", []string{"command"}},
	"BashOutput":   {"poll", []string{"bash_id"}},
	"KillShell":    {"kill", []string{"shell_id"}},
	"Glob":         {"glob", []string{"pattern"}},
	"Grep":         {"grep", []string{"pattern"}},
	"WebFetch":     {"fetch", []string{"url"}},
	"WebSearch":    {"search", []string{"query"}},
	"Agent":        {"agent", []string{"description", "subagent_type"}},
	"Task":         {"agent", []string{"description", "subagent_type"}},
	"Skill":        {"skill", []string{"skill"}},
	"Artifact":     {"publish", []string{"file_path", "url"}},
	"SendUserFile": {"send", []string{"files"}},
	"TodoWrite":    {"todo", nil},
	"ExitPlanMode": {"plan", nil},
}

var pathKeys = map[string]bool{
	"file_path":     true,
	"notebook_path": true,
	"path":          true,
	"files":         true,
}

func (t Turn) Actions() []Action {
	failed := map[string]bool{}
	for _, p := range t.Parts {
		if p.Kind == "result" && p.Error && p.ID != "" {
			failed[p.ID] = true
		}
	}

	var out []Action
	for _, p := range t.Parts {
		if p.Kind != "tool" {
			continue
		}
		verb, target := describe(p, t.Cwd)
		out = append(out, Action{Verb: verb, Target: target, Failed: failed[p.ID]})
	}
	return out
}

func describe(p Part, cwd string) (verb, target string) {
	args := map[string]json.RawMessage{}
	json.Unmarshal(p.Input, &args)

	spec, known := toolVerbs[p.Name]
	if !known {
		spec = verbSpec{Verb: strings.ToLower(p.Name), Keys: fallbackKeys}
	}

	for _, key := range spec.Keys {
		raw, ok := args[key]
		if !ok {
			continue
		}
		s := scalar(raw)
		if s == "" {
			continue
		}
		if pathKeys[key] {
			s = shortenPaths(s, cwd)
		}
		return spec.Verb, strings.TrimSpace(s)
	}
	return spec.Verb, ""
}

var fallbackKeys = []string{
	"file_path", "path", "command", "query", "pattern", "url", "description", "prompt", "name",
}

func scalar(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return strings.Join(list, ", ")
	}
	return strings.Trim(string(raw), `"`)
}

func shortenPaths(s, cwd string) string {
	parts := strings.Split(s, ", ")
	for i, p := range parts {
		parts[i] = shortenPath(p, cwd)
	}
	return strings.Join(parts, ", ")
}

func shortenPath(p, cwd string) string {
	if cwd != "" {
		if rel, ok := under(p, cwd); ok {
			return rel
		}
	}
	if home := homeDir(); home != "" {
		if rel, ok := under(p, home); ok {
			return "~" + string(os.PathSeparator) + rel
		}
	}
	return p
}

func under(p, dir string) (string, bool) {
	if len(p) <= len(dir) || !strings.HasPrefix(p, dir) || !isSeparator(p[len(dir)]) {
		return "", false
	}
	return p[len(dir)+1:], true
}

func isSeparator(b byte) bool {
	return b == os.PathSeparator || b == '/'
}

var (
	homeOnce sync.Once
	home     string
)

func homeDir() string {
	homeOnce.Do(func() {
		home, _ = os.UserHomeDir()
	})
	return home
}
