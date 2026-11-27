//go:build darwin || linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"syscall"
)

type span struct{ start, end int }

// splitFile moves each approximate boundary to the start of a complete line.
func splitFile(data []byte, workers int) []span {
	spans := make([]span, 0, workers)
	start := 0
	for i := 1; i < workers && start < len(data); i++ {
		n := len(data)/workers*i + min(i, len(data)%workers)
		if n <= start || n >= len(data) {
			continue
		}
		if data[n-1] != '\n' {
			rest := bytes.IndexByte(data[n:], '\n')
			if rest < 0 {
				break
			}
			n += rest + 1
		}
		spans = append(spans, span{start, n})
		start = n
	}
	if start < len(data) {
		spans = append(spans, span{start, len(data)})
	}
	return spans
}

func withMmap(path string, fn func([]byte) error) (err error) {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	if !stat.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", path)
	}
	if stat.Size() == 0 {
		return fn(nil)
	}
	if uint64(stat.Size()) > uint64(^uint(0)>>1) {
		return fmt.Errorf("%s does not fit in the process address space", path)
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, int(stat.Size()), syscall.PROT_READ, syscall.MAP_PRIVATE)
	if err != nil {
		return fmt.Errorf("mmap %s: %w", path, err)
	}
	defer func() { err = errors.Join(err, syscall.Munmap(data)) }()
	return fn(data)
}

func walkLines(chunk []byte, offset int, fn func([]byte, int) error) error {
	for len(chunk) > 0 {
		n := bytes.IndexByte(chunk, '\n')
		width := n + 1
		if n < 0 {
			n, width = len(chunk), len(chunk)
		}
		line := bytes.TrimSpace(chunk[:n])
		if len(line) > 0 {
			if err := fn(line, offset); err != nil {
				return err
			}
		}
		chunk, offset = chunk[width:], offset+width
	}
	return nil
}
