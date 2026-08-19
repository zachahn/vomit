//go:build !windows

package session

import "strings"

func pathRoots(name string) []pathRoot {
	return []pathRoot{{"/", strings.TrimPrefix(name, "-")}}
}
