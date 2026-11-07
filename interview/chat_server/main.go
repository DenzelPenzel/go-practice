// Implement a TCP server using the standard library.
// - Support multiple connected clients.
// - Read a username from the client's first line.
// - Treat subsequent newline-terminated lines as messages.
// - Send each message to every other connected client, identifying its sender.
// - Do not echo messages to the originating client.
// - Remove disconnected clients and release their resources.
// - A broken connection must not terminate the server.
// Keep all state in memory. Persistence, authentication, and TLS are outside the exercise.

// Demonstrate the server using at least three clients.
// Clarify policies for duplicate usernames, oversized messages, and slow readers.

// Follow-up:
// - /join <room>: move into a named room, creating it when necessary.
// - /who: return the usernames in the caller's room.
// - /quit: close the connection.
//
// Each client belongs to one room.
// Ordinary messages reach only the other members of that room.
// Disconnecting must remove room membership.
//
// Clarify the initial room and invalid-command behavior before coding.

package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	maxLineLen    = 4096
	maxNameLen    = 32
	maxClients    = 1000
	sendQueueSize = 64
	nameTimeout   = 30 * time.Second
	writeTimeout  = 10 * time.Second
	defaultRoom   = "general"
	namePrompt    = "welcome! enter your username:\n"
)

type client struct {
	conn   net.Conn
	name   string
	room   string
	outbox chan string
}

func (c *client) enqueue(msg string) bool {
	select {
	case c.outbox <- msg:
		return true
	default:
		return false
	}
}

type server struct {
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	clients map[string]*client
	rooms   map[string]map[*client]struct{}

	slots chan struct{}
	wg    sync.WaitGroup
}

func newServer() *server {
	ctx, cancel := context.WithCancel(context.Background())
	return &server{
		ctx:     ctx,
		cancel:  cancel,
		clients: make(map[string]*client),
		rooms:   make(map[string]map[*client]struct{}),
		slots:   make(chan struct{}, maxClients),
	}
}

func (s *server) Serve(ln net.Listener) {
	context.AfterFunc(s.ctx, func() { ln.Close() })
	for {
		conn, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			log.Printf("accept: %v", err)
			time.Sleep(50 * time.Millisecond)
			continue
		}
		s.serveConn(conn)
	}
}

func (s *server) serveConn(conn net.Conn) {
	select {
	case s.slots <- struct{}{}:
	default:
		conn.SetWriteDeadline(time.Now().Add(time.Second))
		io.WriteString(conn, "error: server is full\n")
		conn.Close()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		<-s.slots
		conn.Close()
		return
	}
	s.wg.Go(func() {
		s.handle(conn)
	})
}

func (s *server) Close() {
	s.mu.Lock()
	s.cancel()
	clear(s.rooms)
	for _, c := range s.clients {
		s.send(c, "* server is shutting down\n")
		s.remove(c, "")
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *server) handle(conn net.Conn) {
	defer func() {
		<-s.slots
	}()

	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 512), maxLineLen)

	c := s.register(conn, sc)
	if c == nil {
		conn.Close()
		return
	}

	s.wg.Go(func() {
		defer conn.Close()
		for msg := range c.outbox {
			c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
			if _, err := io.WriteString(c.conn, msg); err != nil {
				return
			}
		}
	})

	for sc.Scan() {
		// Telnet terminates lines with \r\n
		line := strings.TrimSuffix(sc.Text(), "\r")
		if !s.dispatch(c, line) {
			break
		}
	}

	s.mu.Lock()
	if errors.Is(sc.Err(), bufio.ErrTooLong) {
		s.send(c, fmt.Sprintf("error: line exceeds %d bytes, disconnecting\n", maxLineLen))
	}
	s.remove(c, "")
	s.mu.Unlock()
}

func (s *server) register(conn net.Conn, sc *bufio.Scanner) *client {
	// set the total budget to complete registration
	conn.SetDeadline(time.Now().Add(nameTimeout))
	// remove deadline
	defer conn.SetDeadline(time.Time{})

	stop := context.AfterFunc(s.ctx, func() {
		conn.Close()
	})
	// When register returns nil (timeout, disconnect or write error), stop removes the AfterFunc from s.ctx
	// otherwise it would keep conn referenced until shutdown
	// On success stop has already been called below
	// so this call returns false and does nothing
	defer stop()

	prompt := namePrompt
	for {
		if _, err := io.WriteString(conn, prompt); err != nil {
			return nil
		}
		if !sc.Scan() {
			return nil
		}
		name := strings.TrimSpace(sc.Text())
		if err := validateName(name); err != nil {
			prompt = fmt.Sprintf("error: invalid username: %v, try another:\n", err)
			continue
		}
		s.mu.Lock()
		if _, ok := s.clients[name]; ok {
			s.mu.Unlock()
			prompt = fmt.Sprintf("error: username %q is taken, try another:\n", name)
			continue
		}
		// Once registered, the client is shut down by Close through its outbox, so the AfterFunc must not close conn anymore
		// stop unhooks the AfterFunc and returns false only if ctx is already canceled and conn.Close is already running
		// Close cancels ctx while holding s.mu, which we hold here, so Close either ran before this point or will find the client in s.clients
		if !stop() {
			s.mu.Unlock()
			return nil
		}
		c := &client{conn: conn, name: name, outbox: make(chan string, sendQueueSize)}
		s.clients[name] = c
		s.send(c, fmt.Sprintf("hi %s, you are in #%s\n", name, defaultRoom))
		s.joinRoom(c, defaultRoom)
		s.mu.Unlock()
		return c
	}
}

func (s *server) dispatch(c *client, line string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.clients[c.name] != c {
		return false
	}
	if strings.TrimSpace(line) == "" {
		return true
	}
	if !strings.HasPrefix(line, "/") {
		if strings.TrimSpace(line) != "" {
			s.broadcast(c.room, c, c.name+": "+line+"\n")
		}
		return true
	}

	cmd, arg, _ := strings.Cut(line, " ")
	arg = strings.TrimSpace(arg)

	switch cmd {
	case "/join":
		room := strings.TrimPrefix(strings.TrimSpace(arg), "#")
		if err := validateName(room); err != nil {
			s.send(c, fmt.Sprintf("error: invalid room name: %v\n", err))
		} else if room == c.room {
			s.send(c, "you are already in #"+room+"\n")
		} else {
			s.leaveRoom(c, "")
			s.joinRoom(c, room)
			s.send(c, "you are now in #"+room+"\n")
		}

	case "/who":
		var names []string
		for m := range s.rooms[c.room] {
			names = append(names, m.name)
		}
		slices.Sort(names)
		s.send(c, fmt.Sprintf("users in #%s: %s\n", c.room, strings.Join(names, ", ")))

	case "/quit":
		s.send(c, "bye\n")
		return false

	default:
		s.send(c, fmt.Sprintf("error: unknown command %q, try /join <room>, /who, /quit\n", cmd))
	}

	return true
}

func (s *server) broadcast(room string, from *client, msg string) {
	for m := range s.rooms[room] {
		if m != from {
			s.send(m, msg)
		}
	}
}

func (s *server) send(c *client, msg string) {
	if s.clients[c.name] != c {
		return
	}
	select {
	case c.outbox <- msg:
	default:
		// Closing the connection right away stops the reader and fails the stuck write
		c.conn.Close()
		s.remove(c, " (too slow)")
	}
}

func (s *server) remove(c *client, msg string) {
	if s.clients[c.name] != c {
		return
	}
	delete(s.clients, c.name)
	s.leaveRoom(c, msg)
	close(c.outbox)
}

func (s *server) leaveRoom(c *client, suffix string) {
	delete(s.rooms[c.room], c)
	if len(s.rooms[c.room]) == 0 {
		delete(s.rooms, c.room)
	}
	s.broadcast(c.room, c, fmt.Sprintf("* %s left #%s%s\n", c.name, c.room, suffix))

}

func (s *server) joinRoom(c *client, room string) {
	s.broadcast(room, c, fmt.Sprintf("* %s joined #%s\n", c.name, room))
	if s.rooms[room] == nil {
		s.rooms[room] = make(map[*client]struct{})
	}
	s.rooms[room][c] = struct{}{}
	c.room = room
}

func main() {
	addr := flag.String("addr", ":9000", "address to lis on")
	flag.Parse()

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening on %s", ln.Addr())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := newServer()
	go srv.Serve(ln)

	<-ctx.Done()
	log.Print("shutting down")
	srv.Close()
}
