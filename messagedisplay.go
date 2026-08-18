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
	"github.com/zachahn/vomit/internal/hook"
)

const (
	bufferDirName = "vomit-messages"
	sweepAge      = time.Hour

	unmodifiedMarker = "(Unmodified)"
)

var gatherWait = 3 * time.Second

func bufferDir() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("%s-%d", bufferDirName, os.Getuid()))
}

func cmdMessageDisplay(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("claude-messagedisplay", flag.ExitOnError)
	endpoint := addEndpointFlags(fs)
	keep := fs.Bool("keep", false, "leave the buffered message on disk after the final flush")
	dir := fs.String("dir", "", "where to buffer messages (default "+bufferDir()+")")
	timeout := fs.Duration("timeout", 8*time.Second, "give up on the model after this long")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *dir == "" {
		*dir = bufferDir()
	}
	store := buffer.Store{Dir: *dir}

	in, err := hook.ReadMessageDisplay(os.Stdin)
	if err != nil {
		return hook.Unchanged(os.Stdout)
	}

	deltaOnDisk := store.Append(in.MessageID, in.Index, in.Delta) == nil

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
		raw, whole, deltaOnDisk = "", false, false
	}
	if !deltaOnDisk {
		raw += in.Delta
		whole = false
	}
	if strings.TrimSpace(raw) == "" {
		return hook.Display(os.Stdout, raw)
	}
	if !whole {
		return hook.Display(os.Stdout, unmodified(raw))
	}

	said, err := translate(ctx, endpoint, raw, *timeout)
	if err != nil {
		return hook.Display(os.Stdout, unmodified(raw))
	}
	return hook.Display(os.Stdout, said)
}

func unmodified(raw string) string {
	return strings.TrimRight(raw, " \t\r\n") + "\n\n" + unmodifiedMarker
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
