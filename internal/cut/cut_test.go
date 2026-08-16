package cut

import (
	"testing"
	"unicode/utf8"
)

func TestBytesStaysUnderTheBudget(t *testing.T) {
	cases := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"short enough", "hello", 10, "hello"},
		{"exactly the budget", "hello", 5, "hello"},
		{"ascii", "hello", 3, "hel"},
		{"between runes", "héllo", 2, "h"},
		{"inside a rune", "héllo", 3, "hé"},
		{"wide rune does not fit", "日本語", 2, ""},
		{"one wide rune fits", "日本語", 5, "日"},
		{"zero", "hello", 0, ""},
		{"negative", "hello", -1, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Bytes(c.in, c.n)
			if got != c.want {
				t.Errorf("Bytes(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
			}
			if len(got) > c.n && c.n > 0 {
				t.Errorf("Bytes(%q, %d) returned %d bytes", c.in, c.n, len(got))
			}
			if !utf8.ValidString(got) {
				t.Errorf("Bytes(%q, %d) = %q, which is not valid utf-8", c.in, c.n, got)
			}
		})
	}
}

func TestBytesNeverSplitsARune(t *testing.T) {
	s := "días de niño 日本語"
	for n := range len(s) + 4 {
		got := Bytes(s, n)
		if !utf8.ValidString(got) {
			t.Fatalf("Bytes(%q, %d) = %q, which is not valid utf-8", s, n, got)
		}
	}
}

func TestRunesCountsCharacters(t *testing.T) {
	cases := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"short enough", "hello", 10, "hello"},
		{"exactly the budget", "hello", 5, "hello"},
		{"ascii", "hello", 3, "hel"},
		{"accents count once", "héllo", 3, "hél"},
		{"wide runes count once", "日本語です", 3, "日本語"},
		{"all of it", "日本語", 3, "日本語"},
		{"zero", "hello", 0, ""},
		{"negative", "hello", -1, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Runes(c.in, c.n)
			if got != c.want {
				t.Errorf("Runes(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
			}
			if n := utf8.RuneCountInString(got); n > c.n && c.n > 0 {
				t.Errorf("Runes(%q, %d) returned %d runes", c.in, c.n, n)
			}
		})
	}
}
