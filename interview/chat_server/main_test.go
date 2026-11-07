package main

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

type testClient struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
}

func newTestClient(t *testing.T, conn net.Conn) *testClient {
	t.Cleanup(func() { conn.Close() })
	return &testClient{t: t, conn: conn, r: bufio.NewReader(conn)}
}

func connect(t *testing.T, addr string) *testClient {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	return newTestClient(t, conn)
}

func dial(t *testing.T, addr, name string) *testClient {
	t.Helper()
	c := connect(t, addr)
	c.login(name)
	return c
}

func (c *testClient) login(name string) {
	c.t.Helper()
	c.expect(strings.TrimSuffix(namePrompt, "\n"))
	c.send(name)
	c.expect(fmt.Sprintf("hi %s, you are in #general", name))
}

func (c *testClient) send(line string) {
	c.t.Helper()
	c.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := fmt.Fprintf(c.conn, "%s\n", line); err != nil {
		c.t.Fatalf("send %q: %v", line, err)
	}
}

func (c *testClient) readLine() string {
	c.t.Helper()
	c.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	line, err := c.r.ReadString('\n')
	if err != nil {
		c.t.Fatalf("read: %v", err)
	}
	return strings.TrimSuffix(line, "\n")
}

func (c *testClient) expect(want string) {
	c.t.Helper()
	if got := c.readLine(); got != want {
		c.t.Fatalf("got %q, want %q", got, want)
	}
}

func (c *testClient) expectDisconnected() {
	c.t.Helper()
	c.conn.SetReadDeadline(time.Now().Add(2 * time.Second))

	for {
		_, err := c.r.ReadString('\n')
		if errors.Is(err, os.ErrDeadlineExceeded) {
			c.t.Fatal("connection is still open")
		}
		if err != nil {
			return
		}
	}
}

func startServer(t *testing.T) (*server, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := newServer()
	done := make(chan struct{})

	go func() {
		srv.Serve(ln)
		close(done)
	}()

	t.Cleanup(func() {
		srv.Close()
		<-done
	})
	return srv, ln.Addr().String()
}

func joinThree(t *testing.T, addr string) (alice, bob, carl *testClient) {
	t.Helper()
	alice = dial(t, addr, "alice")
	bob = dial(t, addr, "bob")
	alice.expect("* bob joined #general")
	carl = dial(t, addr, "carol")
	alice.expect("* carol joined #general")
	bob.expect("* carol joined #general")
	return alice, bob, carl
}

func TestBroadcastToOthers(t *testing.T) {
	_, addr := startServer(t)
	alice, bob, carl := joinThree(t, addr)

	alice.send("hello")
	bob.expect("alice: hello")
	carl.expect("alice: hello")

	alice.send("/who")
	alice.expect("users in #general: alice, bob, carol")

	carl.send("hi from carol")
	alice.expect("carol: hi from carol")
	bob.expect("carol: hi from carol")
}

func TestRooms(t *testing.T) {
	srv, addr := startServer(t)
	alice, bob, carl := joinThree(t, addr)

	bob.send("/join games")
	bob.expect("you are now in #games")
	alice.expect("* bob left #general")
	carl.expect("* bob left #general")

	carl.send("/join #games")
	carl.expect("you are now in #games")
	alice.expect("* carol left #general")
	bob.expect("* carol joined #games")

	bob.send("gg")
	carl.expect("bob: gg")
	alice.send("anyone here?")

	// Each /who reply is the next line, so nothing leaked across rooms
	alice.send("/who")
	alice.expect("users in #general: alice")
	carl.send("/who")
	carl.expect("users in #games: bob, carol")

	carl.send("/join games")
	carl.expect("you are already in #games")

	carl.send("/join")
	carl.expect("error: invalid room name: must be 1-32 bytes")

	carl.send("/dance")
	carl.expect(`error: unknown command "/dance", try /join <room>, /who, /quit`)

	bob.send("/join general")
	bob.expect("you are now in #general")
	carl.expect("* bob left #games")
	alice.expect("* bob joined #general")
	carl.send("/join general")
	carl.expect("you are now in #general")

	srv.mu.Lock()
	_, ok := srv.rooms["games"]
	srv.mu.Unlock()
	if ok {
		t.Fatal("empty room #games was not deleted")
	}

}

func TestDisconnectRemovesClient(t *testing.T) {
	_, addr := startServer(t)
	alice, bob, carol := joinThree(t, addr)

	// An abrupt close must not affect anyone else
	carol.conn.Close()
	alice.expect("* carol left #general")
	bob.expect("* carol left #general")

	alice.send("still here?")
	bob.expect("alice: still here?")

	bob.send("/quit")
	bob.expect("bye")
	bob.expectDisconnected()
	alice.expect("* bob left #general")

	alice.send("/who")
	alice.expect("users in #general: alice")
}

func TestDuplicateUsername(t *testing.T) {
	_, addr := startServer(t)
	alice := dial(t, addr, "alice")

	c := connect(t, addr)
	c.expect(strings.TrimSuffix(namePrompt, "\n"))
	c.send("alice")
	c.expect(`error: username "alice" is taken, try another:`)
	c.send("bad name")
	c.expect("error: invalid username: only letters, digits, '_' and '-' are allowed, try another:")
	c.send("alice2")
	c.expect("hi alice2, you are in #general")
	alice.expect("* alice2 joined #general")
}

func TestOversizedLineDisconnects(t *testing.T) {
	_, addr := startServer(t)
	alice, bob, carol := joinThree(t, addr)

	carol.send(strings.Repeat("x", maxLineLen+1))
	carol.expectDisconnected()
	alice.expect("* carol left #general")
	bob.expect("* carol left #general")

	alice.send("ok")
	bob.expect("alice: ok")
}
