# Arda Web Gateway

**[Play in your browser ↗](https://mud.troioi.top/)** · [Начать по-русски](docs/start.ru.md) · [Invite a copilot](#invite-a-copilot) · [Run it yourself](#run-it-yourself)

[![Illustrated terminal in the Prancing Pony. MCP › смотреть. Змея ограбила банк и убила шесть стражников.](docs/images/arda.png)](https://mud.troioi.top/)

> “A snake robbed the bank and killed six guards.”

How did it carry the money?

**Арда** is a Russian-language multiplayer text adventure set in Middle-earth.
This gateway puts the live game in a browser tab. You can also invite an AI
agent as a copilot: it sees the same room, can send commands, and you watch
every one of them in your terminal.

## Your first turn

1. [Open the terminal](https://mud.troioi.top/) and click **Подключиться** (Connect).
2. At `Viberite kodirovku`, enter **`1`** for Windows-1251. You should now see Cyrillic.
3. Enter your character name in Latin letters, or type `NEW` to create one.
   If the game stops at a picture after your password, it is waiting for a color
   choice: enter **`A`** for ANSI colors. Press Enter at `Нажмите [ВВОД]`.
4. Try `смотреть` (look around), `очки` (character stats) or `справка начало` (beginner help).

> [!IMPORTANT]
> This is a live game with other people in it. Use a unique password. HTTPS covers
> the browser connection, but the gateway forwards input to Арда over plaintext
> Telnet. Check for a closed padlock before typing a password. Click the open lock
> to hide the next line from the terminal and command history.

Each browser profile gets its own session, and tabs in that profile share it.
Refresh to rejoin, or reopen the tab within 90 seconds of closing it.
Log out in the game before clicking **Отключиться** (Disconnect).

## Invite a copilot

You play. The copilot is connected to the same session through
[MCP](https://modelcontextprotocol.io/), reads the same output, warns you, explains
or translates, and sends a command when that helps.

1. Open the terminal and click **Подключить копайлота**. The game connects by itself.
   Already playing? The button is **Копайлот** at the top.
2. Copy the message and paste it to your agent, for example Claude Code. Its link opens
   [instructions written for the agent](https://mud.troioi.top/copilot).
3. The agent logs in, or creates a character with you. If it has no password,
   type yours in the terminal and keep it out of the chat.
4. Ask for something small first.

> Look around with `смотреть`. Translate the room description and tell me
> which exits you can see. Stay where you are.

You'll see `MCP › смотреть` in your terminal. A password from the agent shows
only as `MCP › [скрытая строка]`. What you type privately stays hidden from it. Disconnect the copilot from
the same panel whenever you like. Its unsent commands are dropped.

**The link is a key to your character.** Give it only to your own agent. It works
for two hours and opens your session alone. A new link replaces the old one.
The secret part follows `#`, so browsers never send it in a web address. The agent
has to pass it in an `Authorization` header. MCP clients that can't set a header
won't connect, but any agent with a terminal can use `curl`.

If you close the tab, the copilot has a little time to get your character
to safety: 90 seconds after its last call, ten minutes at most.

Writing scripts for your copilot? Start with the [lessons we learned the hard way](docs/copilot-lessons.md)
(in Russian) and two [small examples](examples/). The [MCP reference](docs/mcp.md)
describes every argument, event and stop condition.

## Run it yourself

You'll need Go 1.25+, Node.js 22.13+ with npm, and GNU Make. Tests also use Python 3.9+.

```sh
git clone https://github.com/troioi-vn/arda-web-gateway.git
cd arda-web-gateway
make play
```

Open [localhost on port 8787](http://127.0.0.1:8787/) and connect. The first
run installs dependencies and builds the UI. Closing a local tab leaves the
game running until you disconnect or stop the gateway with Ctrl+C.

A local agent needs no link. Point its MCP client at `http://127.0.0.1:8787/mcp`.
See the [setup example](docs/mcp.md#local-setup).

**Keep local mode on a trusted machine.** All local clients share one character
and there is no key. Only the [public HTTPS configuration](#public-https)
isolates visitors.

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
- **A guard lasts until dispatch.** The [hazard policy](backend/internal/state/hazard_policy.go)
  distinguishes unread alerts at admission from new evidence during a route.
  From 0.4.0 the final writer check also covers requested `fled` and
  `sight_restored` events. Old occurrences of these two still allow a new route.
- **An answer needs an owner.** The [matcher](backend/internal/reply/match.go)
  compares prompt evidence with recent actions in dispatch order. It cannot
  send commands. Identical attempts have distinct identities even at the same cursor.

## Local development

- `make test` runs Go race tests, the Python examples, Vitest, TypeScript and the production UI build.
  Go's race detector requires CGO and a C compiler.
- From `backend`, run `go test ./internal/httpapi -run 'TestMCPContract|TestHazardMatrix'`
  for the offline [0.3.32 contract](backend/internal/httpapi/testdata/mcp-0.3.32.json)
  and the [hazard cases](backend/internal/testgame/hazards.go). The fixture includes
  a fingerprint of each tool schema plus normalized read, stop and late reply results.
  Review any change against the previous server before updating the fixture.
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
<summary><strong>Host your own public gateway</strong></summary>

Set `APP_PUBLIC_ORIGIN` to the exact HTTPS origin (no trailing slash) and
`APP_STATIC_DIR` to the built UI. Bind to loopback behind a TLS proxy that
preserves Host, Origin, Authorization, cookies and WebSocket upgrades. Use one
gateway process. It serves the terminal, session controls, copilot access and
health. SQLite, metrics and model calls are disabled. Visitors connect to the
configured MUD only.

A Secure, HttpOnly cookie identifies the browser. Use separate profiles on
a shared computer. The gateway allows 64 simultaneous browser sessions with up
to eight tabs each. Restarting the service ends all sessions and copilot links.

Copilot links are on by default. Set `APP_PUBLIC_COPILOT=0` to remove the button,
the agent page and `/mcp`. The gateway keeps only a hash of each key in memory.
Don't add request headers to the proxy's access log.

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

## Thanks

Hello and thank you to Морис, who created [Арда](http://arda.pp.ru/) and still keeps
its world running. He calls it «музей Арды, где все можно трогать руками»,
a museum of Arda where you can touch everything.

## Further reading

[Game notes in Russian](docs/arda.md) · [MCP reference](docs/mcp.md) · [Runtime decisions](plan.md) · [Roadmap](docs/roadmap.md) · [Contributor guide](AGENTS.md)
