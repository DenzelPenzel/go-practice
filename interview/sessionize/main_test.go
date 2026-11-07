package main

import (
	"testing"
	"time"
)

func TestNewSession(t *testing.T) {
	var got []SessionResult
	g := NewGroupHeap(func(sr SessionResult) {
		got = append(got, sr)
	})

	start := time.Unix(0, 0)

	g.Process(Message{"u", "c", start})
	g.Process(Message{"u", "c", start.Add(30 * time.Minute)})
	g.Process(Message{"u", "d", start.Add(61 * time.Minute)})

	want := SessionResult{
		UserID:                 "u",
		SessionStart:           start,
		SessionEnd:             start.Add(30 * time.Minute),
		MessagesSent:           2,
		TopChannelID:           "c",
		TopChannelMessagesSent: 2,
	}

	// should remove first and second session
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %v, want %v", got, want)
	}

	g.Free(start.Add(92 * time.Minute))

	if len(got) != 2 || got[1].MessagesSent != 1 || got[1].SessionStart != start.Add(61*time.Minute) {
		t.Fatalf("wrong: %v", got)
	}
}

func TestTopChannel(t *testing.T) {
	start := time.Unix(0, 0)
	var got []SessionResult
	g := NewGroupHeap(func(sr SessionResult) {
		got = append(got, sr)
	})

	for i, ch := range []string{"b", "a", "b", "a"} {
		g.Process(Message{
			"u",
			ch,
			start.Add(time.Duration(i) * time.Minute),
		})
	}
	g.Free(start.Add(34 * time.Minute))
	if len(got) != 1 ||
		got[0].TopChannelID != "a" ||
		got[0].TopChannelMessagesSent != 2 ||
		got[0].MessagesSent != 4 {
		t.Fatalf("wrong channel: %v", got)
	}
}
