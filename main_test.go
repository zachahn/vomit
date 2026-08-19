package main

import (
	"os"
	"strings"
	"testing"
)

func TestUsageShowsHowToInstallTheHook(t *testing.T) {
	got := usage()

	self, err := os.Executable()
	if err != nil {
		t.Fatalf("Executable = %v", err)
	}
	if !strings.Contains(got, `"command": "`+self+` scrub -claude"`) {
		t.Errorf("usage = %s, want the hook command to name %s", got, self)
	}
	if !strings.Contains(got, `"MessageDisplay"`) {
		t.Errorf("usage = %s, want the hook event named", got)
	}
}
