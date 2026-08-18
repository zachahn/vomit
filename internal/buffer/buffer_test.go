package buffer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadJoinsFlushesInOrder(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for i, delta := range []string{"one ", "two ", "three"} {
		if err := s.Append("msg-1", i, delta); err != nil {
			t.Fatalf("Append(%d) = %v", i, err)
		}
	}

	got, whole, err := s.Read("msg-1", 2, 0)
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	if !whole {
		t.Error("Read said the message was incomplete")
	}
	if want := "one two three"; got != want {
		t.Errorf("Read = %q, want %q", got, want)
	}
}

func TestReadSortsPastTenFlushes(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for i := 0; i < 12; i++ {
		if err := s.Append("msg-1", i, string(rune('a'+i))); err != nil {
			t.Fatalf("Append(%d) = %v", i, err)
		}
	}

	got, whole, err := s.Read("msg-1", 11, 0)
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	if !whole {
		t.Error("Read said the message was incomplete")
	}
	if want := "abcdefghijkl"; got != want {
		t.Errorf("Read = %q, want %q", got, want)
	}
}

func TestReadReportsMissingFlushes(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.Append("msg-1", 0, "one "); err != nil {
		t.Fatalf("Append = %v", err)
	}
	if err := s.Append("msg-1", 2, "three"); err != nil {
		t.Fatalf("Append = %v", err)
	}

	got, whole, err := s.Read("msg-1", 2, 20*time.Millisecond)
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	if whole {
		t.Error("Read called a gapped message whole")
	}
	if want := "one three"; got != want {
		t.Errorf("Read = %q, want %q", got, want)
	}
}

func TestReadWaitsForALateFlush(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.Append("msg-1", 1, "second"); err != nil {
		t.Fatalf("Append = %v", err)
	}
	go func() {
		time.Sleep(30 * time.Millisecond)
		s.Append("msg-1", 0, "first ")
	}()

	got, whole, err := s.Read("msg-1", 1, 2*time.Second)
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	if !whole {
		t.Error("Read gave up before the late flush landed")
	}
	if want := "first second"; got != want {
		t.Errorf("Read = %q, want %q", got, want)
	}
}

func TestReadIgnoresHalfWrittenFlushes(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.Append("msg-1", 0, "done"); err != nil {
		t.Fatalf("Append = %v", err)
	}
	part := filepath.Join(s.Dir, "msg-1", ".part-9999")
	if err := os.WriteFile(part, []byte("garbage"), 0o600); err != nil {
		t.Fatalf("WriteFile = %v", err)
	}

	got, _, err := s.Read("msg-1", 0, 0)
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	if want := "done"; got != want {
		t.Errorf("Read = %q, want %q", got, want)
	}
}

func TestMessagesStayApart(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	s.Append("msg-1", 0, "first")
	s.Append("msg-2", 0, "second")

	got, _, err := s.Read("msg-2", 0, 0)
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	if want := "second"; got != want {
		t.Errorf("Read = %q, want %q", got, want)
	}
}

func TestDropRemovesTheMessage(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	s.Append("msg-1", 0, "gone soon")
	if err := s.Drop("msg-1"); err != nil {
		t.Fatalf("Drop = %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "msg-1")); !os.IsNotExist(err) {
		t.Errorf("Stat after Drop = %v, want not-exist", err)
	}
}

func TestSweepKeepsFreshMessages(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	s.Append("fresh", 0, "keep me")
	s.Append("stale", 0, "drop me")

	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(s.Dir, "stale"), old, old); err != nil {
		t.Fatalf("Chtimes = %v", err)
	}
	if err := s.Sweep(time.Hour); err != nil {
		t.Fatalf("Sweep = %v", err)
	}

	if _, err := os.Stat(filepath.Join(s.Dir, "fresh")); err != nil {
		t.Errorf("Sweep removed the fresh message: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "stale")); !os.IsNotExist(err) {
		t.Errorf("Sweep kept the stale message: %v", err)
	}
}

func TestSweepOnAMissingDirectory(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "nothing", "here")}
	if err := s.Sweep(time.Hour); err != nil {
		t.Errorf("Sweep = %v, want nil", err)
	}
}

func TestMessageIDsStayInsideTheDirectory(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for _, id := range []string{"../escape", "a/../../b", "x\\y"} {
		if err := s.Append(id, 0, "nope"); err != nil {
			t.Fatalf("Append(%q) = %v", id, err)
		}
	}
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		t.Fatalf("ReadDir = %v", err)
	}
	for _, e := range entries {
		if strings.ContainsAny(e.Name(), `/\.`) {
			t.Errorf("Append made the directory %q", e.Name())
		}
	}
}

func TestUnusableMessageIDs(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for _, id := range []string{"", "..", "/", "..."} {
		err := s.Append(id, 0, "nope")
		if !errors.Is(err, ErrBadID) {
			t.Errorf("Append(%q) = %v, want ErrBadID", id, err)
		}
	}
}

func TestReadTreatsAnUnreadableFlushAsAGap(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file with no permission bits")
	}
	s := Store{Dir: t.TempDir()}
	for i, delta := range []string{"one ", "two ", "three"} {
		if err := s.Append("msg-1", i, delta); err != nil {
			t.Fatalf("Append(%d) = %v", i, err)
		}
	}
	locked := filepath.Join(s.Dir, "msg-1", "000001.txt")
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatalf("Chmod = %v", err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o600) })

	got, whole, err := s.Read("msg-1", 2, 20*time.Millisecond)
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	if whole {
		t.Error("Read called the message whole")
	}
	if want := "one three"; got != want {
		t.Errorf("Read = %q, want %q", got, want)
	}
}
