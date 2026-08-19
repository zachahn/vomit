//go:build windows

package session

import "strings"

func pathRoots(name string) []pathRoot {
	if len(name) < 2 || name[1] != '-' || !isDriveLetter(name[0]) {
		return nil
	}
	return []pathRoot{{string(name[0]) + `:\`, strings.TrimLeft(name[1:], "-")}}
}

func isDriveLetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}
