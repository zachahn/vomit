package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/zachahn/vomit/internal/buffer"
	"github.com/zachahn/vomit/internal/config"
	"github.com/zachahn/vomit/internal/cut"
	"github.com/zachahn/vomit/internal/hook"
)

const (
	bufferDirName = "vomit-messages"
	sweepAge      = time.Hour

	tag              = "(vmt)"
	unmodifiedMarker = "unmodified:"
	bufferingNotice  = tag + " buffering..."
	reasonLimit      = 200
	ignoreLenDefault = 200
)

var gatherWait = 3 * time.Second

const hookSetupTemplate = `vomit scrub -claude reads a Claude Code MessageDisplay hook on stdin.
nothing is piping into it, so there is nothing to scrub.

to run vomit on every Claude Code message, add this to %s:

  "hooks": {
    "MessageDisplay": [
      {
        "hooks": [
          {
            "type": "command",
            "command": %s,
            "timeout": 60
          }
        ]
      }
    ]
  }
`

func hookSetup() string {
	command, err := json.Marshal(selfPath() + " scrub -claude")
	if err != nil {
		command = []byte(`"vomit scrub -claude"`)
	}
	return fmt.Sprintf(hookSetupTemplate, settingsPath(), command)
}

func settingsPath() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return shortPath(filepath.Join(dir, "settings.json"))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join("~", ".claude", "settings.json")
	}
	return shortPath(filepath.Join(home, ".claude", "settings.json"))
}

func stdinIsIdle() bool {
	st, err := os.Stdin.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func bufferDir() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("%s-%d", bufferDirName, os.Getuid()))
}

func cmdScrub(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("scrub", flag.ExitOnError)
	endpoint := addEndpointFlags(fs)
	claude := fs.Bool("claude", false, "read a Claude Code MessageDisplay hook on stdin")
	keep := fs.Bool("keep", false, "leave the buffered message on disk after the final flush")
	quiet := fs.Bool("quiet", false, "say nothing about a message that was rewritten")
	dir := fs.String("dir", "", "where to buffer messages (default "+bufferDir()+")")
	timeout := fs.Duration("timeout", 45*time.Second, "give up on the model after this long")
	stall := fs.Duration("stall", 15*time.Second, "give up once the model stops sending for this long")
	gather := fs.Duration("gather", gatherWait, "how long to wait for all parts of a message to arrive")
	ignoreLen := fs.Int("ignore-len", ignoreLenDefault, "print messages this many characters or shorter as they are")
	rest, err := parseArgs(fs, args)
	if err != nil {
		return err
	}

	if *quiet && !*claude {
		return errors.New("-quiet only works with -claude")
	}
	if len(rest) > 0 {
		return fmt.Errorf("vomit scrub takes no arguments, got %q", rest[0])
	}
	if !*claude {
		return nil
	}

	if stdinIsIdle() {
		fmt.Fprint(os.Stdout, hookSetup())
		return nil
	}

	if *dir == "" {
		*dir = bufferDir()
	}
	store := buffer.Store{Dir: *dir}

	in, err := hook.ReadMessageDisplay(os.Stdin)
	if err != nil {
		return hook.Unchanged(os.Stdout)
	}

	if err := store.Append(in.MessageID, in.Index, in.Delta); err != nil {
		return hook.Unchanged(os.Stdout)
	}

	if !in.Final {
		if in.Index == 0 && !*quiet {
			return hook.Display(os.Stdout, italic(bufferingNotice))
		}
		return hook.Display(os.Stdout, "")
	}

	defer func() {
		if !*keep {
			store.Drop(in.MessageID)
		}
		store.Sweep(sweepAge)
	}()

	raw, whole, err := store.Read(in.MessageID, in.Index, *gather)
	if err != nil {
		return hook.Unchanged(os.Stdout)
	}
	if strings.TrimSpace(raw) == "" {
		return hook.Display(os.Stdout, notice(in.Index, *quiet, "nothing to scrub"))
	}
	if !whole {
		return hook.Display(os.Stdout, unmodified(in.Index, *quiet, raw, "part of the message never arrived"))
	}

	if utf8.RuneCountInString(strings.TrimSpace(raw)) <= *ignoreLen {
		return hook.Display(os.Stdout, unmodified(in.Index, *quiet, raw, "did not revise short message"))
	}

	began := time.Now()
	said, err := translate(ctx, endpoint, config.SessionPrompt, raw, *timeout, *stall)
	if err != nil {
		return hook.Display(os.Stdout, unmodified(in.Index, *quiet, raw, reason(err)))
	}
	if *quiet {
		return hook.Display(os.Stdout, said)
	}
	return hook.Display(os.Stdout, notice(in.Index, *quiet, took(time.Since(began)))+said)
}

func notice(index int, quiet bool, how string) string {
	if quiet {
		return italic(tag+" "+how) + "\n\n"
	}
	head := ""
	if index == 0 {
		head = italic(bufferingNotice)
	}
	return head + " " + italic(how) + "\n\n"
}

func italic(s string) string {
	return "*" + s + "*"
}

func took(d time.Duration) string {
	return fmt.Sprintf("rewrote in %.1f seconds", d.Seconds())
}

func unmodified(index int, quiet bool, raw, why string) string {
	return notice(index, quiet, unmodifiedMarker+" "+why) + strings.TrimRight(raw, " \t\r\n")
}

func reason(err error) string {
	line := strings.Join(strings.Fields(err.Error()), " ")
	if line == "" {
		return "the model did not answer"
	}
	if short := cut.Bytes(line, reasonLimit); short != line {
		line = short + "…"
	}
	return line
}

func translate(ctx context.Context, endpoint *endpointFlags, p config.Prompt, raw string, budget, stall time.Duration) (string, error) {
	client, _, err := endpoint.client()
	if err != nil {
		return "", err
	}

	parent := ctx
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	if budget > 0 {
		var expire context.CancelFunc
		ctx, expire = context.WithTimeout(ctx, budget)
		defer expire()
	}

	var quiet atomic.Bool
	var watchdog *time.Timer
	defer func() {
		if watchdog != nil {
			watchdog.Stop()
		}
	}()

	prompt, _ := p.Read()
	var said strings.Builder
	err = client.Chat(ctx, prompt, raw, func(s string) {
		said.WriteString(s)
		switch {
		case stall <= 0:
		case watchdog == nil:
			watchdog = time.AfterFunc(stall, func() { quiet.Store(true); stop() })
		default:
			watchdog.Reset(stall)
		}
	})
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		if parent.Err() == nil && quiet.Load() {
			return "", fmt.Errorf("the model sent nothing for %s", stall)
		}
		if parent.Err() == nil && ctx.Err() != nil {
			return "", fmt.Errorf("the model took longer than %s", budget)
		}
		return "", err
	}

	answer := strings.TrimSpace(said.String())
	if answer == "" {
		return "", errors.New("the model said nothing")
	}
	return answer, nil
}
