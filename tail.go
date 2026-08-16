package main

import (
	"context"
	"errors"
	"flag"
	"time"

	"github.com/zachahn/vomit/internal/config"
	"github.com/zachahn/vomit/internal/session"
)

func cmdTail(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("tail", flag.ExitOnError)
	endpoint := addEndpointFlags(fs)
	backlog := fs.Int("n", 0, "translate only the last N turns of the log (0 for all of it)")
	skip := fs.Bool("new", false, "skip the log and translate only what happens from now on")
	once := fs.Bool("once", false, "print the log and exit instead of following")
	dry := fs.Bool("dry", false, "print what would be sent to the model, without calling it")
	raw := fs.Bool("raw", false, "print the raw agent output above each translation")
	debounce := fs.Duration("debounce", 2*time.Second, "quiet time that ends a turn")
	rest, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		return errors.New("usage: vomit tail [session-id]")
	}

	var sess session.Session
	if len(rest) == 1 {
		sess, err = session.Find(rest[0])
	} else {
		sess, err = session.Latest()
	}
	if err != nil {
		return err
	}

	client, modelSource, err := endpoint.client()
	if err != nil {
		return err
	}

	prompt, source := config.SessionPrompt.Read()

	entries, offset, err := session.ReadAll(sess.Path)
	if err != nil {
		return err
	}

	p := newPrinter()
	p.banner(sess, client, modelSource, source)

	var col session.Collector
	var past []session.Event
	for _, e := range entries {
		if ev := col.Add(e); ev.Turn != nil || ev.Human != "" {
			past = append(past, ev)
		}
	}
	if t := col.Flush(); t != nil {
		past = append(past, session.Event{Turn: t})
	}
	past = lastTurns(past, *backlog)
	if *skip {
		past = nil
	}

	translate := func(t *session.Turn) {
		said := t.Speech()
		if said == "" && len(t.Actions()) == 0 && !*raw {
			return
		}
		p.turn(t, *raw)
		if said == "" {
			return
		}
		if *dry {
			p.dryRun(said)
			return
		}
		err := client.Chat(ctx, prompt, said, p.token)
		p.endTurn()
		if err != nil && !errors.Is(err, context.Canceled) {
			p.problem(err)
		}
	}

	replay := func(ev session.Event) {
		if ev.Turn != nil {
			translate(ev.Turn)
		}
		if ev.Human != "" {
			p.human(ev.Human)
		}
	}

	for _, ev := range past {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		replay(ev)
	}

	if *once {
		return nil
	}
	p.following()

	stream := session.Watch(ctx, sess.Path, offset)
	idle := time.NewTimer(*debounce)
	idle.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case e, ok := <-stream:
			if !ok {
				return nil
			}
			if ev := col.Add(e); ev.Turn != nil || ev.Human != "" {
				idle.Stop()
				replay(ev)
			}
			if col.Pending() {
				idle.Reset(*debounce)
			}
		case <-idle.C:
			if t := col.Flush(); t != nil {
				translate(t)
			}
		}
	}
}

func lastTurns(events []session.Event, n int) []session.Event {
	if n <= 0 {
		return events
	}
	turns := 0
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Turn == nil {
			continue
		}
		turns++
		if turns == n {
			return events[i:]
		}
	}
	return events
}
