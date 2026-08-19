package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/zachahn/vomit/internal/config"
	"github.com/zachahn/vomit/internal/cut"
	"github.com/zachahn/vomit/internal/llm"
)

const usageTemplate = `vomit translates Claude's token vomit into English.

usage:
  vomit list                   list sessions, ordered by recency
  vomit tail                   translate and follow the most recent session
  vomit tail <session-id>      translate and follow the specified session
  vomit init                   configure model connection details
  vomit init -prompts          configure your own prompts
  vomit version                print the version
  vomit rewrite pr             rewrite a pull request description from stdin
  vomit rewrite title          rewrite a pull request title from stdin
  vomit scrub -claude          run as a Claude Code MessageDisplay hook

run "vomit <command> -h" for more information about a given command

config directory: %s

to run vomit on every Claude Code message, add this to ~/.claude/settings.json:

  "hooks": {
    "MessageDisplay": [
      {
        "hooks": [
          {"type": "command", "command": "%s scrub -claude", "timeout": 60}
        ]
      }
    ]
  }
`

func usage() string {
	where := "your XDG config directory"
	if dir, err := config.Dir(); err == nil {
		where = shortPath(dir)
	}
	return fmt.Sprintf(usageTemplate, where, selfPath())
}

func selfPath() string {
	if path, err := os.Executable(); err == nil {
		return path
	}
	return "vomit"
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage())
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch os.Args[1] {
	case "list":
		err = cmdList(os.Args[2:])
	case "tail":
		err = cmdTail(ctx, os.Args[2:])
	case "rewrite":
		err = cmdRewrite(ctx, os.Args[2:])
	case "scrub":
		err = cmdScrub(ctx, os.Args[2:])
	case "init":
		err = cmdInit(ctx, os.Args[2:])
	case "version", "-v", "--version":
		fmt.Println(version)
	case "help", "-h", "--help":
		fmt.Print(usage())
	default:
		fmt.Fprintf(os.Stderr, "vomit: unknown command %q\n\n%s", os.Args[1], usage())
		os.Exit(2)
	}

	switch {
	case err == nil, errors.Is(err, context.Canceled):
	case errors.Is(err, errQuiet):
		os.Exit(1)
	default:
		fmt.Fprintf(os.Stderr, "vomit: %v\n", err)
		os.Exit(1)
	}
}

var errQuiet = errors.New("already reported")

type endpointFlags struct {
	model  *string
	url    *string
	token  *string
	header *string
}

func addEndpointFlags(fs *flag.FlagSet) *endpointFlags {
	return &endpointFlags{
		model:  fs.String("model", "", "model name (default from model.json)"),
		url:    fs.String("url", "", "endpoint base url (default from model.json)"),
		token:  fs.String("token", "", "auth token, or ${ENV_VAR} to read one"),
		header: fs.String("auth-header", "", "header the token goes in (default Authorization)"),
	}
}

func (e *endpointFlags) over() config.Model {
	return config.Model{
		BaseURL:    *e.url,
		Name:       *e.model,
		AuthToken:  *e.token,
		AuthHeader: *e.header,
	}
}

func (e *endpointFlags) client() (*llm.Client, string, error) {
	m, source, err := config.LoadModel()
	if err != nil {
		return nil, source, err
	}
	over := e.over()
	if over != (config.Model{}) {
		source += " + flags"
	}
	m = config.Apply(m, over)
	if err := m.Validate(); err != nil {
		return nil, source, err
	}
	return m.Client(), source, nil
}

func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		rest := fs.Args()
		positional = append(positional, rest[0])
		args = rest[1:]
	}
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func shortPath(p string) string {
	if p == "" {
		return "?"
	}
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return filepath.Clean(p)
}

func age(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func oneLine(s string, max int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if short := cut.Runes(s, max); short != s {
		return short + "…"
	}
	return s
}
