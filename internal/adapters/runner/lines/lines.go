// Package lines reads the line oriented output of a worker without ever
// stopping: an over-long line is dropped instead of ending the read, because
// a reader that stops leaves the worker blocked on a full pipe.
package lines

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// Each calls handle for every non-empty line of r until EOF. The slice is
// only valid during the call. A line longer than max bytes is discarded,
// using no memory beyond max, and reported to skipped with its size.
func Each(r io.Reader, max int, handle func(line []byte), skipped func(size int)) error {
	br := bufio.NewReaderSize(r, 64*1024)
	var line []byte
	size := 0
	for {
		chunk, err := br.ReadSlice('\n')
		size += len(chunk)
		// The line ending does not count against max.
		if len(line)+len(chunk) <= max+2 {
			line = append(line, chunk...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		body := bytes.TrimRight(line, "\r\n")
		switch {
		case size > len(line) || len(body) > max:
			skipped(size)
		case len(body) > 0:
			handle(body)
		}
		line, size = line[:0], 0
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
