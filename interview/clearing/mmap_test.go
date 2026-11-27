package main

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestMmapEveryLineExactlyOnce(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "input.jsonl")
	if err := os.WriteFile(file, []byte("first\r\n\nlong line with spaces\nlast"), 0600); err != nil {
		t.Fatal(err)
	}
	want := []string{"first", "last", "long line with spaces"}
	for _, workers := range []int{1, 2, 3, 40} {
		var got []string
		err := withMmap(file, func(data []byte) error {
			for _, s := range splitFile(data, workers) {
				if err := walkLines(data[s.start:s.end], s.start, func(line []byte, _ int) error {
					got = append(got, string(line))
					return nil
				}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("workers=%d got %q want %q", workers, got, want)
		}
	}
}
