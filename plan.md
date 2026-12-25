# Runtime decisions and acceptance checks

This is the implementation baseline for the [prototype](docs/roadmap.md).
See the [README](README.md) for setup and MCP arguments.

## Browser play

- One active Telnet socket per session manager. Every connection gets a fresh ID, decoder,
  filter, queue and output buffer. Reject duplicate connections before dialing.
  Subscribing to WebSocket sends status and recent output before live events.
  A slow tab is disconnected and may resubscribe. Never redial the game automatically.
- Decode CP1251 after filtering Telnet. Arda sends LF CR and prompts without a newline.
  Preserve ANSI colors. Lowercase an anomalous Я after a lowercase Cyrillic letter.
  In CP1251 я and Telnet IAC both use 0xff. Handle doubled IAC and tolerate
  unambiguous raw я. Unknown or ambiguous sequences still need real fixtures.
- Limit input to one encodable line of at most 512 characters. Empty Enter is valid.
  MCP can submit an explicit list of such lines. Expand direction-only routes
  before admission and reserve all slots under the queue lock. Hidden browser
  input stays literal. Drop pending lines on entry to a private prompt.
  Queue at most 20 pending lines, draining one per 500 ms tick. Reject overflow
  with HTTP 429. On a failed write, notify tabs and close the connection. Drop
  unsent input on disconnect. A lost response is ambiguous, so never retry a command.
- Never log command bodies. Telnet echo negotiation and common password prompts
  switch to private input. Provide a manual lock for prompts that detection misses.
  The lock only controls local display and recall. It cannot encrypt Telnet.
- The SQLite projection is best effort. Join incomplete lines per session and
  recognize both numeric and Russian prompts, including combat text. Confirm
  room titles with an exits line. A room without exits may leave an older
  location in state. Prefer the latest server text. If SQLite initialization
  fails, log the error and use memory.

**Acceptance.** Test the visible Russian login prompt against Arda without creating
a character. Use a local simulated MUD for credentials, ANSI colors, blank input,
a ten-command burst, overflow, session loss and no replay. Check that refreshing
a tab restores output without a second connection. Inspect request IDs and queue
metrics for error paths.

## Public browser sessions

The HTTPS origin selects a separate router. A random host-only cookie selects
a manager, never a client-supplied character ID. Only a terminal socket creates
a manager. Require the configured Origin for upgrades and POSTs. Retain a
disconnected browser for 90 seconds for refreshes, then close its upstream
and discard pending input. Use a single process with no persistent state.

**Acceptance.** Two simultaneous browsers must exchange commands with separate
simulated upstream sockets. Rejoin by cookie, reject stale IDs and foreign
origins, expire just the closed browser and verify local-only routes are absent.

## Shared MCP session

- The bundled Streamable HTTP handler shares the browser's manager. No autonomous
  loop, trigger file or execution of model-generated commands. Use the player's
  current session ID for mutations. Block agent commands during detected private input.
- A bounded in-memory transcript retains at most 512 chunks and 32 KiB. A reader
  may wait up to 30 seconds, including an optional quiet period. New output and
  disconnects wake all readers. Capture the send cursor under the manager lock
  before enqueueing. A timeout returns partial output without resending.
  Read results contain no gateway-generated command echoes.
- Only the local live parser records complete lines in the session inbox.
  It sees the last described room at that point in the stream, even when the
  next room arrives in the same read. Transcript replay leaves the inbox alone.
  Skip private chunks and their partial lines. Store no notifications in SQLite
  and send none to WebSocket subscribers outside the ordinary terminal stream.
- Clone the 32-entry inbox under the manager lock with each output or immediate
  send receipt. Each occurrence gets a session-local ID. For repeats, store the
  last ID and count so acknowledging an older snapshot can split the run.
  The gap before the oldest retained occurrence counts unacknowledged losses.
  Bound each displayed line to 512 runes plus an ellipsis. Keep separate zone
  warnings so that a later visit never changes an earlier warning's location.
- `until` and `stop_on` only end a wait or drop unsent lines. They never choose
  or send a command. Both replay the retained transcript through the state parser,
  starting before the cursor. A prompt split around the cursor still counts, and
  the parser knows whether a fight was already on.
- A batch with `stop_on` puts one line at a time in the shared queue, so stopping
  can't touch anyone else's lines and the player overtakes a waiting batch.
- A prompt alone doesn't prove an answer, since combat rounds and arrivals have one
  too. SMAUG starts unsolicited output on a new line, while an answer directly
  follows the previous prompt. That separated 64 of 65 blocks in a live capture.
  The exception was `очки`, whose answer begins with a blank line, so its
  `Сложение :` line identifies it. An answer belongs to the oldest unanswered line,
  whoever typed it. Match over the whole retained transcript, or lines answered
  before a batch claim its first answers. When unsure, the batch stops.
- Room titles are entirely bold white, creatures bold magenta and items bold
  yellow. Use color first and wording second, since a player can turn ANSI off.
  Title guesses skip arrivals and restart after a flight from combat.
- Position, fight and room live in memory. They describe this moment, so storing
  them would only risk showing old ones. The SQLite schema is unchanged.

**Acceptance.** Connect a real MCP SDK client and a WebSocket to a simulated MUD.
Move through MCP, verify the browser sees the result, then send a browser command
and verify the next MCP read. Check stale IDs, reconnect isolation, no duplicate
output at the same cursor, prompt privacy, dropped slow subscribers, and rejection
of foreign browser origins. Wake on an event that fell between two reads. Stop a
batch on each condition and compare the lines the simulated game received with the
report. Delay an answer behind a combat prompt and check that the batch holds. Run the [test suite](README.md#local-development)
without contacting a live MUD or model provider.
