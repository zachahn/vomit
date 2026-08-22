package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/zachahn/vomit/internal/config"
	"github.com/zachahn/vomit/internal/llm"
)

const defaultOllamaURL = "http://127.0.0.1:11434"

func cmdInit(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	endpoint := addEndpointFlags(fs)
	onlyPrompt := fs.Bool("prompts", false, "write the prompt files to your config path")
	force := fs.Bool("force", false, "overwrite files that already exist")
	quiet := fs.Bool("no-ask", false, "take the flags and the file as they are, ask nothing")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *onlyPrompt {
		return initPrompts(endpoint, *force)
	}

	current, _, err := config.LoadModel()
	if err != nil {
		return err
	}
	over := endpoint.over()
	m := config.Apply(current, over)

	said := over != config.Model{}
	asking := !*quiet && onATerminal()

	if asking && *endpoint.url == "" {
		suggested := m.BaseURL
		if suggested == "" {
			fmt.Println("the server that runs the model, for example http://127.0.0.1:11434")
			suggested = defaultOllamaURL
		}
		answer, err := ask(ctx, "server", suggested)
		if err != nil {
			return err
		}
		m.BaseURL = config.NormalizeURL(answer)
		said = true
	}
	if m.BaseURL == "" {
		return errors.New("no server given: pass -url, or answer the question")
	}

	if asking && *endpoint.model == "" {
		answer, err := askModel(ctx, m.Client(), m.Name)
		if err != nil {
			return err
		}
		m.Name = answer
		said = true
	}
	if m.Name == "" {
		return errors.New("no model given: pass -model, or answer the question")
	}
	if asking {
		fmt.Println()
	}

	path, err := config.WriteModel(m, *force || said)
	refused := errors.Is(err, config.ErrExists)
	switch {
	case refused:
		fmt.Fprintf(os.Stderr, "vomit: %v (pass -force to overwrite)\n", err)
	case err != nil:
		return err
	default:
		fmt.Printf("wrote %s\n", path)
	}

	client := m.Client()
	fmt.Printf("\nendpoint %s\nmodel    %s\n", client.BaseURL, client.Model)
	if client.Token != "" {
		fmt.Printf("auth     %s header is set\n", authHeaderName(client.Header))
	}
	if refused {
		return errQuiet
	}
	return nil
}

func initPrompts(endpoint *endpointFlags, force bool) error {
	if endpoint.over() != (config.Model{}) {
		return errors.New("init -prompts writes the prompt files only")
	}

	refused := false
	for _, p := range config.Prompts() {
		path, err := p.Write(force)
		switch {
		case errors.Is(err, config.ErrExists):
			fmt.Fprintf(os.Stderr, "vomit: %v (pass -force to overwrite)\n", err)
			refused = true
		case err != nil:
			return err
		default:
			fmt.Printf("wrote %s\n", path)
		}
	}
	if refused {
		return errQuiet
	}
	fmt.Println("\nedit these to change how the model rewrites each kind of text")
	return nil
}

func onATerminal() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

const modelsShown = 20

func askModel(ctx context.Context, client *llm.Client, current string) (string, error) {
	lookup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	names, err := client.Models(lookup)
	if err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "cannot list models: %v\n", err)
	}
	if len(names) > 0 {
		fmt.Printf("\nmodels on %s\n", client.BaseURL)
	}
	for i, name := range names {
		if i == modelsShown {
			fmt.Printf("  and %d more\n", len(names)-modelsShown)
			break
		}
		fmt.Printf("  %2d  %s\n", i+1, name)
	}
	current = config.PickModel(names, current)
	if current == "" && len(names) > 0 {
		fmt.Printf("\nnone of these is %s, so there is nothing to suggest\n", config.ModelFamily)
	}

	for {
		answer, err := ask(ctx, "model", current)
		if err != nil {
			return "", err
		}
		if answer == "" {
			return "", errors.New("no model chosen")
		}
		if answer == current {
			return current, nil
		}
		n, err := strconv.Atoi(answer)
		if err != nil {
			return answer, nil
		}
		if n >= 1 && n <= len(names) {
			return names[n-1], nil
		}
		fmt.Fprintf(os.Stderr, "there is no model %d in the list\n", n)
	}
}

var stdin = bufio.NewReader(os.Stdin)

func ask(ctx context.Context, question, current string) (string, error) {
	if current == "" {
		fmt.Printf("%s: ", question)
	} else {
		fmt.Printf("%s [%s]: ", question, current)
	}

	type answer struct {
		line string
		err  error
	}
	typed := make(chan answer, 1)
	go func() {
		line, err := stdin.ReadString('\n')
		typed <- answer{line, err}
	}()

	select {
	case <-ctx.Done():
		fmt.Println()
		return "", ctx.Err()
	case a := <-typed:
		line := strings.TrimSpace(a.line)
		if a.err != nil {
			if !errors.Is(a.err, io.EOF) {
				return "", a.err
			}
			fmt.Println()
		}
		if line == "" {
			return current, nil
		}
		return line, nil
	}
}

func authHeaderName(h string) string {
	if h == "" {
		return "Authorization"
	}
	return h
}
