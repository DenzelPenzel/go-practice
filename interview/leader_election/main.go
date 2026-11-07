// Local leader-follower cluster coordinated through Redis
//
// Run several identical processes on one machine, each with its own id:
//
//	docker run --rm -p 6379:6379 redis
//	go run ./go/leader_election -id a -addr 127.0.0.1:8001
//	go run ./go/leader_election -id b -addr 127.0.0.1:8002
//	go run ./go/leader_election -id c -addr 127.0.0.1:8003
//
// Part 1, membership and election:
//   - Every live node is a member, and every node knows the sorted member list
//   - At most one node is the leader at any time, and every node knows its id
//   - A leader that shuts down gracefully hands over within a few renew intervals
//   - A leader that crashes keeps its lease until it expires, then another node
//     takes over
//   - A node that stops heartbeating drops out of the member list once its
//     heartbeat expires
//   - A restarted node joins as a follower and does not disturb the leader
//
// Nodes coordinate only through Redis, using these keys:
//
//	cluster:<name>:leader       leader id, expires after LeaseTTL unless renewed
//	cluster:<name>:member:<id>  node's HTTP address, expires after LeaseTTL unless renewed
//	cluster:<name>:epoch        fencing token counter, follow-up only
//
// Settle before coding: how LeaseTTL relates to RenewEvery, how long a
// takeover may take, what a node does while Redis is unreachable, and why
// membership relies on key expiry instead of timestamps written by each node
//
// Part 2, a replicated key-value store:
//   - Set may be called on any node, a follower forwards the write over HTTP
//     to the address stored in the leader's member key
//   - The leader applies every write and sends it to all other members, and
//     Set returns only after each of them has applied it or turned out to be
//     unreachable
//   - Every node applies writes in the same order, so concurrent writes leave
//     all nodes with the same value
//   - Get reads the local copy of the node it is called on, without requests
//   - An unreachable member does not block writes, and a node that starts or
//     restarts empty catches up on everything it missed
//   - Data survives a failover, and Set fails while the leader is unreachable
//   - The HTTP paths and the message format between nodes are up to you
//
// Settle before coding: whether Set may return before the followers have the
// write, what happens to a write the leader applied but did not replicate
// before it crashed, how a follower notices that it missed writes, and whether
// Get may return stale data
//
// Follow-up, safety under failures (task 11):
//   - Renew and Resign change the leader key only while it still holds this
//     node's id, checked and changed atomically in a Lua script
//   - A leader that finds another id in the key steps down on its next renewal,
//     not when its lease would have expired
//   - Every new term gets a fencing token from INCR on the epoch key, taken
//     atomically with the lease, and Token returns it while the node leads
//   - Store, the protected resource, rejects writes whose token is lower than
//     the highest token it has accepted
//   - A leader that cannot reach Redis stops leading by its own clock before its
//     lease can expire, and leads again once Redis is back if the lease is still
//     its own
//   - Every replicated write carries the leader's token, and nodes reject
//     writes from a term older than the newest they have seen, so Set through
//     a replaced leader fails instead of overwriting newer data
//
// Be ready to discuss: a GC pause between the leadership check and the write,
// a Redis failover that loses the leader key, Redlock versus fencing tokens,
// clock skew, leadership flapping and the metrics that reveal it, replicating
// to all members versus a majority, and what Raft adds over this design
//
// Tests: go test ./go/leader_election -run Part1, then -run Part2, then
// -run FollowUp; they use miniredis, which expires keys only when a test moves
// its clock
package main

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// Config describes one node of the cluster
type Config struct {
	Cluster    string        // name used in the Redis keys
	ID         string        // unique id of this node
	Addr       string        // host:port this node serves HTTP on, part 2
	LeaseTTL   time.Duration // how long the lease and the heartbeat live without renewal
	RenewEvery time.Duration // how often the node renews them, well below LeaseTTL
}

type Node struct {
	// TODO
}

func NewNode(rdb *redis.Client, cfg Config) *Node {
	return &Node{}
}

// Run heartbeats, tries to become or stay the leader and refreshes what the
// node knows about the cluster every RenewEvery until ctx is done, and from
// part 2 on it also serves HTTP on Addr; it returns without touching Redis and
// drops its connections, so canceling ctx is how the tests simulate a crash
func (n *Node) Run(ctx context.Context) error {
	<-ctx.Done()
	return nil
}

// Resign gives up the lease and the membership, the tests call it after Run
// has returned to simulate a graceful shutdown
func (n *Node) Resign(ctx context.Context) error {
	return nil
}

// IsLeader reports whether this node may act as the leader right now
func (n *Node) IsLeader() bool {
	return false
}

// Leader returns the leader id as last seen by this node, empty if none
func (n *Node) Leader() string {
	return ""
}

// Members returns the sorted ids of live nodes as last seen by this node
func (n *Node) Members() []string {
	return nil
}

// Set stores value under key on every node: any node accepts it, a follower
// forwards it to the leader, and it returns once the write has reached every
// reachable member, part 2
func (n *Node) Set(ctx context.Context, key, value string) error {
	return errors.New("not implemented")
}

// Get returns the value under key from this node's local copy, part 2
func (n *Node) Get(key string) (string, bool) {
	return "", false
}

// Token returns the fencing token of the current term while this node leads
// and zero otherwise, follow-up only
func (n *Node) Token() int64 {
	return 0
}

// ErrStaleToken is returned by Store.Write for a token lower than the highest
// accepted one
var ErrStaleToken = errors.New("stale fencing token")

// Store is the resource only the leader may change, follow-up only
type Store struct {
	// TODO
}

func NewStore() *Store {
	return &Store{}
}

// Write keeps value unless token is lower than a token accepted before
func (s *Store) Write(token int64, value string) error {
	return nil
}

// Value returns the last accepted value
func (s *Store) Value() string {
	return ""
}

func main() {
	// TODO: parse -id, -addr and -redis, run a node until SIGINT or SIGTERM,
	// resign, and log the leader and the members once a second
}
