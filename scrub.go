package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/zachahn/vomit/internal/buffer"
	"github.com/zachahn/vomit/internal/config"
	"github.com/zachahn/vomit/internal/cut"
	"github.com/zachahn/vomit/internal/hook"
)

const (
	bufferDirName = "vomit-messages"
	sweepAge      = time.Hour

	unmodifiedMarker = "(Unmodified:"
	reasonLimit      = 200
)

var gatherWait = 3 * time.Second

const hookSetupTemplate = `vomit scrub -claude reads a Claude Code MessageDisplay hook on stdin.
nothing is piping into it, so there is nothing to scrub.

to run vomit on every Claude Code message, add this to ~/.claude/settings.json:

  "hooks": {
    "MessageDisplay": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "%s scrub -claude",
            "timeout": 60
          }
        ]
      }
    ]
  }
`

func hookSetup() string {
	return fmt.Sprintf(hookSetupTemplate, selfPath())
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
	dir := fs.String("dir", "", "where to buffer messages (default "+bufferDir()+")")
	timeout := fs.Duration("timeout", 45*time.Second, "give up on the model after this long")
	stall := fs.Duration("stall", 15*time.Second, "give up once the model stops sending for this long")
	if err := fs.Parse(args); err != nil {
		return err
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
		return hook.Display(os.Stdout, "")
	}

	defer func() {
		if !*keep {
			store.Drop(in.MessageID)
		}
		store.Sweep(sweepAge)
	}()

	raw, whole, err := store.Read(in.MessageID, in.Index, gatherWait)
	if err != nil {
		return hook.Unchanged(os.Stdout)
	}
	if strings.TrimSpace(raw) == "" {
		return hook.Display(os.Stdout, raw)
	}
	if !whole {
		return hook.Display(os.Stdout, unmodified(raw, "part of the message never arrived"))
	}

	said, err := translate(ctx, endpoint, raw, *timeout, *stall)
	if err != nil {
		return hook.Display(os.Stdout, unmodified(raw, reason(err)))
	}
	return hook.Display(os.Stdout, said)
}

func unmodified(raw, why string) string {
	return strings.TrimRight(raw, " \t\r\n") + "\n\n" + unmodifiedMarker + " " + why + ")"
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

func translate(ctx context.Context, endpoint *endpointFlags, raw string, budget, stall time.Duration) (string, error) {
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

	prompt, _ := config.SessionPrompt.Read()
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
