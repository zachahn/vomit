package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"os"

	"github.com/zachahn/vomit/internal/config"
)

func cmdMessage(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("message", flag.ExitOnError)
	endpoint := addEndpointFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}

	in, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(in)) == 0 {
		return errors.New("nothing on stdin (usage: cat FILE | vomit message)")
	}

	client, _, err := endpoint.client()
	if err != nil {
		return err
	}

	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	body := prose{w: out}

	prompt, _ := config.SessionPrompt.Read()
	err = client.Chat(ctx, prompt, string(in), body.write)
	body.end()
	return err
}
