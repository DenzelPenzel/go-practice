// Consume a potentially unbounded stream of newline-delimited JSON records:
// {"event_name":"send_message","timestamp":"2026-10-31T10:00:00Z","user_id":"u1","channel_id":"c1"}

// Group each user's messages into sessions.
// Consecutive messages belong to the same session when their timestamps differ by at most 30 minutes.
// A larger gap starts another session.
//
// For each completed session, emit:
// - user_id
// - session_start_ts
// - session_end_ts
// - messages_sent
// - top_channel_id
// - top_channel_messages_sent
//
// Records arrive in chronological order.
//
// Assume valid input, no duplicates, and no missing events.
// Your implementation must produce results while processing the stream rather than waiting for EOF.
//
// Before implementation, clarify tie-breaking between channels
// and how session completion should work when input becomes idle.

package main

import (
	"bufio"
	"container/heap"
	"container/list"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"sort"
	"time"
)

// map[user_id]{ session_start_ts, session_end_ts, messages_sent, top_channel_id, top_channel_messages_sent }
// map[user_id][map[channel_id]int]

const sessionGap = 30 * time.Minute
const idleAfter = 30 * time.Second

type Message struct {
	UserID    string    `json:"user_id"`
	ChannelID string    `json:"channel_id"`
	Timestamp time.Time `json:"timestamp"`
}

type SessionResult struct {
	UserID                 string    `json:"user_id"`
	SessionStart           time.Time `json:"session_start_ts"`
	SessionEnd             time.Time `json:"session_end_ts"`
	MessagesSent           int       `json:"messages_sent"`
	TopChannelID           string    `json:"top_channel_id"`
	TopChannelMessagesSent int       `json:"top_channel_messages_sent"`
}

type session struct {
	results  SessionResult
	channels map[string]int
	index    int
}

// ==============LRU==============

type GroupLRU struct {
	// user_id -> session
	userSession map[string]*list.Element
	// list of sessions
	sessions *list.List
	// latest ts seen
	watermark time.Time
	emit      func(SessionResult)
}

func NewGropLRU(emit func(SessionResult)) *GroupLRU {
	return &GroupLRU{
		userSession: make(map[string]*list.Element),
		sessions:    list.New(),
		emit:        emit,
	}
}

func (g *GroupLRU) Process(m Message) error {
	if m.Timestamp.Before(g.watermark) {
		return fmt.Errorf("out of order event: %v < watermark %v",
			m.Timestamp, g.watermark)
	}

	g.Free(m.Timestamp)

	el := g.userSession[m.UserID]
	if el == nil {
		s := &session{
			results: SessionResult{
				UserID:       m.UserID,
				SessionStart: m.Timestamp,
			},
			channels: make(map[string]int),
		}
		el = g.sessions.PushBack(s)
		g.userSession[m.UserID] = el
	} else {
		g.sessions.MoveToBack(el)
	}

	s := el.Value.(*session)
	s.results.SessionEnd = m.Timestamp
	s.results.MessagesSent++
	s.channels[m.ChannelID]++

	cnt := s.channels[m.ChannelID]
	if cnt > s.results.TopChannelMessagesSent ||
		(cnt == s.results.TopChannelMessagesSent && m.ChannelID < s.results.TopChannelID) {

		s.results.TopChannelID = m.ChannelID
		s.results.TopChannelMessagesSent = cnt
	}

	return nil
}

func (g *GroupLRU) Free(watermark time.Time) {
	if watermark.After(g.watermark) {
		g.watermark = watermark
	}
	var closed []SessionResult
	for {
		el := g.sessions.Front()
		if el == nil {
			break
		}
		s := el.Value.(*session)
		if g.watermark.Sub(s.results.SessionEnd) <= sessionGap {
			break
		}
		g.sessions.Remove(el)
		delete(g.userSession, s.results.UserID)
		closed = append(closed, s.results)
	}

	sort.Slice(closed, func(i, j int) bool {
		return closed[i].UserID < closed[j].UserID
	})
	for _, el := range closed {
		g.emit(el)
	}
}

// ==============HEAP==============
type GroupHeap struct {
	// user_id -> session
	userSession map[string]*session
	// list of sessions
	sessionList sessionHeap
	emit        func(SessionResult)
}

func NewGroupHeap(emit func(SessionResult)) *GroupHeap {
	return &GroupHeap{
		userSession: make(map[string]*session),
		emit:        emit,
	}
}

func (g *GroupHeap) Process(m Message) {
	g.Free(m.Timestamp)

	s := g.userSession[m.UserID]
	if s == nil {
		// create a new session
		s = &session{
			results: SessionResult{
				UserID:       m.UserID,
				SessionStart: m.Timestamp,
				SessionEnd:   m.Timestamp,
			},
			channels: make(map[string]int),
		}
		g.userSession[m.UserID] = s
		heap.Push(&g.sessionList, s)
	}

	s.results.SessionEnd = m.Timestamp
	s.results.MessagesSent++
	s.channels[m.ChannelID]++

	cnt := s.channels[m.ChannelID]
	if cnt > s.results.TopChannelMessagesSent ||
		(cnt == s.results.TopChannelMessagesSent && s.results.TopChannelID > m.ChannelID) {
		s.results.TopChannelID = m.ChannelID
		s.results.TopChannelMessagesSent = cnt
	}

	heap.Fix(&g.sessionList, s.index)
}

func (g *GroupHeap) Free(watermark time.Time) {
	for len(g.sessionList) > 0 {
		s := g.sessionList[0]
		if watermark.Sub(s.results.SessionEnd) <= sessionGap {
			return
		}
		heap.Pop(&g.sessionList)
		delete(g.userSession, s.results.UserID)
		g.emit(s.results)
	}
}

type sessionHeap []*session

func (h sessionHeap) Len() int {
	return len(h)
}

func (h sessionHeap) Less(i, j int) bool {
	a, b := h[i].results, h[j].results
	if a.SessionEnd.Equal(b.SessionEnd) {
		return a.UserID < b.UserID
	}
	return a.SessionEnd.Before(b.SessionEnd)
}

func (h sessionHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index, h[j].index = h[j].index, h[i].index
}

func (h *sessionHeap) Push(x any) {
	s := x.(*session)
	s.index = len(*h)
	*h = append(*h, s)
}

func (h *sessionHeap) Pop() any {
	old := *h
	s := (*h)[len(*h)-1]
	old[len(old)-1] = nil
	*h = (*h)[:len(*h)-1]
	return s
}

func readEvents(r io.Reader, events chan<- Message, errc chan<- error) {
	defer close(events)

	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 0, 64*1024), 1<<20)

	for in.Scan() {
		line := in.Bytes()
		if len(line) == 0 {
			continue
		}
		var m Message
		if err := json.Unmarshal(line, &m); err != nil {
			errc <- fmt.Errorf("parse %q: %w", line, err)
			return
		}
		events <- m
	}
	errc <- in.Err()
}

func main() {
	println("-----")
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	enc := json.NewEncoder(out)

	g := NewGropLRU(func(sr SessionResult) {
		if err := enc.Encode(sr); err != nil {
			log.Fatalf("write: %v", err)
		}
	})

	events := make(chan Message, 10_00)
	errc := make(chan error, 1)

	go readEvents(os.Stdin, events, errc)

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	var lastTs, lastSeen time.Time

	for {
		select {
		case m, ok := <-events:
			if !ok {
				if err := <-errc; err != nil {
					log.Fatal(err)
				}
				return
			}
			lastSeen = time.Now()

			if err := g.Process(m); err != nil {
				log.Printf("late event dropped: %v", err)
				continue
			}
			lastTs = m.Timestamp

		case now := <-ticker.C:
			idle := now.Sub(lastSeen)
			if lastSeen.IsZero() || idle <= idleAfter {
				continue
			}

			g.Free(lastTs.Add(idle - idleAfter))
		}

		if err := out.Flush(); err != nil {
			log.Fatalf("flush: %v", err)
		}
	}
}
