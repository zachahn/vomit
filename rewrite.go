package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/zachahn/vomit/internal/config"
)

type kind struct {
	name   string
	what   string
	prompt config.Prompt
}

var kinds = []kind{
	{
		name:   "pr",
		what:   "a pull request description",
		prompt: config.RewritePRPrompt,
	},
	{
		name:   "title",
		what:   "a pull request title",
		prompt: config.RewriteTitlePrompt,
	},
}

func findKind(name string) (kind, bool) {
	for _, k := range kinds {
		if k.name == name {
			return k, true
		}
	}
	return kind{}, false
}

func rewriteUsage() string {
	var b strings.Builder
	b.WriteString("vomit rewrite reads a draft on stdin and writes the rewrite to stdout.\n\n")
	b.WriteString("usage:\n")
	for _, k := range kinds {
		fmt.Fprintf(&b, "  vomit rewrite %-6s rewrite %s\n", k.name, k.what)
	}
	return b.String()
}

func cmdRewrite(ctx context.Context, args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, rewriteUsage())
		return errQuiet
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Print(rewriteUsage())
		return nil
	}

	k, ok := findKind(args[0])
	if !ok {
		fmt.Fprintf(os.Stderr, "vomit: unknown kind %q\n\n%s", args[0], rewriteUsage())
		return errQuiet
	}

	fs := flag.NewFlagSet("rewrite "+k.name, flag.ExitOnError)
	endpoint := addEndpointFlags(fs)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	draft, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(draft)) == 0 {
		return fmt.Errorf("nothing on stdin (usage: cat DRAFT | vomit rewrite %s)", k.name)
	}

	client, _, err := endpoint.client()
	if err != nil {
		return err
	}

	prompt, _ := k.prompt.Read()
	var said strings.Builder
	err = client.Chat(ctx, prompt, string(draft), func(s string) { said.WriteString(s) })
	if err != nil {
		return err
	}

	answer := strings.TrimSpace(said.String())
	if answer == "" {
		return errors.New("the model said nothing")
	}

	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	fmt.Fprintln(out, answer)
	return nil
}
