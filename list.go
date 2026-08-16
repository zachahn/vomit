package main

import (
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/zachahn/vomit/internal/session"
)

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	limit := fs.Int("n", 20, "how many sessions to show (0 for all)")
	here := fs.Bool("here", false, "only sessions whose cwd is the current directory")
	if err := fs.Parse(args); err != nil {
		return err
	}

	sessions, err := session.List()
	if err != nil {
		return err
	}
	if *here {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		var kept []session.Session
		for _, s := range sessions {
			if s.Cwd == cwd {
				kept = append(kept, s)
			}
		}
		sessions = kept
	}
	if *limit > 0 && len(sessions) > *limit {
		sessions = sessions[:*limit]
	}
	if len(sessions) == 0 {
		fmt.Println("no sessions found")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tAGE\tPROJECT\tTITLE")
	for _, s := range sessions {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
			shortID(s.ID), age(s.Modified), shortPath(s.Cwd), oneLine(s.Title, 60))
	}
	return w.Flush()
}
