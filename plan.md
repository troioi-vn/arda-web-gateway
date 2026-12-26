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
- XP loss proves neither a recall nor a move. Advise about recalling in
  combat, after a flight and after an unclear end, and never delay or block the
  command. Only the deaths of all known opponents under a calm prompt make a
  victory. One death, blindness or an unexplained blow leaves it unclear. The
  minute that advice stays visible is a display choice, not a game rule.
- The delay of `выследить` and `закопать` lands on the next command, not on their
  own answer. Match a trail to `выследить` only, so a late one can't release a
  move. An unanswered move keeps the room stale even after a fresh description,
  since neighbouring rooms often share a title.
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
- Bare `где` can start with a blank line. Recognize its exact first
  nonempty bilingual heading and a list row before a complete prompt.
  The name column spans 37 decoded characters including padding. Count
  runes because Cyrillic characters use multiple UTF-8 bytes. Keep only the
  confirmation type, never the roster. A later direct response to another
  command cannot close this list. An earlier pending `где` owns the first
  complete list. Queries with arguments use ordinary reply matching.
- For a timed-out paced batch, follow only the last line handed to the writer.
  Record its one-based index and split earlier steps from its queue and
  answer durations. A withdrawn step cannot replace a sent ticket. A matched
  recall can describe a room, an anti-magic refusal or a casting failure.
  The three known standalone failures also occur for other spells. Keep
  older casts eligible for FIFO matching and stop a failed recall before
  sending dependent steps. Never promote generic failure text to evidence.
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
