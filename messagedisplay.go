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
	translateIt := fs.Bool("translate", false, "send the finished message to the model and display the answer")
	keep := fs.Bool("keep", false, "leave the buffered message on disk after the final flush")
	dir := fs.String("dir", "", "where to buffer messages (default <config>/"+bufferDirName+")")
	logPath := fs.String("log", "", "append a line about each flush to this file")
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
	log := newHookLog(*logPath)
	defer log.close()

	in, err := hook.ReadMessageDisplay(os.Stdin)
	if err != nil {
		log.printf("rejected input: %v", err)
		return hook.Unchanged(os.Stdout)
	}

	if err := store.Append(in.MessageID, in.Index, in.Delta); err != nil {
		log.printf("%s/%d cannot buffer: %v", shortID(in.MessageID), in.Index, err)
		return hook.Unchanged(os.Stdout)
	}
	log.printf("%s/%d final=%t %d bytes", shortID(in.MessageID), in.Index, in.Final, len(in.Delta))

	if !*translateIt {
		if in.Final && !*keep {
			store.Drop(in.MessageID)
		}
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
		log.printf("%s cannot read the buffer: %v", shortID(in.MessageID), err)
		return hook.Unchanged(os.Stdout)
	}
	if !whole {
		log.printf("%s missing earlier flushes; translating what arrived", shortID(in.MessageID))
	}
	if strings.TrimSpace(raw) == "" {
		return hook.Display(os.Stdout, raw)
	}

	said, err := translate(ctx, endpoint, raw, *timeout)
	if err != nil {
		log.printf("%s falling back to the raw message: %v", shortID(in.MessageID), err)
		return hook.Display(os.Stdout, raw)
	}
	log.printf("%s translated %d bytes into %d", shortID(in.MessageID), len(raw), len(said))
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

type hookLog struct {
	fh *os.File
}

func newHookLog(path string) *hookLog {
	if path == "" {
		return &hookLog{}
	}
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return &hookLog{}
	}
	return &hookLog{fh: fh}
}

func (l *hookLog) printf(format string, args ...any) {
	if l.fh == nil {
		return
	}
	stamp := time.Now().Format("15:04:05.000")
	fmt.Fprintf(l.fh, "%s %s\n", stamp, fmt.Sprintf(format, args...))
}

func (l *hookLog) close() {
	if l.fh != nil {
		l.fh.Close()
	}
}
