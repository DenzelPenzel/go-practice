# Discord interview tasks

Reported Discord interview questions, collected on 2026-11-03 from public aggregators and forums.
Every statement below is a short restatement in my own words, not the original text, so open the source link for the full wording.
Several sources are paywalled or only show a one-line teaser; such tasks are marked accordingly.

| # | Task | Kind | Role / round | In this repo |
|---|------|------|--------------|--------------|
| 1 | [Chat server: single room, then rooms and commands](#1-chat-server-single-room-then-rooms-and-commands) | coding | SWE, phone screen / onsite | `chat_server` |
| 2 | [Discord-like TCP chat server with history, reconnection and persistence](#2-discord-like-tcp-chat-server-with-history-reconnection-and-persistence) | coding + design | SWE, onsite | - |
| 3 | [AI-assisted chat server round](#3-ai-assisted-chat-server-round) | process | SWE new grad, onsite | - |
| 4 | [Other chat server variants](#4-other-chat-server-variants) | coding | SWE | - |
| 5 | [User sessionization from an event stream](#5-user-sessionization-from-an-event-stream) | coding | SWE Senior+ | `sessionize` |
| 6 | [Game metadata lookups](#6-game-metadata-lookups) | coding | Data Engineer | - |
| 7 | [Packet status bit stream parsing](#7-packet-status-bit-stream-parsing) | coding | SWE | - |
| 8 | [Swear word detector](#8-swear-word-detector) | coding | SWE | - |
| 9 | [Words present in exactly one message](#9-words-present-in-exactly-one-message) | coding | Data Scientist | - |
| 10 | [Count a character, case-insensitive](#10-count-a-character-case-insensitive) | coding | Data Scientist | - |
| 11 | [Leader election with Redis leases](#11-leader-election-with-redis-leases) | design | SWE | - |
| 12 | [Local leader-follower system](#12-local-leader-follower-system) | practical coding | SWE Senior+, technical screen | - |
| 13 | [Video call analytics tables](#13-video-call-analytics-tables) | data modeling + SQL | Data Engineer, onsite | - |
| 14 | [Slack-like chat system](#14-slack-like-chat-system) | system design | SWE | - |
| 15 | [Other system design prompts](#15-other-system-design-prompts) | system design | SWE | - |
| 16 | [CPU spike incident](#16-cpu-spike-incident) | debugging / on-call | SWE | - |
| 17 | [Other rounds](#17-other-rounds) | mixed | SWE | - |

---

## Coding: chat server family

### 1. Chat server: single room, then rooms and commands

Source: [PracHub, asyncio chat server](https://prachub.com/interview-questions/implement-an-asyncio-based-chat-server), [crackmlinterview, Design a Chat Server](https://crackmlinterview.com/problems/3b7cc67f-46e1-42f9-83c4-d65434922786/design-a-chat-server) (teaser only).
The original asks for Python `asyncio`; the same task in Go lives in `chat_server`.

Part 1, one global room:
- Line-based TCP protocol, standard library only, about a thousand concurrent clients, state in memory.
- The first line a client sends is its username, every later line is a message.
- Each message goes to all other clients as `<username>: <message>`, never back to the sender.
- A client that disconnects mid-line or sends garbage must not crash the server or disturb others, and its resources are released.

Part 2, rooms and commands:
- A line starting with `/` is a command.
- `/join <room>` moves the caller into a room, creating it if needed; a user is in exactly one room and messages stay inside it.
- `/who` lists the users in the caller's room, visible only to the caller.
- `/quit` disconnects cleanly.
- The client-to-room and room-to-members mappings must stay consistent on every exit path.

Questions to clarify first: exact message framing and how server notices look, duplicate usernames, slow clients, unknown commands, maximum line length, goodbye on `/quit` and leave notices.

Reported follow-ups: scaling across processes with pub/sub, a client with a full socket buffer, graceful shutdown on `SIGTERM`, memory bounds and abuse limits such as line length, room and user caps, rate limiting.

### 2. Discord-like TCP chat server with history, reconnection and persistence

Source: [PracHub, Design a TCP Discord-like chat server](https://prachub.com/interview-questions/design-a-tcp-discord-like-chat-server), [crackmlinterview](https://crackmlinterview.com/problems/5063018b-fede-41c0-a27b-e49368cc4d31/build-a-discord-like-tcp-chat-server-with-slash-commands-roo) (teaser only), [new grad report](https://prachub.com/interview-experiences/discord-new-grad-software-engineer-interview-experience-cut-after-one-ai-assisted-chat-server-round).
Reported as recently as July 2026, tested with PuTTY or telnet.

- Commands: `/help`, `/nick <name>`, `/users` (current room or global), `/quit`.
- Rooms can be created, joined and listed; a message in a room reaches everyone in it.
- A client that drops and comes back can rejoin its previous rooms, and the candidate decides how a returning client is identified.
- Joining a room shows its last 10 messages.
- Users, rooms, membership and messages survive a server restart.
- Keep scalability in mind and explain how to go beyond one process or host.
- Be ready to explain the protocol, data model, components, concurrency, durability and scaling choices.

### 3. AI-assisted chat server round

Source: [PracHub, AI-assisted coding workflow](https://prachub.com/interview-questions/demonstrate-effective-ai-assisted-coding-workflow).

- An AI assistant is allowed and the task is large, for example the chat server from task 2.
- The interviewer then asks why the prompt was written that way, whether the chosen libraries fit, whether you agree with what the assistant designed or added, how you would test it, and how you would extend it with AI while still verifying correctness.
- The point is to show your own judgment and ownership of the code; the reported candidate was cut for presenting unreviewed generated code.
- The AI policy differs per round, so confirm it with the recruiter.

### 4. Other chat server variants

Sources: [Glassdoor question](https://www.glassdoor.com/Interview/Build-chat-server-handling-multiple-TCP-clients-QTN_8315782.htm) (title only, page returned 403), [Aced](https://www.aced.io/blog/discord-interview-process), [Blind](https://www.teamblind.com/post/discord-interviews-qtmxdsyn).

- A chat server that handles several TCP clients, built with sockets and threads.
- A chat server that several telnet or netcat clients connect to and talk through.
- The same chat program over UDP: no connections, so presence, ordering and delivery have to be handled by the protocol.
- A chat service in a language of your choice.
- Format reported on Blind: you start with a simplified version and the interviewer adds requirements after each part; searching is allowed for documentation and syntax only.

## Coding: data and strings

### 5. User sessionization from an event stream

Source: [PracHub](https://prachub.com/interview-questions/implement-user-sessionization-from-event-stream). Local version: `sessionize`.

- Input is NDJSON `send_message` events with `timestamp`, `user_id` and `channel_id`, sorted by time, up to 200k lines.
- A session is a run of one user's events where each gap is at most 30 minutes, inclusive.
- Before handling an event at time T, emit every open session whose last event plus 30 minutes is earlier than T; sessions that close together are emitted by ascending `user_id`.
- Each emitted session has `user_id`, start and end timestamps, `messages_sent`, `top_channel_id` and its message count, with ties broken by the smallest `channel_id`.
- Sessions still open after the last event are not emitted.

Differences from the local statement: the local one asks to clarify channel tie-breaking and idle-input behavior, while the PracHub version fixes both rules (smallest `channel_id`, no flush at the end).

### 6. Game metadata lookups

Source: [PracHub](https://prachub.com/interview-questions/implement-game-metadata-lookups), crackmlinterview lists it as "Python Queries on a List of Game Dictionaries" and "Python Data Structure Design for Game Metadata and Related Discord Servers".

- Store games in memory: name, release date, platforms, genre, publisher, optional country and related Discord servers.
- `get_genre(game)` returns the genre or nothing.
- `get_games(genre)` returns the games of that genre.
- `get_most_available_games()` returns every game with the largest number of distinct platforms.
- `get_available_games(n)` returns every game with exactly `n` distinct platforms.
- Name and genre lookups ignore case, platform lists may contain duplicates, ties return all games, results keep the original names and the input order.
- Up to 100k games and 100k queries, so build indexes instead of scanning per query.

### 7. Packet status bit stream parsing

Source: [crackmlinterview](https://crackmlinterview.com/problems/b05b611b-1372-44fc-9ebd-193f84d23dcc/packet-format-and-parsing) (paywalled, teaser only), last reported July 2026.

- Decode a binary bit stream that encodes the delivery status of network packets and report the status of each packet in order.
- The exact bit layout is not public; expect questions about bit-level reads, byte order, truncated input and validation.

### 8. Swear word detector

Source: [Blind](https://www.teamblind.com/post/discord-interviews-qtmxdsyn), [Aced](https://www.aced.io/blog/discord-interview-process).

- Detect whether words of a message appear in a dictionary of banned words, with a trie as the expected structure.
- A related prompt asks to check whether one word contains another.
- Natural extensions: masking matches, case folding, many patterns at once (Aho-Corasick), evasion through spacing, leetspeak or look-alike Unicode.

### 9. Words present in exactly one message

Source: [PracHub](https://prachub.com/interview-questions/return-words-present-in-exactly-one-message), crackmlinterview lists it as "Unique Words Between Two Messages".

- `unique_string(msg1, msg2)` returns the words that occur in only one of the two messages, each once, in any order.
- Agree on tokenization, punctuation and case rules first, and handle repeated words, identical messages and empty input.

### 10. Count a character, case-insensitive

Source: [PracHub, Discord questions](https://prachub.com/companies/discord), [crackmlinterview](https://crackmlinterview.com/company/discord). Only the title is public.

- Count how many times a character occurs in a string, ignoring case.

## Distributed systems

### 11. Leader election with Redis leases

Source: [PracHub](https://prachub.com/interview-questions/design-leader-election-using-redis-leases).

- Up to about 50 identical stateless instances, and exactly one of them must run a singleton job such as a scheduler or a single queue consumer.
- Coordinate through one primary Redis endpoint; any Redis feature is allowed.
- Cover election, failover in bounded time, lease renewal, split brain, a crashed leader holding the lease, clock skew, network hiccups and GC pauses.
- No leader for a short time is acceptable, two leaders doing conflicting work never is, and wall clocks are not synchronized.
- Deliver the protocol, the Redis keys with values and TTLs, edge-case behavior, metrics, and what happens when Redis is down.
- Expected depth: `SET NX PX`, compare-and-renew and compare-and-delete in Lua, the difference between a failed renew and an unreachable Redis, fencing tokens, TTL sizing, and why Redis is not a consensus system.
- Reported follow-ups: a GC pause between the check and the write, async replica failover losing the lock, Redlock versus fencing, leadership flapping.

### 12. Local leader-follower system

Source: [PracHub, Design a Local Leader Election System](https://prachub.com/interview-questions/design-a-local-leader-election-system), [crackmlinterview](https://crackmlinterview.com/problems/35a74700-2cc6-4563-954c-88e21b7c2525/implement-a-leader-follower-distributed-system-with-membersh) (teaser only, described as practical pair programming).

- Run several local processes that form a cluster, and every node must know who the current leader is.
- Covers membership, failure detection, failover and leader election.
- The PracHub prep plan suggests building it on etcd leases.
- Full requirements are not public.

## Data modeling and SQL

### 13. Video call analytics tables

Source: [PracHub](https://prachub.com/interview-questions/design-video-call-analytics-tables), crackmlinterview lists the two SQL parts as separate questions.

- Video call activity comes from both client and server logs.
- Model raw events, cleaned facts and user and country dimensions, with call id, user id, country, duration, joins, rejoins and event time; a call has many users and many raw events.
- SQL 1: number of video calls per country per calendar day.
- SQL 2: for every day in the data, calls per country over trailing 7, 14 and 30 day windows ending that day.
- State how a call with users from several countries is counted, and how duplicates between client and server logs are removed.

## System design

### 14. Slack-like chat system

Source: [PracHub](https://prachub.com/interview-questions/design-slack-like-chat-system).

- Workspaces with public and private channels, announcement channels with 100k+ members, 1:1 and group DMs.
- Unlimited history with scroll-back, real-time delivery, edit and delete.
- Discuss APIs, data model, storage and sharding, history pagination, WebSocket and pub/sub delivery, write versus read fan-out by channel size, per-conversation ordering, read-your-writes, search, hot channels.

### 15. Other system design prompts

Sources: [Blind](https://www.teamblind.com/post/Anyone-here-interviewed-with-Discord-vUzqq32w), [PracHub guide](https://prachub.com/interview-guide/discord-software-engineer-interview-questions-guide-2026), [Aced](https://www.aced.io/blog/discord-interview-process), [TechPrep](https://www.techprep.app/blog/discord-interview-process).

- Game lobby.
- Matchmaking by skill tier, latency and growing wait time.
- Message storage: partition keys, ordering, indexes, keyset pagination instead of `OFFSET`.
- Real-time recommendations for users joining new servers.
- Notifications and presence.
- URL shortener.

## Debugging and other rounds

### 16. CPU spike incident

Source: [PracHub](https://prachub.com/interview-questions/debug-and-mitigate-a-cpu-spike-incident).

- You are on call, CPU on a backend service jumps and stays high, and the interviewer hands you any dashboard, log, trace or deploy history you ask for.
- Walk through immediate mitigation, triage questions and signals, narrowing hypotheses to a root cause, then fix, verification and regression prevention.
- Assume Kubernetes or autoscaled VMs behind a load balancer with central logs and metrics.

### 17. Other rounds

Sources: [Blind](https://www.teamblind.com/post/Anyone-here-interviewed-with-Discord-vUzqq32w), [PracHub, Discord questions](https://prachub.com/companies/discord).

- Pair bug fixing on an existing codebase.
- SRE-style troubleshooting, such as root-causing dropped socket connections.
- Fundamentals deep dives: database experience and concurrency debugging, C++ memory alignment and ABI stability.
- Project deep dive and several culture rounds.

---

## Follow-up ideas for `chat_server`

These come from the reported variants above plus my own ideas; only the first group was actually reported.

Reported:
- `/nick` rename, `/help`, room listing.
- Last N messages on join.
- Reconnect and rejoin previous rooms.
- Persistence across restarts.
- Scaling beyond one process.
- Slow clients, graceful shutdown, line, room and user limits, rate limiting.

Not reported, but natural next steps:
- Rate limit or slowmode per user and per room with a token bucket.
- Profanity filter on messages, see task 8.
- Direct messages with `/msg <user> <text>`.
- Membership in several rooms at once, as in IRC.
- Length-prefixed binary frames instead of lines.
- The same server over UDP.
- Presence and typing indicators, where dropping old updates is fine.
- Application-level heartbeat and idle timeout for half-open connections.
- Moderation commands such as `/kick` and `/mute` with room owners.
- Metrics: connected clients, rooms, kicked slow readers, queue depth.
- Emitting `send_message` events in the `sessionize` input format, without message text for privacy.

Weak spots of the current solution an interviewer may poke at:
- One global mutex for all rooms.
- Broadcast is O(room size) under that mutex.
- Terminal escape sequences inside messages.
- Look-alike Unicode and case-only differences in usernames.
- The username doubling as the client identity, which complicates `/nick` and reconnect.

## Sources

- [PracHub, Discord questions](https://prachub.com/companies/discord)
- [PracHub, Discord SWE guide 2026](https://prachub.com/interview-guide/discord-software-engineer-interview-questions-guide-2026)
- [crackmlinterview, Discord questions](https://crackmlinterview.com/company/discord)
- [Blind, discord interviews](https://www.teamblind.com/post/discord-interviews-qtmxdsyn)
- [Blind, Anyone here interviewed with Discord?](https://www.teamblind.com/post/Anyone-here-interviewed-with-Discord-vUzqq32w)
- [Aced, Discord interview process](https://www.aced.io/blog/discord-interview-process)
- [DesignGurus, Discord interview round by round](https://www.designgurus.io/answers/detail/what-is-the-discord-interview-process-like-round-by-round)
- [TechPrep, Discord interview process](https://www.techprep.app/blog/discord-interview-process)
