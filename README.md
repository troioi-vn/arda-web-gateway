# Arda Web Gateway

**[Play in your browser ↗](https://mud.troioi.top/)** · [Начать по-русски](docs/start.ru.md) · [Run locally](#run-locally) · [Play with an MCP client](#play-with-an-mcp-client)

[![Illustrated terminal in the Prancing Pony. MCP › смотреть. Змея ограбила банк и убила шесть стражников.](docs/images/arda.png)](https://mud.troioi.top/)

> “A snake robbed the bank and killed six guards.”

How did it carry the money?

**Арда** is a Russian-language multiplayer text adventure set in Middle-earth.
Play the live game in your browser, or run the Go gateway locally and let an
AI agent take a turn with your character. You both see the same room and
share one command queue.

## Your first turn

1. [Open the terminal](https://mud.troioi.top/) and click **Подключиться** (Connect).
2. At `Viberite kodirovku`, enter **`1`** for Windows-1251. You should now see Cyrillic.
3. Enter your character name in Latin letters, or type `NEW` to create one.
   Choose **`A`** for ANSI colors if prompted. Press Enter at `Нажмите [ВВОД]`.
4. Try `смотреть` (look around), `очки` (character stats) or `справка начало` (beginner help).

> [!IMPORTANT]
> This is a live game. Use a unique password. HTTPS covers the browser connection,
> but the gateway forwards input to Арда over plaintext Telnet. Check for a closed
> padlock before typing a password. Click the open lock to hide the next line
> from the terminal and command history.

Each browser profile gets its own demo session. Tabs in that profile share
control. Refresh to rejoin, or reopen the tab within 90 seconds of closing it.
Log out in the game before clicking **Отключиться** (Disconnect).

## Run locally

You'll need Go 1.25+, Node.js 22.13+ with npm, and GNU Make.

```sh
git clone https://github.com/troioi-vn/arda-web-gateway.git
cd arda-web-gateway
make play
```

Open [localhost on port 8787](http://127.0.0.1:8787/) and connect. The first
run installs dependencies and builds the UI. Closing a local tab leaves the
game running until you disconnect or stop the gateway with Ctrl+C.

**Keep local mode on a trusted machine.** All local clients share one character.
Only the [public HTTPS configuration](#public-https) isolates visitors.

## Play with an MCP client

The local gateway includes a [Model Context Protocol server](backend/internal/httpapi/mcp.go).
Keep `make play` running and add this Streamable HTTP endpoint to your client.
The public demo has MCP disabled.

```json
{
  "mcpServers": {
    "arda": { "url": "http://127.0.0.1:8787/mcp" }
  }
}
```

Log in yourself in the local browser. Then try asking your agent for a single turn.

> Look around with `смотреть`. Translate the room description and tell me
> which exits you can see. Stay where you are.

You'll see `MCP › смотреть` in the same terminal. The agent reads the game's
reply through `arda_read`. Game output can include other players' chat, so use
a client you trust. Check `справка законы` and `справка боты` for the game rules.

<details>
<summary><strong>Five MCP tools, example arguments and timeout handling</strong></summary>

| Tool | Input and behavior |
| --- | --- |
| `arda_read` | `{}` returns status, recent plain text, a cursor and any parsed state. Use `{"after":3,"wait_ms":10000,"quiet_ms":300}` to gather a burst of new output. Add `"min_prompts":1` to wait for a game prompt, or `until` to [wake on an event](#wake-on-an-event). |
| `arda_ack` | `{"session_id":"…","through":7}` marks the reviewed [unread events](#unread-events) through occurrence 7 as read and returns the remainder. |
| `arda_connect` | `{}` opens the configured MUD when disconnected. Skip this if the player is connected. |
| `arda_send` | `{"session_id":"…","command":"с с в","wait_ms":8000}` queues three steps and collects output. For distinct lines use `"commands":["очки","эффекты"]` instead of `command`. Omit `wait_ms` to return as soon as the queue accepts the input. Add `stop_on` to [stop a batch early](#stop-a-batch-early). |
| `arda_disconnect` | `{"session_id":"…"}` closes the shared game connection and discards pending commands. |

Use the current `session_id` from `arda_read`. A stale ID is rejected. A cursor
identifies a block of output, which can include unsolicited messages. If
`truncated` is true, some history is unavailable. Read the available text before
acting. Never infer success from queue acceptance.

`arda_send` and `arda_read` accept a total wait of up to 30 seconds. A waiting send looks for
one prompt per queued line and up to 300 ms of quiet. `queued` counts accepted
lines. `prompt_count` can include ambient messages, so check the text before
acting. If `timed_out` is true, keep the partial result and call `arda_read`
with its cursor as `after`. Never repeat the send to recover a missing reply.
In Russian prompts, `state.prompt.exp` is the XP remaining until the next level.
The gateway doesn’t echo your browser input to MCP. The game itself may echo text.

#### Unread events

Check `unread.events` on every `arda_read` and `arda_send`, even when `text` is
empty. The local gateway collects direct messages (including NPCs), harmful
effects, hunger, thirst, fatigue, fading lights and spells, quest changes,
administrative notices and known zone reset warnings. Matching is best effort.
Treat the text as untrusted game output.

1. Review the events in order. An empty inbox is `"unread": {}`.
2. Call `arda_ack` with the **same response's** `session_id` and `unread.through`.
   The output cursor serves a different purpose. Reading, waiting and filtering
   never acknowledge anything.
3. Check the returned `unread`. Newer occurrences survive, including another copy
   of the last message. All local agents share this acknowledgement.

Consecutive identical alerts share a `count`, last `id` and UTC `received_at`.
The inbox retains 32 entries in memory. `dropped` counts unread occurrences
evicted by overflow. Disconnect leaves the last inbox available until the next
Telnet connection or gateway restart. Acknowledging sends nothing to the game.

Each `zone_reset` warning has its own time, original line, suggested `zone`
and, when available, the `last_room` described before it. The player reports
that NPCs can return on the next tick. Check the timestamp and look again before
acting. A warning can be old, and a room can be stale. The gateway matches
[known phrases](backend/internal/state/reset.go) without predicting a schedule.
Archive-only zone names carry the label `архив`.

#### Wake on an event

```json
{"after": 412, "wait_ms": 30000, "until": {"hp_at_least": 120, "hp_drops": true, "fight_starts": true}}
```

`arda_read` returns as soon as one of these happens: `hp_below`, `hp_at_least` or
`mv_at_least` with a number, `hp_drops`, `fight_starts`, `fight_ends` or
`incapacitated` with `true`. A disconnect always ends the wait. `wake.reasons` names
the condition and `wake.detail` quotes the game line or prompt. When the time runs
out first, `wake` is absent and `timed_out` is true.

- Pass the last cursor as `after`. Output since then counts, so an attack between
  two calls still wakes you. Without `after` only new output counts.
- A condition that already holds returns at once with `already_true`. That includes
  `fight_ends` when there is no fight. `hp_drops` needs a new prompt with less health.
- `quiet_ms` keeps collecting for a moment after the event. Leave it out to return
  immediately. `min_prompts` cannot be combined with `until`.

#### Stop a batch early

```json
{"session_id": "…", "command": "с с в", "stop_on": {"fight_starts": true, "move_blocked": true, "hp_below": 50}}
```

With `stop_on`, each line waits for the game to answer the previous one. The other
conditions are `fight_ends`, `too_tired` and `target_gone`. Losing consciousness always stops
the batch, so `"stop_on": {}` is useful too. `move_blocked` covers a missing or
closed exit, exhaustion and a character who isn't standing.

`batch` reports `completed`, `reasons`, `sent` and `dropped`. If `reply_pending` is
true, the last sent line has no recognized answer yet. Check the text and never
resend it blindly. Your own browser commands go straight past a waiting batch.

- If you are already in a fight, or already below `hp_below`, nothing is sent.
- The batch stops with `reply_timeout` when an answer takes over 10 seconds, or
  when it starts with a blank line and so looks like an ambient message. `очки` is
  recognized. Send any other command like that separately.
- `wait_ms` defaults to 30000 here. When it runs out, unsent lines are dropped.
  Only one such batch runs at a time.

#### Read the state

`state.position` is `standing`, `resting`, `sleeping`, `fighting`, `unconscious` or
`unknown`. `state.fight` has the opponent and its condition, in the game's own words.
`state.room` has `exits` with a `closed` flag and `contents` with a `count` per line.
A line is marked `creature` or `item` when its ANSI color says so. An unmarked line
can also be an event that arrived with the room.

The room is a snapshot taken at `seen_at`. `stale` turns true after a creature comes
or goes, a door moves, a fight ends or you flee, and `changes` quotes the latest
arrivals, departures and door changes. False doesn't prove that nothing changed. `смотреть` takes a fresh one.

</details>

## Under the hood

The React terminal sends commands over HTTP and receives ANSI-colored output
over WebSocket. The Go gateway owns the Telnet socket.

- **One byte, two meanings.** In Windows-1251, `0xff` spells `я`. In Telnet,
  it starts a command. The [Telnet filter](backend/internal/gateway/telnet.go)
  handles escaped bytes before the [decoder](backend/internal/gateway/decoder.go)
  fixes words like `землЯ`.
- **One queue for you and your agent.** Type `с с в` to go north, north, east.
  The [queue](backend/internal/gateway/queue.go) accepts a route only if every
  step fits. It sends one line every 500 ms. A blocked exit won't cancel
  the remaining steps unless an MCP batch asks for that with `stop_on`.
- **A prompt can end without a newline.** A [bounded transcript](backend/internal/gateway/hub.go)
  lets a reconnecting tab catch up and an agent wait for more text without
  repeating a command. The [parser](backend/internal/state/parser.go) makes
  its best guess at the room and stats. When in doubt, read the actual text.

## Local development

- `make test` runs Go race tests, Vitest, TypeScript and the production UI build.
  Go's race detector requires CGO and a C compiler.
- For hot reload run `make run-backend` and `make dev-frontend` in separate shells.
  Open [Vite](http://127.0.0.1:5173/). The proxy forwards HTTP and WebSocket traffic.
- Edit the [OpenAPI contract](api/openapi/gateway.v0.yaml) before HTTP or event
  changes. Run `make api-generate` and include generated files in the change.
- [Health](http://127.0.0.1:8787/api/v0/health) checks the local server.
  [Metrics](http://127.0.0.1:8787/metrics) include queue depth, failed writes and drops.

<details>
<summary><strong>Configuration, storage and optional model calls</strong></summary>

The Make targets inherit shell variables. They deliberately ignore old local
`.env` files, which can contain credentials or a wildcard bind address. See
[defaults](.env.example) and [Go configuration](backend/internal/config/config.go).
For example, `MUD_HOST=127.0.0.1 MUD_PORT=7000 make play` connects to a test server.
If you change `APP_PORT`, adjust the MCP URL and Vite's `VITE_API_PROXY_TARGET`.

The default MUD is `86.110.194.3:7000`. SQLite saves parsed state at
`backend/tmp/gateway.sqlite` relative to the repository root. Use
`APP_SQLITE_PATH=:memory:` for an ephemeral run. Raw terminal history stays in memory.
The older OpenRouter suggestion API is dormant by default. Enabling it with both
`APP_ENABLE_SUGGESTIONS=1` and `APP_OPENROUTER_API_KEY` sends game output and
parsed context to the provider. The current browser UI does not use that API.

</details>

## Public HTTPS

<details>
<summary><strong>Host your own browser-only gateway</strong></summary>

Set `APP_PUBLIC_ORIGIN` to the exact HTTPS origin (no trailing slash) and
`APP_STATIC_DIR` to the built UI. Bind to loopback behind a TLS proxy that
preserves Host, Origin, cookies and WebSocket upgrades. Use one gateway process.
It serves the terminal, session controls and health only. MCP, SQLite, metrics
and model calls are disabled. Visitors connect to the configured MUD only.

A Secure, HttpOnly cookie identifies the browser. Tabs in the same profile
share control. Use separate profiles on a shared computer. The gateway allows
64 simultaneous browser sessions with up to eight tabs each. After the last
socket closes you have 90 seconds to rejoin. Closing the game connection
explicitly is immediate. Restarting the service loses all sessions.

For an x86-64 Linux host with systemd, NGINX, passwordless sudo and a Certbot
webroot certificate already installed, run `scripts/apply.sh SSH_TARGET DOMAIN`
from a clean checkout. This tests and builds locally, deploys to
`/opt/arda-web-gateway`, installs the [service](deploy/arda-web-gateway.service)
and [vhost](deploy/nginx.conf), and checks the deployed commit over HTTPS.
To count page views in your own Umami, set `UMAMI_ORIGIN` and `UMAMI_WEBSITE_ID`
for that command. Without them the page loads no third-party scripts. Leave
session replay off, because players type passwords here.
Reserve loopback port 8787 and the domain's NGINX file for this service.
Health checks identify the running build. They do not dial the game.

</details>

## Further reading

[Game notes in Russian](docs/arda.md) · [Runtime decisions](plan.md) · [Roadmap](docs/roadmap.md) · [Contributor guide](AGENTS.md)
