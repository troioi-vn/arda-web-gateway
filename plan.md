# Runtime decisions and acceptance checks

This is the implementation baseline for the [prototype](docs/roadmap.md).
See the [README](README.md) for setup and the [MCP reference](docs/mcp.md) for arguments.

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

### Copilot links

- The player's terminal asks for a link. It carries 256 random bits after `#`,
  which browsers never put in a request. NGINX logs request lines, so the agent
  sends the key only as `Authorization: Bearer`. Keep only its hash in memory.
- A link opens one session, lasts two hours and is replaced by the next one.
  Wrong, expired, replaced and revoked keys get the same 401. Reject requests
  from web pages by Origin. The key is the only credential, never a cookie.
- Revocation takes the [seat](backend/internal/gateway/seat.go) away. The writer
  checks the seat under the manager lock just before each line, so nothing the agent
  queued leaves after the player's click. Waiting calls end at once.
- The copilot has read, send, ack and connect. Disconnecting belongs to the player.
  Withhold private text from every agent read, including older chunks, and
  refuse ordinary agent lines while input is private.
- A password from the copilot has its own argument. The gateway
  [numbers hidden prompts](backend/internal/gateway/hidden.go) and the writer allows one
  answer to each. Two people can type at once, and a second line would arrive after
  login as a visible command. Drop the slower line and say so. Clear a half-typed
  password in the browser too.
- Replace the hidden text with its kind: password, new, repeat or unknown. Arda asks
  for the password on the same line as the name, so start a fresh line after each send.
  In the game trust only the server's echo signal, since players can write «пароль:».
- We have no record of Arda's reply to a wrong password or its registration screens.
  Treat the same question again, a return to the name prompt and a hang-up as a refusal.
  Never resend a refused password. Stop a link after three. Keep a seeded hash, not the line.
- After the last tab closes, copilot calls extend the 90 seconds to at most ten
  minutes from that moment. Calls cannot move this limit.
- The MCP SDK rejects a public Host arriving over loopback as DNS rebinding.
  The public handler disables that check because it verifies Host and key itself.
  The local handler keeps it.
- Local mode has no key and one shared character. Never proxy it publicly.

**Acceptance.** Two simultaneous browsers must exchange commands with separate
simulated upstream sockets. Rejoin by cookie, reject stale IDs and foreign
origins, expire just the closed browser and verify local-only routes are absent.
Give both visitors a copilot. Check foreign, guessed, expired, replaced and
revoked keys, revocation with queued lines, private input and a closed tab.
[Copilot tests](backend/internal/httpapi/copilot_test.go) cover these. [Login tests](backend/internal/httpapi/copilot_login_test.go)
cover login, registration, refusals, simultaneous answers and traces of the password.

## Shared MCP session

### Climbing reminders and sight after connection

- A shell can show stderr after writing it to a file. In `events | cut`
  only stdout goes to the pipe. The CLI cannot tell a displayed capture
  from an unattended log. Keep the first warning visible in the next
  terminal or pipe. For interactive review use
  `python3 arda.py events 2>&1 | cat` to include both streams in full.
  The display marker is separate from the unread queue.
- Keep room recognition separate from sight. The fallback title heuristic
  can accept «Волк рычит.» before «Выходы: север.». A scan heading and
  a direction do not establish which abilities the game allows while
  blind. The [vision controls](backend/internal/state/vision_test.go)
  cover these cases, stale rooms, partial output, darkness and speech.
  A new session can stay `unknown` until there is independent evidence.

### Weapon checks in 0.5.2

- Record the time of the existing public `disarmed` alert and the last
  public title known at that instant. Replace the immutable value on each
  occurrence, including grouped alerts. Read it under the same lock as the
  output cursor. MCP can return just this field before the first state
  snapshot. Hide it during private input and disconnection. A character
  exit or new session drops this evidence. The queue still owns all stop,
  wake and acknowledgement decisions.
- The persistent equipment map merges slots across observations. Combining
  old and new entries could invent a complete pair of weapons. Instead,
  recognize a public «На вас надето» header, contiguous equipment rows and
  a supported prompt. Drop incomplete evidence across interruptions, private
  input or an unsupported prompt. A new disarm invalidates any open list.
- Require a primary weapon plus a second weapon or shield in either order.
  A lone primary can suffice when a complete earlier list established a
  single weapon. Never learn a smaller setup from the surviving blade during
  a check. One direct «Вы взяли в руки …» can resolve one disarm. After
  several unresolved reports, require a complete list. This establishes
  visible equipment only. The original item's identity remains unknown.
  [Parser controls](backend/internal/state/weapon_test.go) and
  [MCP checks](backend/internal/httpapi/mcp_disarm_test.go) cover ordering,
  chunk boundaries, victory, expiry of unread stops and reconnection.
- From 0.5.3, invalidate the single-weapon assumption on a public left-hand
  equip message. Otherwise a list showing only a sword, followed by equipping
  a dagger on the left and losing it, lets the same sword wrongly resolve
  the reminder. The disarm message gives no side. Two positive replies can
  refer to the same slot. Keep the full-list requirement after repeated
  disarms, even across acknowledgement, victory and recall.

### Zone warnings and recent HP loss in 0.5.1

- A public zone warning records the completing chunk's cursor and original
  line alongside the inbox event. The same mechanism tracks `quest_ready`.
  Both use the latest occurrence in this session after the cursor and
  private boundary. Do not rescan old text against a new catalog or infer
  anything from inbox membership. Acknowledgement and eviction leave these
  observations intact. Reconnecting gives the next character fresh state.
- The forest warning preceded observed creatures by 52 seconds in one
  report. That interval cannot establish when the reset happened.
- In a simulated sequence, a loss of 3 HP was followed 80 seconds later
  by a loss of 1 HP and after another 58 seconds by a second loss of 1 HP.
  At the unchanged reading 32 seconds later the total was 2 over two drops.
  The first loss had aged out before the second. Nearby thirst messages
  give no evidence of cause. A steady reading does not clear or renew
  the warning. Keep the existing health and route protections.

### Literal phrases in 0.5.0

- [One catalog](backend/internal/catalog/phrases.txt) feeds recognition,
  [generated tables](docs/phrases.md) and per-row tests. The shipped rules
  are a minimum for a live edit. Keep source notes with the data.
- [Local updates](docs/catalog.md) parse the full file, check collisions
  with core game signals and publish one immutable set through
  `atomic.Pointer`. Only the gateway's signal loop publishes. The socket
  reader loads once per decoded chunk under the session lock. The newline
  or closing prompt selects the rules for an unfinished line. No reload
  enters the command queue or the event stream.
- The bounded transcript retains the same pointer with its text. Replaying
  earlier blocks under a newer table could change which command a prompt
  answers. Eviction and disconnect release snapshots with the corresponding
  history. The live inbox alone assigns occurrence IDs. A different effect
  on the same text after an edit starts a new occurrence group.
- Keep chat, private input, posture, vision, danger, reply assignment,
  timing estimates, acknowledgement and route policy in Go. Test both the
  rejected file and the still-working session. Run the [offline scenario](scripts/test_catalog.py)
  with a split line and prompt, invalid reloads, rollback and no socket writes.
- Next consider other effects and aliases where independent examples prove
  that a literal mapping is sufficient. Wait suggestions need measured
  evidence and stay advisory. Player profiles need separate local storage,
  an explicit owner and privacy boundaries. Move one category at a time
  only if it simplifies real edits and preserves existing behavior.

### Weakness on the incoming line in 0.4.6

- Classify the whole public line once. Require a caster, the explicit
  target «вас» and the spell wording «своими чарами». A name on its own
  or a quoted line cannot establish the effect.
- [The effects list and the cast](backend/internal/state/effects.go) share
  the same `Inbox.harmful` entry. The first observation supplies the text.
  An acknowledgement removes the notification, while the entry survives
  until a recovery line, reliable absence from a list or a session change.
  A cast interrupting a list spoils evidence of absence.
- Keep the notification independent of command matching. A hostile cast
  directly after the old prompt can look like a reply. In that block,
  require further evidence such as a room or an effects heading before
  advancing a paced step. Preserve the original deadline and drop unsent
  steps on timeout. The same cast makes an otherwise isolated climbing
  loss ambiguous.

### Climbing and delayed answers in 0.4.5

- Keep the climb counter in the session inbox. A private boundary clears
  health observations but must never recycle a display ID in the session.
  One socket read can contain two identical measured losses in one second.
  Neither the cursor nor the size and age of a loss can distinguish them.
- In [danger.go](backend/internal/state/danger.go), zero means the CLI
  must keep warning. Only an isolated fall can start a numbered series.
  An ambiguous drop keeps the entire remaining total visible, including
  after another isolated fall. Compact or unsupported prompts, flight
  and ranged fire invalidate a previous ID. Acknowledgements and new
  output without another loss never advance the counter.
- A line about tangled branches can arrive before a scan. In simulation
  the ordinary direct reply rule accepted even that line alone followed
  by a prompt. Exclude a block containing only that exact message from
  reply candidates. Leave actual scan output, pacing and deadlines alone.
  No observed duration justifies a game timer or a retry.

### Expiration and measured HP losses in 0.4.3

- Match the complete stone skin line in the same [expiration table](backend/internal/state/hazard.go)
  as armour and buoyancy. The closing newline supplies its cursor. Key the
  latest event by kind and spell so that simultaneous expirations survive
  inbox overflow independently. Keep the legacy armour field intact.
- Keep [health observations](backend/internal/state/danger.go) separate from
  command matching. A failed climb still answers a movement command even
  when a projectile in the same block makes the loss ambiguous. Attach
  `climb_fall` only for one explicit fall between two public, noncombat
  prompts at most 30 seconds apart with unchanged maximum HP. Allow the
  usual skill practice and the pain line after a fall. Suppress context
  for other text, room descriptions and compact or unsupported prompts.
- Keep the total loss and the last drop separate. Replace the context
  on every drop. A later stable or recovering sample changes the report
  without extending the original one-minute warning. A repeated read,
  cursor change or acknowledgement provides no new HP measurement.

### Sight and response ownership in 0.4.2

- The live [vision assessment](backend/internal/state/vision.go) is independent
  of alert IDs. Take its value under the session lock at observation, or at
  admission for a zero-wait send. Clearing the inbox, evicting old events,
  ending combat and replaying history have no effect on that value. Reset it
  at hidden input, death and session boundaries. Preserve the order of a
  cure and an eye strike within one prompt block.
- A room delayed past a northward step's timeout can contain a prompt showing
  recovered HP. The [offline controls](backend/internal/httpapi/mcp_feedback_test.go)
  reproduce `earlier_step` with an additional empty tick. A separate direct
  reply can close the second command. HP, a new location and two cursor
  increments cannot tell these cases apart. Keep FIFO and the reply guards.
- Include `WatchLootFull` in every paced batch at admission and dispatch.
  A new refusal drops dependent actions even when another reader acknowledges
  immediately. Old refusals never veto a fresh request. The refusal names
  the item and omits the source, so retain it for review. Never infer bag
  ownership from an ordinal or silently acknowledge an alert.

### New observations in 0.4.1

- The live inbox keeps the last [availability notice](backend/internal/state/quest.go)
  by value, using the output cursor of its closing newline. The manager takes
  that value and the read window under the same lock. Compare it with both
  the requested cursor and the last private boundary. A cursorless wait starts
  with the current cursor. The single optional `until.quest_ready` boolean is
  checked separately before comparing the original MCP schema fingerprints.
- [Listed vulnerabilities](backend/internal/state/effects.go) require hours,
  rounds, a named source and an explicit harmful description. The fixture
  combines the reported words with the existing numeric table layout.
  Keep at most 32 source and damage pairs per session. Beyond that limit
  prefer repeated warnings. A short list that still names the source,
  a private fragment or an interrupted list cannot prove it went away.
- A script may explicitly group identical swim reminders on its own stderr
  for up to 30 seconds. The display marker has no effect on the gateway,
  the inbox, the JSON summary or combat warnings. A filter can hide output,
  so default invocations continue to print each low estimate.

### Compatibility boundaries in 0.4.0

- [Line observations](backend/internal/state/line.go) supply the inbox and the
  room parser with the same hazard and zone evidence. At a [complete prompt](backend/internal/state/prompt_observation.go),
  capture combat and partial-room facts before either consumer changes state.
  Only the public live parser updates the inbox. Replaying a transcript produces
  matching evidence without allocating new alert IDs.
- [Room freshness](backend/internal/state/freshness.go) uses the observation
  clock. A minute limits corrections to counts after a confirmed kill or
  departure. Time alone never erases the last observed room. A warning
  about a zone reset leaves the reset itself unconfirmed.
- [Hazard policy](backend/internal/state/hazard_policy.go) controls admission,
  cursorless reads, overflow, room effects and move reporting. Map the typed MCP
  options once per request. Copy the selection into each step. The writer
  compares observation cursors under the manager lock, even if another reader
  has acknowledged the occurrence. This closes a race for `fled` and
  `sight_restored`. Both remain new-only conditions.
- [Reply matching](backend/internal/reply/match.go) first bounds outstanding
  actions by retained history, then aligns specific evidence, checks exact
  confirmations and tests compatibility. An older plausible owner gets first
  claim. Never bypass it just because the later command would fit. A bare
  combat prompt leaves the initiator unknown. Keep this separate from
  timeouts, wake conditions and whether an unsent step can be withdrawn.
- A direct standalone breath failure can leave the first recall pending and
  incorrectly consume the next room. [Two-cast tests](backend/internal/httpapi/breath_test.go)
  cover the recorded short ending, the full wording, a split read, unrelated
  text and a late room. A matching failure stops the first route. Only an
  independently requested second cast can own the next room.
- To compare SDK versions, capture `tools/list` on both loopback simulators and
  compare the serialized tools. The Go fixture replaces random IDs and clock
  readings while retaining cursors and occurrence numbers. To regenerate on
  the reference checkout, run `ARDA_RECORD_CONTRACT=1 go test ./internal/httpapi -run '^TestMCPContract$' -count=1`
  from `backend`. Never record a live session.

### Session rules

- The bundled Streamable HTTP handler shares the browser's manager. No autonomous
  loop, trigger file or execution of model-generated commands. Use the player's
  current session ID for mutations. Block agent commands during detected private input.
- After the first local game prompt, protect repeated gameplay lines under
  the manager lock. Hash normalized lines with a fresh in-memory `maphash`
  seed per connection. Exclude private, masked and whitespace-only input.
  Only a successful socket write advances the displayed run. Admission
  projects the expanded batch over outstanding tickets, including the ticket
  between dequeue and write. A cancellable step can reserve another repeat
  but cannot guarantee a break. Refuse any projected 45th repeat atomically
  for ordinary requests and one step at a time for paced batches. Keep all
  directions and combat skills subject to the same threshold. This detects
  identical lines, not aliases, alternating loops or the server's own count.
- A bounded in-memory transcript retains at most 512 chunks and 32 KiB. A reader
  may wait up to 30 seconds, including an optional quiet period. New output and
  disconnects wake all readers. Capture the send cursor under the manager lock
  before enqueueing. A timeout returns partial output without resending.
  Read results contain no gateway-generated command echoes.
- Only the local live parser records complete lines in the session inbox.
  It sees the last described room at that point in the stream, even when the
  next room arrives in the same read. Transcript replay leaves the inbox alone.
  Skip private chunks and their partial lines. Store no notifications in SQLite
  and keep game alerts inside the ordinary terminal stream for browser tabs.
  The local writer also emits one fixed, input-free `repeat_warning` in the
  inbox and a `queue.repeat_warning` to connected tabs on write 30.
  Never insert this warning into the game transcript or reply parser.
- Arda broadcasts departures to other players. Only match the configured
  local character's full exit announcement. If it lacks a newline, wait for
  the socket to close before publishing it. A private boundary discards the
  candidate. Keep the inbox available for review and ack until reconnect.
- A personal level gain precedes its public announcement. Publish the
  personal message immediately. Keep the flag for the expected announcement
  separate from the unread list so an intervening ack does not cause a
  duplicate. Clear it at the next prompt, private boundary or disconnect.
- Clone the 32-entry inbox under the manager lock with each output or immediate
  send receipt. Each occurrence gets a session-local ID. For repeats, store the
  last ID and count so acknowledging an older snapshot can split the run.
  The gap before the oldest retained occurrence counts unacknowledged losses.
  Bound each displayed line to 512 runes plus an ellipsis. Keep separate zone
  warnings so that a later visit never changes an earlier warning's location.
- Assemble quest hints from Маслютик until the deadline line or the next
  prompt. A private input boundary or disconnect ends the offer too. Publishing
  one event at the end keeps the ID stable once a reader has seen it. Other
  alerts still arrive immediately. Suppress only known confirmation lines and
  offers clearly addressed to other players. A command reply can also contain
  a fresh notification.
- Publish each direct speech line on arrival. Consecutive lines in one short
  speech share a slot with newline separators inserted after sanitizing each
  line. The last ID minus the number of lines gives the occurrence preceding
  the group. This preserves overflow accounting and lets an ack trim a prefix
  even when more speech arrived after review. Keep the text in memory only.
- `until` and `stop_on` only end a wait or drop unsent lines. They never choose
  or send a command. Both replay the retained transcript through the state parser,
  starting before the cursor. A prompt split around the cursor still counts, and
  the parser knows whether a fight was already on.
- Use the same strict HP threshold for reads and paced sends. Preserve
  the first waking event and the first qualifying HP in a collected window,
  including during `quiet_ms`. A later recovery changes the current reading.
  Capture the latest complete public resource tuple with the cursor so a
  subsequent snapshot update cannot replace its HP or mana. A private
  boundary clears the reading and breaks partial prompts. A replacement
  session cannot continue a wait started on the previous socket.
- A batch with `stop_on` puts one line at a time in the shared queue, so stopping
  can't touch anyone else's lines and the player overtakes a waiting batch.
  Hold the exclusive lock through the final quiet period. Publish immutable
  progress snapshots separately so reads and rejected calls never wait for
  that lock. Count a step only when its ticket leaves the queue as sent.
  Only expose allowlisted labels to the same connected session outside private
  input. The final report goes to the original caller as before.
- A prompt alone doesn't prove an answer, since combat rounds and arrivals have one
  too. SMAUG starts unsolicited output on a new line, while an answer directly
  follows the previous prompt. That separated 64 of 65 blocks in a live capture.
  The exception was `очки`, whose answer begins with a blank line, so its
  `Сложение :` line identifies it. An answer belongs to the oldest unanswered line,
  whoever typed it. Match over the whole retained transcript, or lines answered
  before a batch claim its first answers. When unsure, the batch stops.
- A bare first prompt after a paced attack can show combat with the
  requested opponent. Require a public noncombat baseline, a fresh prompt
  start and a whole-word target suffix. Stop with `attack_unconfirmed`
  before matching a later round in the same packet. An unsolicited attack
  looks identical, so keep the reply pending and drop subsequent steps.
  Report other unmatched prompts using the existing FIFO matcher and
  fixed reason codes without retaining commands or transcript fragments.
- Menu choices, private input and page advances can all precede a single
  game prompt. On a private challenge before the first game prompt, discard
  the preamble from reply matching. Resume tracking sends at the first
  public game prompt. An in-game private challenge must leave outstanding
  game tickets alone. Once a line leaves the queue, the ticket retains
  reply discriminators, timing and cursor information. The local state parser
  receives only a movement flag and a static known creature label for an
  attack. Sending a direction or recall invalidates the previous room under
  the same lock as input processing, before a possible timeout.
  Empty prompts can advance a blank Enter. They can also be ticks, so
  they cannot acknowledge a nonempty line.
- Compare the first chunk of a reply with the send cursor. A prompt can
  complete text that started before the command. A help page that looks
  unsolicited can leave an unmatched ticket even after an ordinary send
  saw all its prompts. Match «Вы отказались от задания!» and its prompt
  only to the oldest retained `задание отменить` that predates the block.
  This realigns subsequent replies without treating every blank line as
  an answer. The same rule applies to «Успешно сохранен.» for `сохранить`.
  Ignore conflicting confirmations. For each action, keep earlier attempts
  beyond the usual ten seconds within the retained history.
- A full anti-magic refusal and prompt answering `колд возврат` always
  stop a paced batch with `move_blocked`. Match the reply by index so
  late answers stay with the original spell. A room with title and exits
  in a direct reply is required to advance after recall.
- Match seated refusals, missing targets and skill refusals by reply index.
  Two prompts can arrive in one chunk at the same cursor, and a late kick
  can be answered during a subsequent attack. Only a movement ticket can
  turn a seated refusal into `move_blocked`. Evaluate actual prompt changes
  and danger signals across the entire batch, regardless of reply ownership.
  The association is bounded by the retained transcript, the last 64 sends
  and the ten-second window for older lines at the time of each send.
  An instant kill may never produce a combat prompt. Match the standalone
  verdict and calm prompt to the attack ticket by the target's whole-word
  suffix before sending the next skill. Room adjustment needs stronger
  evidence as described below.
- Recognize help by shape and topic, not by a list of pages. One block must
  begin and end with a blank line, contain no chat, weather or other ambient
  line, and name the topic of the oldest open request. Store hashed word
  beginnings, never the query. Pages mention each other, so a page that
  arrives after a timeout belongs to the earlier request for up to a minute,
  unless its heading names the current one. Six known pages keep their exact
  first and last lines. The direct standalone no-hint reply has no topic and
  belongs only to a help request at the front. Scan the body and closing
  prompt for stops. Keep ordinary prompt counting independent of this.
  Older pages can leave unmatched tickets after an ordinary send. A fresh
  direct reply with the standing confirmation or a titled room and exits can
  bypass a contiguous run of help, board-date and light-equipping tickets
  to reach the corresponding stand, direction or `смотреть` command. Never jump over
  another movement, skill or unknown command. Ticks and unsolicited rooms
  cannot supply this evidence.
- Use the same prompt boundaries for counting, parsing and replay. In the
  compact layout the seventh number is gold and the eighth is XP. Parenthesized
  flags are opaque. Treat a complete unsupported lookalike as a boundary
  without confirming any ticket. Keep the last mismatch cursor even after
  a known prompt arrives so a single packet cannot silently restart a batch.
  The player chooses the template. Never infer a combat format from placeholders.
- Keep the last public vision warning and restoration separately and
  one expiration per spell. Require whole lines. Reuse the water admission
  and writer checks for opt-in `blinded`, `disarmed` and `effect_expired` stops.
  The wire field `water_ack` carries the session-wide acknowledged ID.
  A cursorless wait includes pending warnings. Restoration is a new event,
  never an implicit acknowledgement. Expiry of `плавать` gives no evidence
  of movement or location. Silence cannot establish active protection.
- A reply that one command alone can produce may pass over older tickets that
  could not have produced it. Keep that set explicit. For the electric whip it
  holds attacks only. The oldest matching cast still owns the reply, and the
  skipped attack is never reported as answered.
- Blindness can arrive without a message. Combine a named opponent, a landed
  eye strike and «Кто-то» within one block of continuous public combat. Give
  the inference its own kind so nobody mistakes it for the game's statement.
- A climb can end on a new line. Accept only the full line about the fall, or
  practice together with a room and exits. Decide `move_blocked` when the
  prompt closes the reply, so low health in that prompt takes priority.
- A search answers twice. Tie its result to the last `искать` dispatched, never
  to a read cursor alone, and drop the claim once another action could have
  produced the same line. The delayed result answers no later command.
  A stop is different from a find: once the start of the last search was seen, only
  that search can be stopped, whatever was sent since. Without its start, leave it open.
- XP loss proves neither a recall nor a move. Advise about recalling in
  combat, after a flight and after an unclear end, and never delay or block the
  command. Only the deaths of all known opponents under a calm prompt make a
  victory. One death, blindness or an unexplained blow leaves it unclear. The
  minute that advice stays visible is a display choice, not a game rule.
- The delay of `выследить` and `закопать` lands on the next command, not on their
  own answer. Match a trail to `выследить` only, so a late one can't release a
  move. An unanswered move keeps the room stale even after a fresh description,
  since neighbouring rooms often share a title.
- A player leaving the game prints a system line in front of the next answer, so
  that answer no longer follows the prompt and its command stays open. A trail
  may pass over an open look or scan, which can never print one. It must not pass
  a move or an unknown command.
- An attack often leaves its line open, so the next equipment list went to it and
  `экипировка` stayed pending. A whole list right after the prompt, without a foreign
  line, may pass over an open attack, kick, look, scan or help request to
  `экипировка` or `экипировка все`. Nothing else prints it. A move, a spell, an older
  list and an unknown command hold their place. It never confirms the attack, and
  whether the hands are full stays a separate question.
- A trail can lead through a hidden or closed way. Report it, but never derive an
  exit or a move from it.
- `скан` can describe a side in the words of a departure. Position alone can't
  tell them apart, because somebody may leave right after a side is named. Accept
  only whole lines seen in play, directly below a well-formed side. They are in
  scan.go, since the live catalog must never be able to hide a departure. The
  line is not the title of the next room, so never use it as a location.
- A thing in a room can be described in the words of a departure too. Every look
  then makes the room stale and no script may move. Accept whole lines seen in
  play, only while the list below the exits is read (`roomFixtures` in room.go).
  An empty line ends that list, since somebody may leave right after it.
- «<юг>» in the exits line is a window, as `справка выходы` says: `смотреть юг` works, a step
  does not. Keep windows out of `exits` in the full state too, since old clients ignore an
  unknown flag and scripts test `side in exits`. A doubtful angle bracket counts as a window.
- A look through a window prints a whole room in the words of our own. Only the line
  «В окне вы увидели...» tells them apart, and a scan prints it too. Keep the view out of the
  room for the rest of the block, but let a push, a flight or a second description end it.
- That line is only the side's own text, and other windows have other lines. So the parser learns
  the kind of every sent line at the write boundary (`NoteAsk`), never the line itself. Answers
  come in order, right after a prompt. A description is a view only if every line it can answer is
  a look, the look goes to a listed window and no answer since our last description left the place
  in doubt. A look never moves us. If a look and a step could both own a description, drop the
  room instead of guessing. The game prints a line and a gap above a view, so a title right after
  the prompt belongs to a later step. The verdict is pinned to the chunk (`Remotes`), because a
  replay knows neither the sent lines nor the room before its first line. Darkness through such a
  window still drops the place, since our own light may have gone out.
- A line about a thing that burst names no owner. Pass it on as it is, and keep the kind
  `equipment_damage`: a new kind would stop `ready.sh`, and healing with it, in a fight.
- After a forced move, drop the exits instead of only marking the room stale.
  Clients act on exits without checking `stale`.
- Hours in the table of effects follow the hour in the prompt to within one.
  Estimate from those two alone. Real time since a cast predicts nothing.
- Weather can precede a plain room title in the same block. Ignore the known
  complete weather lines as titles and occupants.
- Time a spell only from the line that starts it. A list proves that it is
  active, so its first sighting gives a lower bound and repeats never move it.
  Durations vary by character. Estimates belong to the player's client.
- Listed effects describe a state, not an event. Remember which ones were
  reported, independently of ack. Report an end only from a page that runs
  from its heading to a recognized public prompt with nothing but effect
  names. A missing name in any other output proves nothing.
- Water and flight messages can arrive after all command replies. Keep
  one public observation per kind with its occurrence ID and the cursor of
  the closing newline. A matching unread water warning stops a paced batch
  at admission, including after inbox eviction. Capture the warning under
  the same lock as the start cursor. Use the lower of the optional preflight
  acknowledgement and current acknowledgement so a concurrent ack cannot
  authorize a request already in progress. Flight stays edge-triggered.
- Waves and sinking share `in_water`. Emit once per complete public line.
  A new occurrence replaces the latest water observation, even if the
  prompt has yet to arrive. Movement and HP come only from prompts.
  Preserve the ordinary single-command emergency path without an ack.
- A zero-step HP stop records the public low sample at admission. Use
  `wake` for this one threshold and preserve every reason in `batch`.
  A later reading cannot explain a refusal that predates it.
- The table alone starts a `закаменеть` timer. Its ending stays a `notice`
  because a new or changed built-in rule would reject catalogs already in use.
  `подводное дыхание` works the same way. Its ending is a catalog row, not a required default.
- After admission compare water cursors, independent of ack. Check again
  under the session lock at the writer handoff. A queue pop can race a
  withdrawal, so the writer can veto the step even after a pop. A line
  already handed to the socket cannot be recalled. Browser and ordinary
  sends do not use this guard. Merge matching hazards at the final cursor.
- A safety stop before a reply needs the same recovery cursor as a timeout.
  Preserve the original batch cursor even for zero. Private, disconnected
  or truncated responses explain the missing cursor. Recovery reads never
  resume a batch. A prompt count alone cannot establish reply ownership.
- Keep the wait deadline fixed across planning, queueing and reply matching.
  Separate time spent before the writer handoff from time after it. The
  second interval cannot distinguish network delays from game processing.
  The effects list heading or the standalone negative reply may follow a
  blank line. Both require a complete prompt. Keep `no_effects` separate
  from a list and never infer water safety. A paced `смотреть` needs a
  direct named room and exits. Under blindness this can be inconclusive.
- Every row of a `где` list counts, including rooms of other characters. Accept
  only punctuation seen in real titles: a final `!` and paired quotes. Clan rooms
  add a label at character 16 of the name field (`zoneLabel`). Check its place
  and the full width, and keep it out of state like the names. An older
  `где` has no time limit, so a heading retires it even if a row was not
  understood. Otherwise each such list costs one later request too. Silence
  still retires nothing.
- The rooms of an order print «В комнатах ордена … сейчас находятся:» without a
  zone name. Accept only whole headings seen in play (`orderRooms` in line.go) and
  give each our own label. It is not in the game's list of zones, so never replace
  it with a listed zone or extend it to a neighbouring room.
- Bare `где` can start with a blank line. Recognize its exact first
  nonempty Russian heading with or without the English translation and
  a list row before a complete prompt. The name column spans 37 decoded
  characters including padding. Count runes because Cyrillic characters
  use multiple UTF-8 bytes. Clone only the Russian name for the optional
  observation so a substring cannot retain the roster. Record UTC time
  on the first completed public block after a clean bare query. Clear
  the observation at possible movement or a private boundary. A later direct response to another
  command cannot close this list. An earlier pending `где` owns the first
  complete list. Queries with arguments use ordinary reply matching.
- For a timed-out paced batch, follow only the last line handed to the writer.
  Record its one-based index and split earlier steps from its queue and
  answer durations. A withdrawn step cannot replace a sent ticket. A matched
  recall can describe a room, an anti-magic refusal or a casting failure.
  A standalone «Вы уже на месте.» supplies no room. A direct isolated
  «Ваши глаза ничего не видят!», alone or right after the price of a recall
  out of a fight (`recallCharge`), closes the recall as inconclusive so an
  outstanding ticket cannot consume the next spell's explicit answer.
  Both stop dependent steps. Capture room freshness before the writer
  invalidates it. Preserve earlier uncertainty across later refusals and transcript
  eviction until a new title and exits establish a location.
  The three known standalone failures also occur for other spells. Keep
  older casts eligible for FIFO matching and stop a failed recall before
  sending dependent steps. Never promote generic failure text to evidence.
- A direct failure line must otherwise stand alone, but a spell can run out in the same pulse.
  Let complete catalog lines about ended effects follow it. They answer no command, so
  they neither support nor dispute the failure. The other order stays inconclusive.
- Compare failures as whole lines. One missing sentence, «Попробуйте еще раз.», left a recall
  open, and the room of the next recall then went to it. Add every wording seen in play or in
  a log in full. A line broken in two stays unknown.
- A failure restores the place before a recall only if no earlier spell awaits its answer
  (`owesSpell`). The failure could belong to that spell and the recall could still work.
- «В этом месте магия не работает.» refuses any spell, so treat it as a spell
  failure with a flag (`NoMagic`), not as a recall failure, which other spells
  never accept. Only the recall reports it as `recall_blocked`.
- Publish one immutable token, ticket and stop policy. Compare the ticket by identity under the
  transcript lock. Two sends can share a cursor. Wake readers on dispatch
  even if no text arrives, and invalidate the reference on private input
  without losing older command ordering. Replay from dispatch, prioritizing
  combat, water and other stops over a match. Keep unread events independent
  of the recovery window. No background job continues a timed-out batch.
- Room titles are entirely bold white, creatures bold magenta and items bold
  yellow. Use color first and wording second, since a player can turn ANSI off.
  Title guesses skip arrivals and restart after a flight from combat.
  A forced return can describe another room before the next prompt. Within
  a partial room, a white title or a plausible heading after a blank line
  is a candidate. Only the next exits line confirms it. If the new title
  is missing, clear the previous SQLite location to keep it consistent
  with the exits. Darkness also clears the in-memory room and title history.
  Route speech and gestures through inbox matching before excluding known
  forms from the room description. Exclude the glowing halo effect and
  classify recognized remains as items. Leave raw output intact.
- Record the stale reason at the point that invalidates the observation.
  Preserve concrete evidence such as a death or flight through the next
  calm prompt. A new exits line creates a new room and timestamp. No age
  or prompt-count threshold changes freshness. The one-minute window
  below only controls adjustments to counts.
- Recognize an explicit quest marker only on the corresponding line of
  room contents. Classify the body separately from coloured status tags.
  Keep the line intact. Suppress structured target flags on the reader's
  copy for partial, untitled, stale, private or disconnected snapshots.
  An observed missing target or quest change can invalidate a marked room.
- A death verdict is evidence for one prompt block only. Match the name
  to the last opponent, then wait for a localized prompt outside combat.
  Without a combat prompt require a known public attack, a matching kill
  line and the same victim falling dead before the first prompt. Clear the
  attack label on a subsequent send, private input or a new observation.
  A fresh set of exits supersedes that evidence, even before the prompt.
  Adjust at most one unambiguous creature count per fight. Mark the room
  stale after a kill but retain the ability to count subsequent confirmed
  kills until one minute from the original observation. This is a limit
  on inference, independent of zone timers. A reset warning, departure,
  arrival, door change, escape, darkness or uncertain kill immediately
  ends that window. A singular named departure from a fresh room outside
  combat can reduce one count before closing the window. Only a new
  description can reopen it.
  Chat, corpse descriptions, experience and repeated verdicts cannot
  subtract another creature. A late skill refusal remains in the transcript
  and cannot serve as a room heading.
- Keep the latest distinct pair of public room titles with the cursor of
  the confirming exits line. Capture that immutable observation under the
  manager lock with the read window or the initial send receipt. A later
  state snapshot could already include a room from the command's reply.
  Private input resets the comparison. No room changes take up inbox slots.
- Keep evidence of a following pony in the live inbox across reads and
  transcript eviction. After the follow message, a named room's exits open
  an arrival window and its prompt closes it. Wait through split packets.
  A different title without arrival at the prompt raises one warning until
  another arrival. Same-title looks cannot prove movement. Retain the
  warning cursor separately so a concurrent ack cannot hide a stop and an
  old unread warning cannot stop a later batch. Combat and health stops
  take priority. A late arrival never replays dropped steps.
  A confirmed push in one block clears the previous arrival. Wait for
  another confirmed arrival before warning again.
- Repeat a current danger on every result instead of relying on one unread
  event. Compare neighbouring public prompts and leave out the prompt that ends
  a fight. Give each fact an age, and clear it on recovery, death or private
  input. Never derive melee from a projectile or a loss of HP.
- The game flushes output once per pulse, so an ambient line can precede an
  answer in one block. Accept only known ambient lines, then a room title or a
  corpse list as the very next line, and only for a command that asks for it.
  Keep departures out, because a follower is moved right after one.
- A dark description looks the same here and through an exit, and old logs
  show exits after both. Commands cannot bind it, since answers come late.
  Name the evidence in `cause` and keep both the alert and the cleared room.
- A plain look into darkness is answered, not lost. Left open, its ticket claims
  the next answer. Accept the line only where a room title would count, and
  only for `смотреть`: elsewhere it can describe an adjacent place. An ordinary
  send has no pacing, so a line can leave before the answer, never after it: the
  reader decides under `Manager.mu`, the lock that also guards the writer's last
  check. A waiter only reports the verdict. A second verdict of its own could
  disagree, and may come late or never. Ask for a room or darkness here, since an
  ambient line with a prompt passes for an ordinary answer. Nothing is dropped
  in a fight.
- Riding is separate from position, because callers treat only `standing` as
  free to move. A pointer keeps an observed false apart from no evidence.
  Doubt clears a true value and never invents a false one.
- A stun is evidence beside position, never a gate. Emergency commands must
  leave at once, so a refused step is named and the batch goes on. It is no
  unread event, because scripts stop on events they do not know. The wait for
  its end is an edge, or a loop would spin on the last recovery. Accept the
  refusal as the answer to a recall. An open recall claims later answers.
- A refused spell is an answer, not a stun. Dizziness and the heat of battle
  stop spells alone, so they set no position, no `stunned` and no event. Without
  the exact line an open recall claims the next answer and turns a refusal into
  a doubtful trip. Doubt about the place is counted apart from stale contents:
  a fight that ended says nothing about where we are. A refused recall takes
  back only the doubt it added. A named refusal may pass over commands that can
  never be a cast, since the game answers in order. An unknown command keeps its
  place, because it can be a shortened cast.
- «Это лишено смысла.» answers many commands, so the catalog cannot hold it: a
  row has no context. Settle a waiting dig only when the ordinary reply matching
  gives it that answer. An older line without an answer keeps the words, and the
  dig falls back to `not_started`.
- A guard at a clan entrance shows his room, pushes the character out and shows
  the old room, all before one prompt. Treat the push as `forced_move`, or a
  route walks on from a room we have left. Two pushes with no room shown between
  them are two moves, unlike the two lines of a summons. Guards word it in more
  than one way, so `pushedOut` in hazard.go lists whole lines and nothing looser.
- The wind in a well moves the character through several rooms before one prompt,
  and the rooms share a title. Match its lines exactly (`carriedAway` in
  hazard.go): the vision printed in every such room describes the same fall.
- Ten seconds without an answer means the answer went unrecognised only if the
  game has prompted since. A silent game still owes it. Count one line off per
  prompt, a tick included, and keep the rest in place for a minute, or a late
  room confirms the next command. A block that began before the new line left was
  already counted.
- A line break before an answer makes it look like unsolicited news. The empty auction
  has one full line that only a bare `аукцион` can print, so accept it as a whole block
  and for that command alone. Do not take other text after a break for its answer: news
  of bids looks the same, and the shape of a list has not been seen.
- `Вы съели …` can only end `есть`, so it passes over help and looks. Anything else
  before it, an unknown command included, may be another meal and stays.
- A client that reads "fighting" and then sends leaves a gap for the kill. Check
  at the writer, under the lock that feeds the parser, and only when the caller
  asks: the line that starts a fight must pass in a calm room. Text after the last
  prompt may already hold the kill, so treat it as doubt and stop. The time until
  the game reads the line cannot be closed from here.
- A help page that never names its topic stays unproven, so its request waits for
  ten seconds and an ordinary request can take the next direct line. A line that
  names one fighting style can only answer that command, so let it pass over
  requests that cannot print it. Do not loosen the page test instead, and leave
  unknown commands in their place.
- A help page may print a short topic only in another case. An unmatched request
  stays open for ten seconds and can take the next direct answer, such as that of
  a healing spell. Match whole words with known endings. A stem of two letters
  would match far too much, and healing must not pass over an open request.
- A public reward names no payee. Decide from the lines before it, within one
  prompt block, and use them for one reward only. Hide the event only on full
  proof that it is somebody else's. Mark a doubtful one in its text and keep the
  kind: scripts accept a fixed list of kinds and stop on a new one.
- A trail has the grammar of a departure. List its directions in full, since one
  that is missing makes a fresh room stale. A trail changes nothing in the room
  and clears nothing.
- The tools never change while the process runs, so do not advertise
  `listChanged`. Clients answer it with a stream that outlives the game
  session and holds `http.Server.Shutdown` until its deadline.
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
