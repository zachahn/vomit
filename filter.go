package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func bufferDir() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("%s-%d", bufferDirName, os.Getuid()))
}

func cmdFilter(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("filter", flag.ExitOnError)
	endpoint := addEndpointFlags(fs)
	claude := fs.Bool("claude", false, "read a Claude Code MessageDisplay hook on stdin")
	keep := fs.Bool("keep", false, "leave the buffered message on disk after the final flush")
	dir := fs.String("dir", "", "where to buffer messages (default "+bufferDir()+")")
	timeout := fs.Duration("timeout", 8*time.Second, "give up on the model after this long")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if !*claude {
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

	said, err := translate(ctx, endpoint, raw, *timeout)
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

func translate(ctx context.Context, endpoint *endpointFlags, raw string, timeout time.Duration) (string, error) {
	client, _, err := endpoint.client()
	if err != nil {
		return "", err
	}

	if timeout > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, timeout)
		defer stop()
	}

	prompt, _ := config.SessionPrompt.Read()
	var said strings.Builder
	if err := client.Chat(ctx, prompt, raw, func(s string) { said.WriteString(s) }); err != nil {
		return "", err
	}

	answer := strings.TrimSpace(said.String())
	if answer == "" {
		return "", errors.New("the model said nothing")
	}
	return answer, nil
}
