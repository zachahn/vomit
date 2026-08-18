package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zachahn/vomit/internal/buffer"
	"github.com/zachahn/vomit/internal/config"
	"github.com/zachahn/vomit/internal/hook"
)

const (
	bufferDirName = "messages"
	gatherWait    = 3 * time.Second
	sweepAge      = time.Hour
)

func bufferDir() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, bufferDirName), nil
}

func cmdMessageDisplay(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("claude-messagedisplay", flag.ExitOnError)
	endpoint := addEndpointFlags(fs)
	keep := fs.Bool("keep", false, "leave the buffered message on disk after the final flush")
	dir := fs.String("dir", "", "where to buffer messages (default <config>/"+bufferDirName+")")
	timeout := fs.Duration("timeout", 8*time.Second, "give up on the model after this long")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *dir == "" {
		found, err := bufferDir()
		if err != nil {
			return err
		}
		*dir = found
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

	raw, _, err := store.Read(in.MessageID, in.Index, gatherWait)
	if err != nil {
		return hook.Unchanged(os.Stdout)
	}
	if strings.TrimSpace(raw) == "" {
		return hook.Display(os.Stdout, raw)
	}

	said, err := translate(ctx, endpoint, raw, *timeout)
	if err != nil {
		return hook.Display(os.Stdout, raw)
	}
	return hook.Display(os.Stdout, said)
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
