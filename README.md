# Arda Web Gateway

Play the Russian text MUD Arda in a browser. In local mode all tabs and an
optional MCP client share one character. In [public mode](#public-https)
each browser profile gets a separate connection, output and command queue. The gateway never starts a game session on its own.

## Play

Install Go 1.25+, Node.js 22.13+ with npm, and GNU Make. From the repository root run

```sh
make play
```

The first run installs the pinned frontend dependencies and downloads Go modules.
Open [the terminal](http://127.0.0.1:8787/) and choose **Подключиться**.

1. At `Viberite kodirovku`, enter **1** for Windows-1251.
2. Enter your character name in Latin letters. The game also offers `NEW` for registration.
3. Check for the closed lock before entering a password. Click the open lock to hide
   the next line manually if necessary. Hidden input stays out of local history and echo.
4. Use Enter to submit a line (including an empty one), ↑/↓ for history, and +/−
   for text size. Scrolling up pauses auto-scroll. A button returns to live output.
5. Type `с с с` to walk north three times or `з ю ю ю в` for a mixed route.
   Only lines made entirely of directions expand. Ordinary arguments such as
   `смотреть север` and hidden input stay together. A route must fit in the
   queue. Steps run at the normal pace even if an earlier exit is blocked.

Refreshing a tab restores recent server output. Closing a tab leaves the game running.
Log out in the game first, then use **Отключиться** to close the shared connection.
Ctrl+C stops the local gateway.

**Privacy.** The connection to Arda uses plaintext Telnet. Use a unique game password.
The default mode is for one trusted machine. Other local processes can read
output and send commands. Never expose local mode through a tunnel or public proxy.
The server may include player chat or other private information in its output.

## Public HTTPS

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
HTTPS protects the browser hop. The gateway can see passwords and sends them
over plaintext Telnet to Arda. Use a dedicated password.

For an x86-64 Linux host with systemd, NGINX, passwordless sudo and a Certbot
webroot certificate already installed, run `scripts/apply.sh SSH_TARGET DOMAIN`
from a clean checkout. This tests and builds locally, deploys to
`/opt/arda-web-gateway`, installs the [service](deploy/arda-web-gateway.service)
and [vhost](deploy/nginx.conf), and checks the deployed commit over HTTPS.
Reserve loopback port 8787 and the domain's NGINX file for this service.
Health checks identify the running build. They do not dial the game.

## Play with an MCP client

Use Streamable HTTP at `http://127.0.0.1:8787/mcp`. Keep `make play` running.
No separate agent process, model key or second game login is needed. For clients that
accept an MCP server map, the configuration is

```json
{
  "mcpServers": {
    "arda": { "url": "http://127.0.0.1:8787/mcp" }
  }
}
```

Log in through the browser yourself. Then ask the agent to read the room or take a
specific action. The MCP client receives game output when it reads the session.
Browser commands are never copied to MCP. The browser shows agent commands with an
`MCP ›` prefix. The game itself may echo text.

| Tool | Input and behavior |
| --- | --- |
| `arda_read` | `{}` returns status, recent plain text, a cursor and any parsed state. Use `{"after":3,"wait_ms":10000,"quiet_ms":300}` to gather a burst of new output. Add `"min_prompts":1` to wait for a game prompt. |
| `arda_connect` | `{}` opens the configured MUD when disconnected. Skip this if the player is connected. |
| `arda_send` | `{"session_id":"…","command":"с с в","wait_ms":8000}` queues three steps and collects output. For distinct lines use `"commands":["очки","эффекты"]` instead of `command`. Omit `wait_ms` to return as soon as the queue accepts the input. |
| `arda_disconnect` | `{"session_id":"…"}` closes the shared game connection and discards pending commands. |

Use the current `session_id` from `arda_read`. A stale ID is rejected. A cursor
identifies a block of output, which can include unsolicited messages. If
`truncated` is true, some history is unavailable. Read the available text before
acting. Never infer success from queue acceptance.

Both tools accept a total wait of up to 30 seconds. A waiting send looks for
one prompt per queued line and up to 300 ms of quiet. `queued` counts accepted
lines. `prompt_count` can include ambient messages, so check the text before
acting. If `timed_out` is true, keep the partial result and call `arda_read`
with its cursor as `after`. Never repeat the send to recover a missing reply.
In Russian prompts, `state.prompt.exp` is the XP remaining until the next level.

## Local development

- `make test` runs Go race tests, Vitest, TypeScript and the production UI build.
  Go's race detector requires CGO and a C compiler.
- For hot reload run `make run-backend` and `make dev-frontend` in separate shells.
  Open [Vite](http://127.0.0.1:5173/). The proxy forwards HTTP and WebSocket traffic.
- Edit the [OpenAPI contract](api/openapi/gateway.v0.yaml) before HTTP or event
  changes. Run `make api-generate` and include generated files in the change.
- [Health](http://127.0.0.1:8787/api/v0/health) checks the local server.
  [Metrics](http://127.0.0.1:8787/metrics) include queue depth, failed writes and drops.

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

## Project notes

- [Runtime decisions and acceptance checks](plan.md)
- [Current scope and deferred work](docs/roadmap.md)
- [Russian game vocabulary and historical notes](docs/arda.md)
- [Shared contributor instructions](AGENTS.md)
