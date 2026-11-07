package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

const (
	leaseTTL   = 500 * time.Millisecond
	renewEvery = 50 * time.Millisecond
	leaderKey  = "cluster:test:leader"
)

// cluster runs nodes in one process against an in-memory Redis; miniredis
// expires keys only when the test moves its clock with expire, so a lease
// never runs out by accident
type cluster struct {
	t     *testing.T
	redis *miniredis.Miniredis
	ttl   time.Duration
	nodes map[string]*testNode
}

type testNode struct {
	*Node
	stop func()
}

func newCluster(t *testing.T, ids ...string) *cluster {
	return newClusterTTL(t, leaseTTL, ids...)
}

// newClusterTTL starts a cluster whose leases and heartbeats last ttl
func newClusterTTL(t *testing.T, ttl time.Duration, ids ...string) *cluster {
	c := &cluster{t: t, redis: miniredis.RunT(t), ttl: ttl, nodes: map[string]*testNode{}}
	for _, id := range ids {
		c.start(id)
	}
	return c
}

func (c *cluster) start(id string) *testNode {
	rdb := redis.NewClient(&redis.Options{Addr: c.redis.Addr()})
	n := NewNode(rdb, Config{
		Cluster:    "test",
		ID:         id,
		Addr:       freeAddr(c.t),
		LeaseTTL:   c.ttl,
		RenewEvery: renewEvery,
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := n.Run(ctx); err != nil {
			c.t.Errorf("run %s: %v", id, err)
		}
	}()

	tn := &testNode{Node: n, stop: sync.OnceFunc(func() {
		cancel()
		<-done
	})}
	c.t.Cleanup(func() {
		tn.stop()
		rdb.Close()
	})
	c.nodes[id] = tn
	return tn
}

// crash stops a node without any cleanup, its keys stay in Redis until they
// expire
func (c *cluster) crash(id string) *testNode {
	n := c.nodes[id]
	n.stop()
	delete(c.nodes, id)
	return n
}

// leave stops a node and lets it resign
func (c *cluster) leave(id string) {
	n := c.crash(id)
	if err := n.Resign(context.Background()); err != nil {
		c.t.Fatalf("resign %s: %v", id, err)
	}
}

// expire moves the Redis clock past one lease, so the keys of nodes that
// stopped renewing disappear
func (c *cluster) expire() {
	c.redis.FastForward(c.ttl)
}

// ids returns the sorted ids of the running nodes
func (c *cluster) ids() []string {
	ids := slices.Collect(maps.Keys(c.nodes))
	slices.Sort(ids)
	return ids
}

// leaders returns the running nodes that consider themselves the leader
func (c *cluster) leaders() []string {
	var ids []string
	for id, n := range c.nodes {
		if n.IsLeader() {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// waitLeader waits until exactly one node leads and every running node knows
// it, then returns its id
func (c *cluster) waitLeader() string {
	c.t.Helper()
	var leader string
	eventually(c.t, 2*time.Second, "one leader known to every node", func() bool {
		ls := c.leaders()
		if len(ls) != 1 {
			return false
		}
		leader = ls[0]
		for _, n := range c.nodes {
			if n.Leader() != leader {
				return false
			}
		}
		return true
	})
	return leader
}

func (c *cluster) waitMembers(want ...string) {
	c.t.Helper()
	eventually(c.t, 2*time.Second, "every node sees members "+join(want), func() bool {
		for _, n := range c.nodes {
			if !slices.Equal(n.Members(), want) {
				return false
			}
		}
		return true
	})
}

// settle waits until every running node knows the leader and all members,
// then returns the leader's id
func (c *cluster) settle() string {
	c.t.Helper()
	leader := c.waitLeader()
	c.waitMembers(c.ids()...)
	return leader
}

// follower returns the first running node that does not lead
func (c *cluster) follower(leader string) string {
	for _, id := range c.ids() {
		if id != leader {
			return id
		}
	}
	c.t.Fatal("no follower is running")
	return ""
}

// set writes through the given node and fails the test on an error
func (c *cluster) set(id, key, value string) {
	c.t.Helper()
	if err := c.nodes[id].Set(context.Background(), key, value); err != nil {
		c.t.Fatalf("set %s=%s through %s: %v", key, value, id, err)
	}
}

// requireEverywhere fails unless every running node already holds want under
// key, Set returns only after the write reached every member
func (c *cluster) requireEverywhere(key, want string) {
	c.t.Helper()
	for _, id := range c.ids() {
		if got, ok := c.nodes[id].Get(key); !ok || got != want {
			c.t.Fatalf("node %s has %s=%q (present %v), want %q", id, key, got, ok, want)
		}
	}
}

func freeAddr(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func eventually(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("not within %v: %s", within, what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func join(ids []string) string {
	s := "["
	for i, id := range ids {
		if i > 0 {
			s += " "
		}
		s += id
	}
	return s + "]"
}

// Part 1

func TestPart1_SingleNodeBecomesLeader(t *testing.T) {
	c := newCluster(t, "a")
	if got := c.waitLeader(); got != "a" {
		t.Fatalf("leader %q, want a", got)
	}
}

func TestPart1_EveryNodeKnowsTheLeader(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	c.waitLeader()
}

func TestPart1_NeverTwoLeaders(t *testing.T) {
	c := newCluster(t, "a", "b", "c", "d", "e")
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		if ls := c.leaders(); len(ls) > 1 {
			t.Fatalf("two leaders at once: %v", ls)
		}
		time.Sleep(time.Millisecond)
	}
	c.waitLeader()
}

func TestPart1_MembersSeeEachOther(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	c.waitMembers("a", "b", "c")
}

func TestPart1_GracefulLeaveHandsOverQuickly(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	old := c.waitLeader()
	c.leave(old)

	// No expire here: resigning frees the lease right away
	if got := c.waitLeader(); got == old {
		t.Fatalf("leader is still %q after it left", old)
	}
	var rest []string
	for _, id := range []string{"a", "b", "c"} {
		if id != old {
			rest = append(rest, id)
		}
	}
	c.waitMembers(rest...)
}

func TestPart1_CrashedLeaderIsReplacedAfterItsLease(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	old := c.waitLeader()
	c.crash(old)

	// The lease of the crashed leader is still valid, nobody may take it
	time.Sleep(5 * renewEvery)
	if ls := c.leaders(); len(ls) != 0 {
		t.Fatalf("lease taken before it expired: %v", ls)
	}

	c.expire()
	if got := c.waitLeader(); got == old {
		t.Fatalf("leader is still %q after it crashed", old)
	}
	var rest []string
	for _, id := range []string{"a", "b", "c"} {
		if id != old {
			rest = append(rest, id)
		}
	}
	c.waitMembers(rest...)
}

func TestPart1_RestartedNodeJoinsAsFollower(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	leader := c.waitLeader()
	follower := "a"
	if leader == "a" {
		follower = "b"
	}

	// Only the follower's heartbeat expires, expire would end the leader's
	// lease too
	c.crash(follower)
	c.redis.Del("cluster:test:member:" + follower)
	var rest []string
	for _, id := range []string{"a", "b", "c"} {
		if id != follower {
			rest = append(rest, id)
		}
	}
	c.waitMembers(rest...)

	c.start(follower)
	c.waitMembers("a", "b", "c")
	if got := c.waitLeader(); got != leader {
		t.Fatalf("leader changed from %q to %q when a follower restarted", leader, got)
	}
}

// Part 2

func TestPart2_SetOnLeaderReachesEveryNode(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	leader := c.settle()

	c.set(leader, "k", "v")
	c.requireEverywhere("k", "v")
	for _, id := range c.ids() {
		if got, ok := c.nodes[id].Get("missing"); ok {
			t.Fatalf("node %s has missing=%q, want no value", id, got)
		}
	}
}

func TestPart2_SetOnFollowerIsForwardedToLeader(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	follower := c.follower(c.settle())

	c.set(follower, "k", "v")
	c.requireEverywhere("k", "v")
}

func TestPart2_LaterWriteWins(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	c.settle()

	for i, id := range []string{"a", "b", "c", "a"} {
		v := fmt.Sprint(i)
		c.set(id, "k", v)
		c.requireEverywhere("k", v)
	}
}

func TestPart2_ConcurrentWritesConverge(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	c.settle()

	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for g := range 6 {
		n := c.nodes[c.ids()[g%3]]
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 15 {
				key, value := fmt.Sprintf("k%d", i%4), fmt.Sprintf("g%d-%d", g, i)
				if err := n.Set(context.Background(), key, value); err != nil {
					errs <- fmt.Errorf("set %s=%s: %w", key, value, err)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	// Every node must end with the same value, whichever write came last
	for i := range 4 {
		key := fmt.Sprintf("k%d", i)
		want, ok := c.nodes["a"].Get(key)
		if !ok {
			t.Fatalf("node a has no %s", key)
		}
		c.requireEverywhere(key, want)
	}
}

func TestPart2_CrashedFollowerDoesNotBlockWrites(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	leader := c.settle()

	// Its heartbeat has not expired, so the leader still counts it as a member
	c.crash(c.follower(leader))

	start := time.Now()
	c.set(leader, "k", "v")
	if took := time.Since(start); took > leaseTTL {
		t.Fatalf("Set took %v with one follower down", took)
	}
	c.requireEverywhere("k", "v")
}

func TestPart2_RestartedNodeCatchesUp(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	leader := c.settle()
	follower := c.follower(leader)
	c.set(leader, "k1", "v1")

	c.crash(follower)
	c.redis.Del("cluster:test:member:" + follower)
	c.waitMembers(c.ids()...)
	c.set(leader, "k2", "v2")

	// The restarted node starts empty and must fetch what it missed
	n := c.start(follower)
	c.waitMembers(c.ids()...)
	eventually(t, 2*time.Second, follower+" gets the writes it missed", func() bool {
		v1, _ := n.Get("k1")
		v2, _ := n.Get("k2")
		return v1 == "v1" && v2 == "v2"
	})

	c.set(leader, "k3", "v3")
	c.requireEverywhere("k3", "v3")
}

func TestPart2_DataSurvivesFailover(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	old := c.settle()
	c.set(old, "k1", "v1")

	c.crash(old)
	c.expire()
	leader := c.settle()
	c.requireEverywhere("k1", "v1")

	c.set(c.follower(leader), "k2", "v2")
	c.requireEverywhere("k2", "v2")
}

func TestPart2_SetFailsWhileLeaderIsDown(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	old := c.settle()
	c.crash(old)

	// The crashed leader still holds its lease, nobody can take the write
	follower := c.follower(old)
	if err := c.nodes[follower].Set(context.Background(), "k", "lost"); err == nil {
		t.Fatal("Set succeeded while the leader was down")
	}

	c.expire()
	c.settle()
	c.set(follower, "k", "v")
	c.requireEverywhere("k", "v")
}

// Follow-up

func TestFollowUp_LeaderNoticesLostLeaseAtOnce(t *testing.T) {
	c := newCluster(t, "a")
	c.waitLeader()

	// Someone else holds the lease now, for example after a Redis failover
	c.redis.Set(leaderKey, "intruder")

	// Well before the lease could run out on its own
	eventually(t, 4*renewEvery, "a steps down", func() bool { return !c.nodes["a"].IsLeader() })
	time.Sleep(3 * renewEvery)
	if got, _ := c.redis.Get(leaderKey); got != "intruder" {
		t.Fatalf("leader key %q, the old leader must not overwrite it", got)
	}
}

func TestFollowUp_ResignKeepsAnotherLease(t *testing.T) {
	c := newCluster(t, "a")
	c.waitLeader()
	a := c.crash("a")

	c.redis.Set(leaderKey, "intruder")
	if err := a.Resign(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.redis.Get(leaderKey); got != "intruder" {
		t.Fatalf("leader key %q, resign must not delete a lease it does not hold", got)
	}
}

func TestFollowUp_LeaderStepsDownWhileRedisIsDown(t *testing.T) {
	c := newCluster(t, "a", "b")
	leader := c.waitLeader()

	c.redis.Close()
	eventually(t, leaseTTL+100*time.Millisecond, "the leader steps down by its own clock", func() bool {
		return !c.nodes[leader].IsLeader()
	})

	if err := c.redis.Restart(); err != nil {
		t.Fatal(err)
	}
	c.waitLeader()
}

func TestFollowUp_FencingTokenGrowsWithEveryTerm(t *testing.T) {
	c := newCluster(t, "a", "b", "c")
	first := c.waitLeader()
	t1 := c.nodes[first].Token()
	if t1 <= 0 {
		t.Fatalf("leader token %d, want a positive token", t1)
	}
	for id, n := range c.nodes {
		if id != first && n.Token() != 0 {
			t.Fatalf("follower %s has token %d, want 0", id, n.Token())
		}
	}

	time.Sleep(5 * renewEvery)
	if got := c.nodes[first].Token(); got != t1 {
		t.Fatalf("token changed from %d to %d while the term lasted", t1, got)
	}

	c.crash(first)
	c.expire()
	second := c.waitLeader()
	if t2 := c.nodes[second].Token(); t2 <= t1 {
		t.Fatalf("new term token %d, want more than %d", t2, t1)
	}
}

func TestFollowUp_StoreRejectsStaleLeader(t *testing.T) {
	c := newCluster(t, "a", "b")
	store := NewStore()

	first := c.waitLeader()
	t1 := c.nodes[first].Token()
	if err := store.Write(t1, first); err != nil {
		t.Fatal(err)
	}

	// The first leader freezes, as in a long GC pause, and its lease runs out
	c.crash(first)
	c.expire()
	second := c.waitLeader()
	if err := store.Write(c.nodes[second].Token(), second); err != nil {
		t.Fatal(err)
	}

	// The first leader wakes up and writes with the token it still remembers
	if err := store.Write(t1, first); !errors.Is(err, ErrStaleToken) {
		t.Fatalf("write with stale token: got %v, want ErrStaleToken", err)
	}
	if got := store.Value(); got != second {
		t.Fatalf("store value %q, want %q", got, second)
	}
}

func TestFollowUp_FollowersRejectStaleLeader(t *testing.T) {
	// A long lease keeps the frozen leader sure of itself for the whole test
	c := newClusterTTL(t, 3*time.Second, "a", "b", "c")
	old := c.settle()

	// The leader freezes, as in a long GC pause: it stops renewing but its
	// own clock says the lease is still valid
	frozen := c.crash(old)
	c.expire()
	leader := c.settle()
	c.set(leader, "k", "new")

	if !frozen.IsLeader() {
		t.Fatal("the frozen leader must still believe it leads, its lease has not run out by its clock")
	}
	if err := frozen.Set(context.Background(), "k", "stale"); err == nil {
		t.Fatal("Set through a replaced leader succeeded")
	}
	c.requireEverywhere("k", "new")
}

func TestFollowUp_StoreAcceptsSameOrNewerToken(t *testing.T) {
	s := NewStore()
	for _, step := range []struct {
		token int64
		ok    bool
	}{
		{1, true},
		{1, true},
		{3, true},
		{2, false},
		{3, true},
	} {
		err := s.Write(step.token, "v")
		if (err == nil) != step.ok {
			t.Fatalf("write with token %d: got %v, want ok=%v", step.token, err, step.ok)
		}
	}
}
