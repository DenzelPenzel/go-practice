package main

import (
	"container/heap"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"
)

var ErrLate = errors.New("late event")

const maxDelay = 15 * time.Minute

type GroupFlink struct {
	userSessions map[string][]*session

	timers sessionHeap

	watermark time.Time

	maxTs time.Time

	emit func(SessionResult)
}

func NewGroupFlink(emit func(SessionResult)) *GroupFlink {
	return &GroupFlink{
		userSessions: make(map[string][]*session),
		emit:         emit,
	}
}

func (g *GroupFlink) Process(m Message) error {
	t := m.Timestamp
	list := g.userSessions[m.UserID]
	i := sort.Search(len(list), func(i int) bool {
		return !list[i].results.SessionEnd.Add(sessionGap).Before(t)
	})
	j := sort.Search(len(list), func(i int) bool {
		return list[i].results.SessionStart.Add(-sessionGap).After(t)
	})

	var curr *session
	for _, s := range list[i:j] {
		curr = g.merge(curr, s)
	}

	if curr == nil {
		if t.Add(sessionGap).Before(g.watermark) {
			return fmt.Errorf("%w: user %s at %v, watermark %v",
				ErrLate, m.UserID, t, g.watermark)
		}
		curr = &session{
			results: SessionResult{
				UserID:       m.UserID,
				SessionStart: t,
				SessionEnd:   t,
			},
			channels: make(map[string]int),
		}
		heap.Push(&g.timers, curr)
	}

	curr.cover(t, t)
	curr.results.MessagesSent++
	curr.addChannel(m.ChannelID, 1)

	heap.Fix(&g.timers, curr.index)
	g.userSessions[m.UserID] = slices.Replace(list, i, j, curr)

	if t.After(g.maxTs) {
		g.maxTs = t
	}

	g.Free(g.maxTs.Add(-maxDelay))
	return nil
}

func (g *GroupFlink) Free(watermark time.Time) {
	if watermark.After(g.watermark) {
		g.watermark = watermark
	}

	var closed []SessionResult
	for len(g.timers) > 0 {
		s := g.timers[0]
		if g.watermark.Sub(s.results.SessionEnd) <= sessionGap {
			break
		}
		heap.Pop(&g.timers)
		g.removeSession(s)
		closed = append(closed, s.results)
	}

	sort.Slice(closed, func(i, j int) bool {
		if closed[i].UserID != closed[j].UserID {
			return closed[i].UserID < closed[j].UserID
		}
		return closed[i].SessionStart.Before(closed[j].SessionStart)
	})

	for _, r := range closed {
		g.emit(r)
	}
}

func (g *GroupFlink) removeSession(s *session) {
	list := g.userSessions[s.results.UserID]
	i := slices.Index(list, s)
	list = slices.Delete(list, i, i+1)
	if len(list) == 0 {
		delete(g.userSessions, s.results.UserID)
		return
	}
	g.userSessions[s.results.UserID] = list
}

func (g *GroupFlink) merge(a, b *session) *session {
	if a == nil {
		return b
	}
	if len(a.channels) < len(b.channels) {
		a, b = b, a
	}

	a.cover(b.results.SessionStart, b.results.SessionEnd)
	a.results.MessagesSent += b.results.MessagesSent
	for ch, cnt := range b.channels {
		a.addChannel(ch, cnt)
	}
	heap.Remove(&g.timers, b.index)

	return a
}

func (s *session) cover(start, end time.Time) {
	if start.Before(s.results.SessionStart) {
		s.results.SessionStart = start
	}
	if end.After(s.results.SessionEnd) {
		s.results.SessionEnd = end
	}
}

func (s *session) addChannel(ch string, cnt int) {
	s.channels[ch] += cnt
	total := s.channels[ch]
	r := &s.results
	if total > r.TopChannelMessagesSent ||
		(total == r.TopChannelMessagesSent && ch < r.TopChannelID) {
		r.TopChannelID = ch
		r.TopChannelMessagesSent = total
	}
}
