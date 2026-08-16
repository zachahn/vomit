package session

import (
	"bytes"
	"context"
	"io"
	"os"
	"time"
)

const pollInterval = 300 * time.Millisecond

func Watch(ctx context.Context, path string, offset int64) <-chan Entry {
	out := make(chan Entry, 64)

	go func() {
		defer close(out)

		var pending []byte
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}

			info, err := os.Stat(path)
			if err != nil {
				continue
			}
			if info.Size() < offset {
				offset = 0
				pending = nil
			}
			if info.Size() == offset {
				continue
			}

			f, err := os.Open(path)
			if err != nil {
				continue
			}
			if _, err := f.Seek(offset, io.SeekStart); err != nil {
				f.Close()
				continue
			}
			chunk, err := io.ReadAll(f)
			f.Close()
			if err != nil {
				continue
			}

			pending = append(pending, chunk...)
			for {
				i := bytes.IndexByte(pending, '\n')
				if i < 0 {
					break
				}
				line := pending[:i]
				pending = pending[i+1:]
				offset += int64(i + 1)
				e, ok := Parse(line)
				if !ok {
					continue
				}
				select {
				case out <- e:
				case <-ctx.Done():
					return
				}
			}
		}
	}()

	return out
}
