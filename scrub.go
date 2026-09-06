package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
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
	originalNotice   = tag + " original message:"
	reasonLimit      = 200
	ignoreLenDefault = 200

	fromStdin = "on stdin"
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

const blurbUsage = `vomit scrub -blurb reads a draft pull request description
and writes the rewrite to stdout.

usage:
  vomit scrub -blurb DRAFT.md
  vomit scrub -blurb -in-place DRAFT.md
  cat DRAFT.md | vomit scrub -blurb

vomit reads stdin when a draft arrives on stdin and a file is named too.
-in-place rewrites the named file instead, so it takes no draft on stdin.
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
	blurb := fs.Bool("blurb", false, "rewrite a pull request description read from a file or stdin")
	inPlace := fs.Bool("in-place", false, "write the rewrite back over the draft file")
	keep := fs.Bool("keep", false, "leave the buffered message on disk after the final flush")
	quiet := fs.Bool("quiet", false, "say nothing about a message that was rewritten")
	echo := fs.Bool("echo", false, "print each part of a message as it arrives, then rewrite at the end")
	dir := fs.String("dir", "", "where to buffer messages (default "+bufferDir()+")")
	timeout := fs.Duration("timeout", 45*time.Second, "give up on the model after this long")
	stall := fs.Duration("stall", 15*time.Second, "give up once the model stops sending for this long")
	gather := fs.Duration("gather", gatherWait, "how long to wait for all parts of a message to arrive")
	ignoreLen := fs.Int("ignore-len", ignoreLenDefault, "print messages this many characters or shorter as they are")
	rest, err := parseArgs(fs, args)
	if err != nil {
		return err
	}

	if *claude && *blurb {
		return errors.New("pass -claude or -blurb, not both")
	}
	if *quiet && !*claude {
		return errors.New("-quiet only works with -claude")
	}
	if *echo && !*claude {
		return errors.New("-echo only works with -claude")
	}
	if *blurb {
		if len(rest) > 1 {
			return errors.New("usage: vomit scrub -blurb [draft-file]")
		}
		var path string
		if len(rest) == 1 {
			path = rest[0]
		}
		return scrubBlurb(ctx, endpoint, path, *inPlace, *timeout, *stall)
	}
	if *inPlace {
		return errors.New("-in-place only works with -blurb")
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
		if *echo {
			return hook.Display(os.Stdout, opening(in.Index, *quiet)+in.Delta)
		}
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

	head := in.Index
	shown := ""
	if *echo {
		head = -1
		shown = opening(in.Index, *quiet)
		if last := strings.TrimRight(in.Delta, " \t\r\n"); last != "" {
			shown += last + "\n\n"
		}
	}

	raw, whole, err := store.Read(in.MessageID, in.Index, *gather)
	if err != nil {
		return hook.Unchanged(os.Stdout)
	}
	if strings.TrimSpace(raw) == "" {
		return hook.Display(os.Stdout, shown+notice(head, *quiet, "nothing to scrub"))
	}
	if !whole {
		return hook.Display(os.Stdout, shown+explain(*echo, head, *quiet, raw, "part of the message never arrived"))
	}

	if utf8.RuneCountInString(strings.TrimSpace(raw)) <= *ignoreLen {
		return hook.Display(os.Stdout, shown+explain(*echo, head, *quiet, raw, "did not revise short message"))
	}

	began := time.Now()
	said, err := translate(ctx, endpoint, config.SessionPrompt, raw, *timeout, *stall)
	if err != nil {
		return hook.Display(os.Stdout, shown+explain(*echo, head, *quiet, raw, reason(err)))
	}
	if *quiet {
		return hook.Display(os.Stdout, shown+said)
	}
	return hook.Display(os.Stdout, shown+notice(head, *quiet, took(time.Since(began)))+said)
}

func notice(index int, quiet bool, how string) string {
	if quiet || index < 0 {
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

func scrubBlurb(ctx context.Context, endpoint *endpointFlags, path string, inPlace bool, budget, stall time.Duration) error {
	if inPlace && path == "" {
		return errors.New("usage: vomit scrub -blurb -in-place DRAFT")
	}

	draft, where, err := readDraft(path)
	if err != nil {
		return err
	}
	if where == "" {
		fmt.Fprint(os.Stdout, blurbUsage)
		return nil
	}
	if inPlace && where == fromStdin {
		return errors.New("-in-place rewrites the named file, so it takes no draft on stdin")
	}
	if strings.TrimSpace(draft) == "" {
		return fmt.Errorf("nothing %s (usage: vomit scrub -blurb DRAFT)", where)
	}

	said, err := translate(ctx, endpoint, config.BlurbPrompt, draft, budget, stall)
	if err != nil {
		return err
	}

	if inPlace {
		return replace(path, said+"\n")
	}

	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	fmt.Fprintln(out, said)
	return nil
}

func replace(path, body string) error {
	perm := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".vomit-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	_, err = io.WriteString(tmp, body)
	if err == nil {
		err = tmp.Chmod(perm)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func readDraft(path string) (draft, where string, err error) {
	if !stdinIsIdle() {
		body, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", "", err
		}
		return string(body), fromStdin, nil
	}
	if path == "" {
		return "", "", nil
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	return string(body), "in " + path, nil
}

func opening(index int, quiet bool) string {
	if index != 0 || quiet {
		return ""
	}
	return italic(originalNotice) + "\n\n"
}

func explain(echo bool, index int, quiet bool, raw, why string) string {
	if echo {
		return notice(index, quiet, unmodifiedMarker+" "+why)
	}
	return unmodified(index, quiet, raw, why)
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
