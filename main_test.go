package main

import (
	"strings"
	"testing"
)

func TestUsageSendsYouToScrubForTheHookSetup(t *testing.T) {
	got := usage()

	if !strings.Contains(got, `run "vomit scrub -claude"`) {
		t.Errorf("usage = %s, want a pointer to scrub", got)
	}
	if strings.Contains(got, `"MessageDisplay"`) {
		t.Errorf("usage = %s, want the hook setup left to scrub", got)
	}
}
