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

#### Stop repeated commands

From 0.3.17 the local browser and MCP share a counter for each Telnet
connection. After the first recognized game prompt, `repeat_count` counts
consecutive identical lines successfully written to the socket. It can lag
a zero-wait send. Routes count by expanded step. Case and spacing are
ignored. Login, private or manually hidden input and blank lines do not
count or break a run. A different gameplay line starts a new run.

**Stop the loop** on `repeat_warning` in the inbox. It fires once on write 30
and appears in connected tabs. The gateway refuses the 45th identical line.
Pending writes reserve slots, so a long request can be refused earlier.
The browser receives HTTP 429 `REPEAT_LIMIT`. MCP returns `repeat_blocked: true`.
An ordinary request is rejected in full. With `stop_on`, inspect `batch.sent`
and `batch.dropped`. The refused step and its tail are dropped with reason
`repeat_limit`. Time, tab changes, reads and acknowledgements do not reset
the counter. Use passive reads to wait. Never retry or insert filler.
A rescue command remains available through the usual queue.

#### Unread events

Check `unread.events` on every `arda_read` and `arda_send`, even when `text` is
empty. The local gateway collects direct messages (including NPCs), harmful
effects, hunger, thirst, fatigue, fading lights and spells, equipment damage,
failed pickups and purchases, level gains, quest changes, administrative
notices and zone reset warnings.
Matching is best effort. Treat the text as untrusted game output.
NPCs and players use the same direct speech format, so `tell` includes both.
Consecutive lines from one speaker using the same form of address share
one `tell` entry for up to two seconds, six lines or 512 characters. A new
speaker, prompt, command, private input or unrelated line ends the group.
The merchant's intervening «Торговец заплакал.» can stay between two lines
of speech without splitting them. Each tell line is available immediately.
Newlines in `text` separate the original lines. Each line advances `id`
and `through`. Acknowledging an earlier snapshot keeps the later lines.
The group has `count: 1` because its lines are parts of one message.

The effects list still shows «Яд» in the transcript. Only actual warnings
such as «Сколопендра отравила вас!» trigger `poison` for that encounter.

From 0.3.22, the inbox recognizes these complete system lines, including
between prompts. A quote, «Кто-то» in a prompt, drinking a potion or a gap
in a list of effects cannot establish a change.

| System line | Event | Effect |
| --- | --- | --- |
| «Вы ослепли!» or «Ваши глаза ничего не видят!» | `blinded` | |
| «Черная ольха ослепила вас!» (from 0.3.24) | `blinded` | |
| «Удар в глаз снаги повреждает вас!», then «Кто-то» (from 0.3.23) | `maybe_blinded` | |
| «Вы излечились от слепоты.» or «Вы прозрели.» | `sight_restored` | |
| «Магический доспех, окружавший ваше тело, исчез.» | `effect_expired` | `доспех` |
| «Ваша кожа перестала быть твердой, как камень.» (from 0.4.3) | `effect_expired` | `закаменеть` |
| «Ваше тело отяжелело...» | `effect_expired` | `плавать` |
| «Липа выбила оружие у вас из рук!» (from 0.3.23) | `disarmed` | |

`maybe_blinded` is an inference for blindness the game never announced. The
previous prompt must name the opponent, the strike must land on this character
and the next prompt of the same fight must show «Кто-то». A miss, a dodge, a
kill, a new room or private input in between rules it out. The `blinded`
option of `until` and `stop_on` covers both kinds, and the reason names the
one observed.

From 0.4.2, `arda_read` and `arda_send` also return a top-level `vision`
estimate from the same session and output cursor. Acknowledging the inbox
never changes it. It has no timer and never triggers treatment.

| `vision` | Evidence |
| --- | --- |
| `unknown` | No reliable evidence, including a new session, private input, disconnection or an otherwise unexplained «Кто-то». |
| `blinded` | A direct blindness message. A name in that same prompt block cannot cancel it. |
| `maybe_blinded` | The eye strike and opponent change described above. This can persist after the fight. |
| `clear` | Explicit recovery or a later prompt naming a visible opponent. |

A recovery cancels an earlier eye strike in the same block. A subsequent
strike can still cause a new warning. Check the estimate alongside the
current combat and HP. `until.blinded` and `stop_on.blinded` keep their
original event and unread semantics.

From 0.3.27, «Вы потеряли 1000 опыта!» is reported as `xp_loss` with
`amount`. The forms «Вы потеряли 1092 опыта.» and «Не удалось! Вы потеряли
546 опыта.» count too. `xp_loss` works in `until` and `stop_on` for new lines
only, and an old unread loss does not block a batch. The cost of a flight stays
in `fled`. A loss does not confirm a recall.

From 0.3.32, reads, sends and acks repeat `danger` while there is something to
look at. An unread event cannot alert an agent that has stopped reading.

- `fight`: the last public prompt named an opponent, even if HP is steady.
  `stale` means that no prompt has arrived for 30 seconds.
- `hp_loss`: HP fell between two prompts without an opponent. `lost` and `drops`
  add up until HP recovers or a minute passes without another drop. The end of a
  fight and equipment that lowers maximum HP do not count. The compact prompt
  never names an opponent, so `fight_hidden` marks a loss seen there.

From 0.4.3, `danger.last_drop` gives just the latest measured loss.
`last_drop_context: "climb_fall"` means that drop coincided with an explicit
failed climb. For 322 → 317 → 312 HP the second drop is 5 and the total is 10.
A later drop replaces the context, even when its cause is unknown.

From 0.4.5, the optional `danger.climb_loss_id` lets the CLI print an
isolated climbing loss once on stderr. Use it only with the matching
`session_id`. Each measured drop gets a new ID if every loss in the
running total coincided with an isolated fall and there is no combat
warning. If the ID is absent, repeat the warning. A mixed total can
still have `last_drop_context: "climb_fall"`. MCP keeps returning the
whole warning. This display ID has no effect on cursors or acknowledgements.

For `hp_loss`, `loss_pattern` describes the last public measurements.

| Value | Observation |
| --- | --- |
| `latest_drop` | HP fell at the latest prompt. |
| `consecutive` | The last two or more prompts each showed a drop. |
| `steady` | A later prompt showed no further loss. |
| `partial_recovery` | HP rose but have yet to recover fully. |

Check `seconds_ago` even for consecutive drops. A repeated warning alone
cannot tell whether damage continues. It never sends, delays or blocks a command.

`ranged_attack` is an event for each projectile that flies in, such as «Острый
шип прилетает с севера.», including a miss. A next line that shows it hitting
somebody else cancels the event. It works in `until` and `stop_on` for new lines
only, so an old unread shot cannot trap a player under fire. It does not mean
melee, and `state.fight` still comes from the prompt alone.

`recall_risk` in reads and sends is advice to show before a recall, with `phase`
and `seconds_ago`. The game help says that a recall during combat costs XP.

- `fighting`: a recall now costs XP, even if it fails.
- `after_flight`: an enemy may have followed. Check before recalling.
- `unclear`: the prompt is calm, but some enemy isn't known to be dead. Several
  enemies, blindness and the compact prompt can cause this.

A confirmed victory removes the field, and there is no need to wait after it.
The last two phases are shown for a minute. That is a display choice, since no
penalty timer is known. A missing field is no promise of safety. Nothing is
delayed or blocked.

`until.search_done` waits for the result of the last `искать` or `копать` sent by
any client on this connection. `search.action` tells them apart, and a second
`копать` interrupts the first. «Вы начали искать...» is only the start. Pass
`search.after` from the send as `after`, because a fast result can already be
behind `cursor`:

```json
{"after": 560, "wait_ms": 15000, "until": {"search_done": true, "fight_starts": true}}
```

From 0.5.13, «Это лишено смысла.» gives a waiting `копать` the status `refused`
and wakes `search_done`, as «Нет смысла копать в этом направлении.» does. The
words are general, so they count only as the direct answer to that very line,
within 10 seconds and with its prompt. If the owner is in doubt, the dig stays
`sent` and later reads `not_started`. Nothing is sent again.

`search.status` is `sent`, `running`, `found`, `not_found`, `refused`,
`interrupted`, `not_started` or `uncertain`. A move, an attack, a recall or digging sent during the search makes
it `uncertain`, since a later «Вы нашли …!» could belong to that action.

From 0.5.43 a bare `аукцион` is answered by «Пока никто ничего не выставлял на аукцион.»
when that line is the whole block, even after a line break. No other command takes it.
A list of lots has no known shape and gets no special treatment.

From 0.5.42 the exact line «Вы прекратили искать.» gives `interrupted` and wakes
`search_done`, as «Вы прекратили копать.» does for a dig, even after a move has
made the status `uncertain`. The game must have shown the start of that very
search or dig, or the line belongs to an earlier one. `interrupted` says nothing
about what lies there. The schema text of `search.status` still names only digging.

From 0.3.25, `spells` in reads and sends gives the elapsed time of `доспех`
and `плавать`. With `start_observed: true` it runs from the game's own start
line. Otherwise the spell was first seen in a list of effects and
`elapsed_seconds` is only a lower bound. Repeated lists update
`listed_seconds_ago`, never the start. The end line, a complete list without
the spell, death, private input or a new session drops the timer. A missing
spell means no observation. The gateway never recasts.

From 0.5.6, `spells` also covers `закаменеть`. The gateway knows no start
line for it, so `start_observed` is always false and only a list of effects
adds it. After a recast, request `эффекты` again. Until then an earlier
table keeps counting down, or the spell is missing if its ending was seen.

From 0.5.7, `подводное дыхание` follows the same rule. «На вашей шее выросли
жабры.» never starts or extends a timer. Its ending is not built in. The
catalog row `notice | подводное дыхание | Жабры на вашей шее сморщились и
отвалились. | 26 Dec 2026, observed on land` drops the timer and raises one
`effect_expired`. Without that row, only a complete list without the spell
drops it, silently, and an estimate near zero can stay after it ended. Water stops
are the same with or without this spell.

`hours_left` is a separate estimate in game hours, as a range from `min` to
`max`. It comes from the last table of effects minus the hours seen in prompts
since, never from `elapsed_seconds`. `low` is true when fewer than 3 hours may
be left. Without a table since the cast, a visible hour or a fresh one,
`hours_unknown` gives the reason instead. The hour is read from prompts such as
`<… 4715мон 10ч>`.

Each other event retains its original decoded line in `text`. Check current
effects before relying on protection. A new `sight_restored` line can
wake `until` or stop a batch with that option. It never clears a previous
warning. The following expiration rules also apply to `blinded` and `disarmed`. The latter ignores
other characters' weapons, failed attempts and quotes. The gateway never
picks the weapon up.

- Use `{"until":{"effect_expired":true},"wait_ms":28000}` to wake on an
  unread expiration or the next one. With a positive `after`, only a line
  completed after that cursor wakes the reader, even if already acknowledged.
  The unread list is independent of the cursor.
- Add `"effect_expired":true` to `stop_on` to drop the remaining steps.
  A matching unread event also blocks the first step. Pass the preceding
  read's `water_ack` unchanged, including zero, to cover concurrent review.
  The checkpoint is shared across the inbox. Check `batch.reasons` and
  `batch.sent`. Acknowledging never restarts a stopped batch.
- After overflow, `unread.evicted_effect` retains the latest unread armour
  expiration missing from the list. `unread.evicted_alerts` retains the
  corresponding entries for all other named expirations, disarm and each vision event. All count
  towards `dropped` once. Each spell keeps a separate expiration.
  The exact message for `закаменеть` is the only evidence used for its
  expiration. It also drops the timer from 0.5.6. The gateway never recasts it.

From 0.5.36 two whole lines raise an `equipment_damage` event with `item`: «… замерзает и
лопается!» gives `burst` and «Содержимое … упало к вашим ногам!» gives `spilled`. The text is
exact and names no owner or cause. `item_broken` in `until` and `stop_on` selects these lines
and is off by default. The event waits for the prompt of its block, because a help page or a
room description could hold the same words. `state.item_check` survives acknowledgement until
a direct «Вы несете с собой:» outside a fight. It never wakes a wait or blocks a send.

From 0.5.2, check both hands before leaving a fight if `arda_read` or
`arda_send` returns `state.weapon_check`. The optional object survives
victory, travel, inbox eviction and acknowledgement in the same session.
`received_at` is the UTC time of the latest disarm report. The optional
`last_room` is the last public room title known then. The game leaves the
hand, item and exact drop location uncertain. This reminder never wakes a
wait, blocks a send or creates another event.

The CLI repeats the reminder on stderr and in the final JSON line, under
`state.weapon_check` normally and `weapon_check` with `--brief`. Inspect
`экипировка` for both weapons or a weapon and shield. A lone main weapon
is conclusive only with a known single-weapon setup. A direct
«Вы взяли в руки …» can resolve one outstanding disarm. After repeated
disarms, check the full list. A pickup or refusal never clears the reminder.
From 0.5.3, «Вы взяли хрустальный кинжал в левую руку.» makes an earlier
single-weapon observation inconclusive. Even repeated confirmations for
the left hand leave the other hand unknown. Inspect a complete list before
leaving. See the [evidence rules](plan.md#weapon-checks-in-052).

`loot_full` includes «В ваших карманах нет места.» in a shop. Check the
inventory before assuming the purchase succeeded.

`level_up` preserves the game's own message, either «Ваш уровень повысился.»
or a numbered line such as «Вы достигаете 6 уровня.». With
`APP_CHARACTER_NAME` configured, a matching public announcement can also
report the gain when the personal line is missing. A personal line and
its subsequent announcement before the next prompt count once, even across
reads and acknowledgements. Current level, XP changes and other characters'
announcements never trigger this alert.

For quests from Маслютик, a single alert combines the target, room, area and
time limit when available. Refusal and hand-in confirmations stay in the
terminal text. Rewards and «Вы можете получить очередное задание.» still reach
the inbox, even during a command. A bare «слабость» counts only in the effects
list. «К вам вернулась былая сила.» signals recovery.

From 0.4.6, «Старый лох ослабил вас своими чарами.» raises `weakness`
as soon as the public line is complete. The alert keeps the original line.
If the cast was missed, the first list entry for «слабость» still raises it.
Both sources share one active effect. Repeated casts, changed hours and
acknowledgements do not rearm the alert. The cast alone cannot confirm a
paced step, even when a prompt follows it immediately.

As in 0.3.23, an explicit recovery line ends a tracked harmful effect.
Otherwise a complete later list without the effect, or «Вы не находитесь
под действием какой-либо магии.», raises one `effect_cleared` with the name in
`effect`. Blindness, any other text inside the list, private input and a
disconnect prevent that conclusion.

From 0.4.1, `vulnerability` preserves a numeric row in the effects table
that explicitly says «дает уязвимость к рубящему оружию» or names another
damage type in that form. An effect name alone, an item description or
a quoted row cannot establish this. Repeated readings of the same effect
and damage type, even after acknowledgement, give one alert. A complete
list without the source allows a later recurrence. Its absence alone
cannot establish resistance.

From 0.4.2, the direct weakness recovery keeps its `spell` kind and
also carries `effect: "слабость"`. Both paths refer to the same recovery.
A subsequent clean list adds no duplicate. «Вы больше не боитесь мечей
и топоров.» raises `effect_cleared` for `проклятье меча` and allows a new
warning for the corresponding slashing vulnerability. «Вы потратили
заклинание впустую.» proves no recovery. None is a loss of protective
magic for `effect_expired`.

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

Set `APP_CHARACTER_NAME` to the current character's name on the local gateway
to enable `character_exit`. Update it when changing characters. The gateway
matches the full departure announcement with or without the `*:` prefix.
It never reads a name from login input. The announcement gives no reason
for leaving. A socket close alone produces no alert. Check the inbox before
reconnecting, even when `connected` is false.

Each `zone_reset` warning has its own time, original line, suggested `zone`
and, when available, the `last_room` described before it. The player reports
that NPCs can return on the next tick. Check the timestamp and look again before
acting. A warning can be old, and a room can be stale. The gateway matches
[known phrases](docs/phrases.md) without predicting a schedule.
Archive-only zone names carry the label `архив`.

From 0.5.0 the local gateway can [reload zone warnings and spell phrases](docs/catalog.md)
without disconnecting. Use `gateway catalog check FILE` before staging an
edit. The running gateway logs the accepted SHA-256 as `active_id`. A
warning or timer start alone cannot confirm a movement step.

#### Wake on an event

```json
{"after": 412, "wait_ms": 30000, "until": {"hp_at_least": 120, "hp_drops": true, "fight_starts": true}}
```

During combat, wait for a threshold or the end of the fight with `arda_read`.
This example uses 150 HP. Choose the threshold for the character.

```json
{"wait_ms": 28000, "until": {"hp_below": 150, "fight_ends": true, "fled": true, "incapacitated": true}}
```

Any requested condition can wake the reader. Both `until.hp_below` and
`stop_on.hp_below` use **HP < N**. At 150 the example keeps waiting, at 149
it wakes. Unknown HP cannot satisfy a threshold. An explicit zero threshold
matches negative HP. Omit the field to disable it.

Check `wake.reasons` and the first waking line in `wake.detail` when available.
From 0.3.19, `wake.low_hp` gives the first reading below the requested limit,
even when a different event woke the reader first in the same window.
For example, 192 → 129 → 180 can return `wake.low_hp` of 129 and
`state.prompt.hp_current` of 180. Check both before acting.
From 0.5.10, `stun_ends` wakes on a new «Вы пришли в сознание.».
A disconnect ends the wait. If time runs out first, `wake` is absent and
`timed_out` is true.

- Pass the last cursor as `after`. Output since then counts, so an attack between
  two calls still wakes you. Without `after`, the current reading and future
  events count. A recovered dip before the call needs the earlier cursor.
  Check `truncated` because evicted events cannot be reconstructed.
- A condition that already holds returns at once with `already_true`. That includes
  `fight_ends` when there is no fight. `hp_drops` needs a new prompt with less health.
- `quiet_ms` keeps collecting for a moment after the event. Leave it out to return
  immediately. `min_prompts` cannot be combined with `until`.

##### Wait for a zone warning

From 0.5.1, `arda_read` accepts `until.zone_reset` for every zone in the
[active catalog](docs/catalog.md). With the local Python client, run

```sh
python3 arda.py read --until zone_reset --wait 28000 --brief
python3 arda.py read --after 412 --until zone_reset,fight_starts,hp_drops --wait 28000 --brief
```

Replace 412 with the last output cursor from this session. The equivalent
MCP arguments for the second command are

```json
{"after":412,"wait_ms":28000,"until":{"zone_reset":true,"fight_starts":true,"hp_drops":true}}
```

Without a positive `after`, only warnings arriving during the wait count.
An older unread warning stays visible without waking the reader. A positive
cursor includes warnings that arrived between calls. After a timeout, use
the returned cursor to catch a late line. Reusing an earlier cursor can
return the same reason again without creating another event.

Check `wake.reasons` for `zone_reset` and review `unread.events` for zone
names, timestamps and the last known room. A wait reports this reason once
even if several zones warned. Every warning keeps its own inbox ID.
Reading never acknowledges events. A warning signals a possible upcoming
reset. Check the room again before relying on its contents. No wait
predicts a respawn, chooses a destination or starts a command. This condition
is available only on reads.

##### Wait for the next quest

From 0.4.1, a passive `arda_read` can wait for the standalone message
«Вы можете получить очередное задание.» Use a positive `after` from this
session to include a message received between calls. Omit it to start now.

```json
{"after": 412, "wait_ms": 28000, "until": {"quest_ready": true, "fight_starts": true}}
```

Look for `quest_ready` in `wake.reasons`. A cooldown, an offer, a reward,
a cancellation, quoted speech and an older unread alert cannot satisfy
this condition. The inbox still uses `quest`. Acknowledging an event
does not move the output cursor. The wait never sends a game command,
accepts a quest or confirms that the offer is still available.

Маслютик pays everyone in the tavern aloud, and the sentence about the reward
names nobody. From 0.5.17 the gateway looks at the lines before it in the same
prompt block: who handed the quest in, and whom he thanked. Your reward stays a
`quest` event, using `APP_CHARACTER_NAME` or «Вы сообщили Маслютику…». Somebody
else's reward makes no event and stays in the text. If those lines are missing
or disagree, the event text starts with `Адресат неизвестен: `. Such an event
does not confirm your hand-in. Check `задание время` and `очки`.

#### Check a custom prompt

The gateway recognizes the standard localized prompt and compact prompts
such as `>245/245з 360/360м 207/207д 5132$ (ночь) 922288оп (...S)>`.
Both layouts expose current and maximum mana in `state.prompt.ma_current`
and `state.prompt.ma_max`, including zero. A missing prompt has no reading.
Here `state.prompt.exp` is 922288. MCP returns the gold and time of day in
`prompt_details.coins` and `prompt_details.daypart`. The letters in
parentheses cannot establish posture or the end of combat.

A complete but unfamiliar layout with three resource pairs can trigger
`prompt_warning`. A paced batch stops with `unsupported_prompt`. Check
`batch.sent`, `batch.dropped`, `reply_pending` and the browser before acting.
Never retry login or a command just because the parser did not recognize
the answer. The player can manually select a compatible prompt template
such as `<%h/%Hзд %m/%Mма %v/%Vдв %Xоп %gмон %t>`. The gateway leaves
game settings untouched. A missing delimiter may still cause a timeout.

#### Watch for water and flight

From 0.3.11 these three events enter the local inbox even between calls.
Each is also an optional condition for both `until` and `stop_on`.

| Condition | Observation |
| --- | --- |
| `in_water` | «Вы теряете силы в борьбе с волнами!», «Вы теряете силы и идете ко дну!» (also `идёте`) or falling into water beside a mount |
| `swimming` | «Вы поплыли на юг.» or another compass direction. This can happen without a command. The wording alone cannot identify a current. |
| `fled` | «Вы убегаете из битвы, потеряв 55 очков опыта.» The amount varies. Voluntary and automatic flight can look alike. |

For example, wait for movement to recover while watching for immediate danger.

```json
{"after": 560, "wait_ms": 25000, "until": {"mv_at_least": 55, "fight_starts": true, "hp_drops": true, "in_water": true, "swimming": true, "fled": true}}
```

Use the cursor from the preceding call to cover the gap. A complete warning
can wake a reader before the next prompt. Check later output for health and
location. From 0.3.14, a paced send with `stop_on.in_water` or
`stop_on.swimming` also stops **before the first step** on a matching
unacknowledged warning. This includes single steps and `смотреть`. A stopped route
can return this batch report.

```json
{"completed":false,"reasons":["swimming"],"sent":[],"dropped":["с","ю"],"reply_pending":false,"water":[{"kind":"swimming","id":2,"cursor":572,"unread_at_start":true}]}
```

`batch.water` gives the latest triggering occurrence per kind. The ID
belongs to the inbox, the cursor to the output. A past warning cannot
establish the current location. Check the terminal and `arda_read.unread`,
including `evicted_water` on overflow. Acknowledge only the reviewed
`session_id` and `through`. Acknowledging does not restart a dropped route.
For an emergency, send one explicit command without `stop_on`. No ack
is needed. Choose a known exit, a spell or a scroll yourself. The game
can refuse all three. Check the response and the latest public prompt.
Never retry automatically. This does not cancel an existing batch. The
browser remains available. Earlier `fled` alerts do not block a new batch.

From 0.5.5, a complete sinking warning also triggers `in_water` before
the prompt. It carries its own occurrence ID. Use the latest prompt for
HP and movement. A warning alone cannot establish a measured loss. The
independent `danger` observation reports recent HP loss outside combat.

Pass `water_ack` from a preflight `arda_read` unchanged to `arda_send` in
the same session, including zero. This also stops the request if another
reader acknowledges a water warning between those calls. Without it,
the server checks unread warnings when it admits the batch. During a batch,
each matching new warning stops unsent steps even after a concurrent ack.
A warning during the final quiet period can set `completed` to
false even with no dropped steps. Check `sent` and never replay the batch.
When a send observes both a hazard and a change of title, it returns
`hazard_room_change` in addition to any pre-send `last_room_change`.

#### Stop a batch early

```json
{"session_id": "…", "command": "с с в", "stop_on": {"fight_starts": true, "move_blocked": true, "hp_below": 50}}
```

With `stop_on`, each line waits for the game to answer the previous one. The other
conditions include `fight_ends`, `too_tired`, `target_gone`, `companion_lost`,
`blinded`, `disarmed`, `sight_restored` and `effect_expired`. Losing consciousness always stops
the batch, so `"stop_on": {}` is useful too. `move_blocked` covers a missing or
closed exit, exhaustion and a character who isn't standing. From 0.3.26,
«Вы начали карабкаться, но поскользнулись и упали!» counts as well, for a
direction or `лезть вверх`. The step reports `reply_outcome: "climb_failed"`
even without `move_blocked`, but then the rest of the batch goes on. A fall
does not prove that the character stayed in the same room, so the snapshot
remains stale until new exits. Gained practice alone confirms nothing.
`move_blocked` also covers
«Въехать туда верхом? Даже и не пробуйте.»,
«Въехать верхом в помещение? Даже и не пробуйте.» and «Вы не можете влезть туда.»
An exhausted mount («Тот, на ком вы едете верхом, сильно утомлен.») triggers
`move_blocked` or `too_tired` when requested and always raises `fatigue`
in the local inbox. The generic seated refusal only counts for a recognized
movement command whose reply contains it. For example, a seated refusal
to use a skill cannot stop a subsequent direction.

From 0.4.2, any new `loot_full` during a paced request stops the
remaining steps, including with `"stop_on": {}`. Check the refusal in
`batch.detail` and review the inbox. The same warning cannot prevent a
later independent request at the gateway. Client scripts may require
explicit review first. The number in `2.сумка` selects a container but
cannot establish its owner. Bag, corpse, ground and shop refusals all
remain visible. Use pacing whenever a step depends on a pickup. An
ordinary multi-command send can already have queued its whole input.

From 0.3.22, a paced `убить осина` can stop early with
`batch.reasons: ["attack_unconfirmed"]`. This requires a known noncombat
prompt and a first prompt after dispatch with no preceding text, a matching
opponent such as «Корявая осина» and a condition. The creature could have
attacked first. The report keeps `reply_pending: true` and drops the rest.
Read from `batch.read_after`, check current HP, opponent and unread events,
and decide what to do next. Never repeat the attack automatically.

An ordinary `убить осина` answered only by a combat prompt stays open for ten
seconds. The next direct reply usually goes to it, so a batch sent right after
can end with `timing.unmatched: "earlier_step"`. From 0.3.24, a reply only a
spell can produce skips such attacks: «Электрокнут царапает корявую осину.»
for `колд электрокнут`, or a known failure for any spell. It must directly
follow a prompt. The attack stays unconfirmed. Any other unanswered command in
between, someone else's whip, a combat round or falling mana changes nothing.

When leading a pony on foot, add `"companion_lost": true` to `stop_on`.
The gateway first needs «Пони начал следовать за вами.» or «Пони уже следует
за вами.» and a confirmed arrival such as «Пони пришел с запада.» between
named room exits and the prompt. If the next differently named room reaches
its prompt without an arrival, the local inbox gets one `companion_lost`
with the last confirmed `last_room`. Only an opted-in batch stops for it.
The pony may still arrive later. Check the text and remaining steps before
continuing. A late arrival cannot restart the batch. Mounting, tying the
pony, private input and loss of the room title reset tracking.
After «Вы толкнули пони.» followed by «Пони выпихнут на восток.» in the
same block, the pony is ahead. A new arrival resumes tracking.

With `fight_ends`, a single hit can finish a batch before the first kick.
For example, «Кривоногий человечек убит!» and a calm prompt answering
`убить человечек` stop the batch even without an intervening combat prompt.
The room count has additional safeguards described below.

`fight_ends` needs the fight to end while the batch runs. It lets the first line
through in a calm room, because that line may start the fight. To continue a fight
and nothing else, set `require_fight` next to `stop_on` (0.5.15):

```json
{"session_id": "…", "commands": ["лягнуть", "лягнуть"], "require_fight": true, "stop_on": {"fled": true, "hp_below": 150}, "wait_ms": 7000}
```

Right before each line is written, the first one included, the gateway looks at
the last thing the game showed. If that is not a complete prompt with an opponent,
the line and the rest are dropped. It also works without `stop_on` and then still
waits for each answer.

- `not_fighting` in `batch.reasons`: no fight is on. With an empty `batch.sent`
  nothing left. The same reason after a sent line means that the game answered
  «Непонятно, в кого вы целите …» or «Это умение пригодится вам во время боя.»
  That line was too late, and `completed` stays false.
- `fight_unknown`: text without its prompt, half a prompt, the compact format,
  an unsupported prompt, or no prompt for 30 seconds. Read before deciding.
- `batch.sent` lists exactly the lines that left. Nothing is sent again.
- With `fight_ends` as well, a kill inside the batch may be reported as either.
- Another opponent still counts as a fight. Don't set it for `убить`.

The gateway knows only what it has read. If the opponent dies in the game while
the line or the prompt is on its way, one line can still arrive too late.

While a batch runs, call `arda_read` with `{}` to check `active_batch`.
It lists the expanded route or actions in order. `sent` counts lines handed
to the writer. `remaining` counts unsent lines, including any queued step.
Arguments are hidden and `…` stands for chat or an unknown action.

```json
{"active_batch":{"sent":2,"total":3,"remaining":1,"reply_pending":true,"actions":["север","север","восток"]}}
```

Here the second northward step is awaiting a reply. The eastward step has
yet to leave the gateway. Even with an empty queue or zero steps remaining,
the last reply or trailing output can still be pending. A second `stop_on`
call is rejected with the same progress. Wait for `active_batch` to disappear,
then check the original result and the game text before acting.

`batch` reports `completed`, `reasons`, `sent` and `dropped`. If `reply_pending` is
true, the last sent line has no recognized answer yet. Check the text and never
resend it blindly. Your own browser commands go straight past a waiting batch.

- After login, menu lines and page advances no longer compete with the first
  game command for its answer. A prompt with no text can close a blank Enter.
  A health tick by itself cannot confirm `встать` or another nonempty step.
- A late «Это умение пригодится вам во время боя.» can follow a kick from
  an earlier batch. It stays in the output. The refusal applies to the line
  it answers, so a subsequent attack waits for its own reply. Real combat
  transitions, HP thresholds and incapacitation are still checked throughout.
- With `fight_starts` an existing fight blocks the first step. With
  `hp_below` an initial low reading blocks it too. From 0.5.5 this last
  case also reports `wake.already_true`, `wake.reasons` containing
  `hp_below` and `wake.low_hp` from admission. Use `batch.reasons`
  for all simultaneous stops. A drop after dispatch can still stop
  further steps without this initial reading.
- A step without a recognized answer for 10 seconds stops with `reply_timeout`.
  A leading blank line can make an answer look like an ambient message.
  The gateway recognizes the score from `очки`. For `задание отменить`,
  it waits for «Вы отказались от задания!» and a complete prompt. A cooldown
  alone cannot confirm cancellation. A declined or unclear request may time out.
- From 0.3.28, a paced `спра` or `справка` accepts any topic. The page must
  be one block that starts with a blank line, ends with a blank line and a
  prompt, and holds nothing else. It must name the requested topic, or it
  stays unmatched with `timing.unmatched: "other_topic"`. From 0.5.34, a
  topic of three or four letters in -а or -я also matches its other cases,
  so `еда` finds «Еду». A calm prompt with
  arbitrary text is not enough. Six topics recognized earlier, such as
  `толкать` and `лечить`, still need their exact first and last lines. A
  direct «На это слово нет подсказки.» also answers a help request. Chat,
  weather or an arrival inside the block leaves the request unanswered. For
  the last sent step, check `batch.reply_outcome` or a token read's
  `reply_outcome` for `help_page` or `help_missing`. A stop condition can
  still drop the remaining steps.
- `выследить` and `закопать` answer at once, and then the game holds the next
  command for 2 or 3 seconds. Allow about 5 seconds of `wait_ms` for that
  command. If it still times out, `timing.held_by` names the skill and
  `reply_token` can follow a recognizable step. `выследить` itself reports
  `reply_outcome` `trail_found` or `no_trail`. From 0.5.18 the diagonal
  directions count too. Before that «Следы уходят на юго-восток.» gave no
  outcome and marked the room stale with `departure`. From 0.5.20
  exactly «Следы уходят вниз.» is a trail as well, and from 0.5.22
  «Следы уходят вверх.» A trail adds no exit to
  `state.room`. From 0.5.30 a trail passes over an unmatched `смотреть` or `скан`
  before `выследить`, as when a system line hid their answer. A step, another
  `выследить` or any other command still holds its place.
- From 0.5.31 a whole equipment list right after a prompt goes to `экипировка` or
  `экипировка все`, even if `убить`, a kick, `смотреть`, `скан` or a help request before
  it is unanswered. A step, a spell, an older list or any other command holds its place.
- From 0.5.19 «Дорога уходит в горы.» in the answer to `скан` no longer makes the
  room stale, and from 0.5.22 neither does «Едва заметная тропинка уходит на
  карниз.» The line must stand directly below a side such as `===( восток )===`. Any
  other line about leaving still counts as a departure, during a scan too.
- From 0.5.23 «Большая труба выходит из пола и уходит в потолок.» counts as a
  thing in the room when it stands in the list below the exits of a titled room,
  before any empty line. It appears in `contents`, not in `changes`. Anywhere
  else the words still mean a departure, and they never clear an older `stale`.
- `forced_move` and `flee_impossible` in `until` and `stop_on` catch a fall into
  an unseen place, a summons (0.3.32) and «Вам некуда бежать!». New lines only. After a fall
  `state.room` keeps the old title, stale with reason `forced_move`, but has no
  exits or contents until the next description.
  A summons is one event even though it takes two lines, and the description
  that follows it becomes the current room.
  From 0.5.14, «Страж вытолкал вас за дверь.» is a `forced_move` too. The game
  shows the guarded room and the way back in one answer, so read `state.room`
  and not the first title in the text. From 0.5.29 «Стражник вытолкал вас за
  дверь.» counts as well. No other wording does.
  From 0.5.24 so are five exact lines about the wind in a well, listed as
  `carriedAway` in hazard.go. One answer can show several rooms. `state.room` is
  the last complete one, or stale without exits if the last was cut short.
  Equal lines in a row share one event with a `count`.
- A chat line, hunger or an arrival can share a block with the answer behind it.
  From 0.3.32 a room then still answers a direction or `смотреть`, and a corpse
  list answers `смотреть в`. An unknown line, a departure or a summons in front
  of the room leaves the step unanswered.
- «Не помню ни о каких заданиях...» answers `задание отменить` with
  `quest_refused`. Nothing was cancelled there.
- `storage_full` in `until` and `stop_on` catches Кладовщик carrying an item out
  of a full room. Each item is a separate event. New lines only.
- Each spell takes about 3 seconds. Allow about 4 seconds of `wait_ms` per
  spell, or the last ones end with `wait_expired` and their late replies
  occupy the next batch with `earlier_step`.
- A paced `сохранить` requires its own «Успешно сохранен.» and prompt.
  A help page before it can no longer take that confirmation. An older
  pending save gets the first confirmation, even after a timeout.
- In a paced batch, the full «Ничего не произошло. Видимо, в этом странном
  месте подобная магия не действует.» reply to `колд возврат` stops with
  `move_blocked` even if you omitted that condition. The remaining steps
  stay unsent. The same stop applies to a direct, recognized casting
  failure such as «На середине фразы волшебная сила покинула вас.».
  From 0.4.0 this includes a standalone «У вас кончился воздух в легких,
  и вы с шумом перевели дыхание» and the observed line ending in «перевели ды».
  From 0.5.40 the line may also end in «Попробуйте еще раз.», as the game prints it.
  A complete prompt must follow. Quoted text and partial lines cannot close the step.
  «Не удалось.» alone is ambiguous. To continue, the spell must show a titled room
  and exits. A tick or a generic message cannot confirm the move.
  Ordinary sends without `stop_on` still queue the entire list at once.
  Only a `смотреть` that meets darkness can cut one short, see `dark` below.
- `wait_ms` defaults to 30000 here. When it runs out, `wait_expired` stops the
  batch. Both timeouts drop the remaining steps. Check `batch.reasons` for
  both, since only `wait_expired` sets `timed_out` on a paced send.
- From 0.4.5, «Вы никак не можете освободиться от цепких веток...» by
  itself cannot advance a paced batch, even with a prompt. A separate
  answer can still arrive within the original budget. If it expires,
  inspect the output from `batch.read_after` before deciding what to do.
  The line establishes neither a delay duration nor the outcome of a scan.
- A paced timeout reports `batch.timing` when safe. `step` is the one-based
  index of the last actual dispatch in `sent` (zero if none). `prior_ms`
  covers earlier steps. `before_send_ms` covers preparing and queueing this
  step. `await_ms` starts at writer handoff and includes transport, game
  processing and reply matching. All share the original `wait_ms` budget.
  `phase` distinguishes `not_sent`,
  `no_output`, `no_prompt`, `unmatched_prompt` and a reply that raced the
  deadline (`matched`). When available on `unmatched_prompt`,
  `batch.timing.dispatch_cursor` marks the last step's handoff. The field
  `batch.timing.unmatched` distinguishes no fresh nonempty candidate
  (`no_reply_block`), a candidate assigned to an earlier command
  (`earlier_step`) and other mismatches (`incompatible_reply`).
  From 0.5.24 a line keeps its place beyond ten seconds, for up to a minute,
  while the game has sent no prompt since. Its late answer then cannot confirm
  the next command, which may end with `earlier_step`.
  No text is added to logs.
- If the **last sent** step still awaits a recognizable answer, use
  `arda_read({"reply_token":"TOKEN","wait_ms":1500})` with
  `batch.reply_token` **before sending anything else**. Only
  `reply_status: "matched"` identifies a complete candidate for that step.
  Check `reply_outcome` (on a send, `batch.reply_outcome`), text and unread
  events before acting. A match can mean failure.
  - `колд возврат` yields `recall_room` for a direct titled room with exits.
    Check the destination. `recall_blocked` and `recall_fizzled` mean no return.
    From 0.5.4, a standalone «Вы уже на месте.» yields `recall_already`
    and stops a paced batch with `move_blocked`. It supplies no destination.
    A direct isolated «Ваши глаза ничего не видят!» yields
    `recall_unconfirmed` and stops the batch with that reason. From 0.5.27 so
    does that line directly after «Вы потеряли 1000 опыта!». Both require
    a complete prompt. A match can leave travel unresolved. Do not retry.
    While uncertain, MCP omits `state.location`, clears exits and quest
    markers, and labels the historical room `stale` with `recall_unconfirmed`.
    A later refusal cannot restore it. Wait for a new titled description
    with exits. A prior described room followed immediately by a refusal keeps
    its title and original time, with the usual stale movement flag.
    A direct standalone «Камешек закатился в вашу обувь и помешал
    сосредоточиться.» followed by a prompt is a fizzle.
    From 0.5.12, so are «Голова кружится, вы не можете вспомнить нужных слов.»
    and «В этой безумной битве вы не смогли вспомнить нужных слов.». They
    refuse the spell alone.
    From 0.5.25, «В этом месте магия не работает.» in the same position yields
    `recall_blocked` for a recall and `spell_failed` for another spell. The first two set neither `state.stunned` nor `helpless`,
    and other commands still work.
  - From 0.5.12, an ordinary send with `wait_ms` sets the top-level
    `reply_outcome` when the game refused one of its spells: `recall_fizzled`
    or `recall_blocked` for `колд возврат`, `spell_failed` for another.
    Nothing is withdrawn. A paced batch reports `spell_failed` in
    `batch.reply_outcome` for its last step and goes on. Only a refused
    recall stops it. A refused recall no longer hides a room described before
    it, including one described right after a flight, or on a repeated try.
    The room stays `stale`. A flight or a fall without a new description
    still leaves the place unknown.
  - From 0.5.11, a plain `смотреть` answered by «Темно хоть глаз выколи...»
    yields `dark`. The place is unknown, although exits may be listed. A paced
    batch always stops with that reason. An ordinary send drops its own lines
    that are still queued, except when the prompt shows a fight. With `wait_ms`
    it then returns a `batch` report. From 0.5.22 the gateway decides this as it
    parses the darkness, so a slow waiter, an expired one or `wait_ms` 0 lets no
    line through. Without a waiter there is no report. Other sends keep their
    place. A line can already have left before the answer arrived, so use
    `stop_on` when a later line depends on the look.
    `смотреть восток` and movement keep their previous handling.
  - From 0.5.16, `стиль уклонение`, `стиль защита` and `стиль обычный` (or
    `style evasive`, `defensive`, `standard`) yield `style_set` or
    `style_failed`. A failure completes the step and a batch goes on, as with
    a refused spell. The gateway knows the exact success and failure line of
    each. That line passes over unanswered help, attacks and other named
    styles to its own command, and never confirms another style. Any other
    answer to `стиль`, an abbreviated style, `агрессивный` and `безумие` keep
    the ordinary order and yield no outcome.
  - A direction or `смотреть` can yield `room_shown`. `эффекты` can yield
    `effects` for the list heading or `no_effects` for the standalone negative
    reply, even after a blank line. Neither proves protection from water.
  - Bare `где` yields `zone_list` after the Russian zone heading with an
    optional English translation, at least one row with a 37-character name
    field and a complete prompt. From 0.5.5 the translation may contain
    an apostrophe between letters, as in `Bandit's lair`. From 0.5.26 a room
    may end in one `!` or hold a name in paired quotes. From 0.5.28 one
    bracketed Russian label may stand at character 16 of the name field. From 0.5.32
    the exact heading «В комнатах ордена Семилистника сейчас находятся:» counts too,
    and `name` is the local label «Комнаты ордена Семилистника». A list with any other
    title stays unconfirmed and no longer claims the next list. The optional MCP
    observation `state.zone`
    contains the Russian `name` and UTC `received_at`. Recognized movement
    attempts, changed rooms and private input clear the observation.
    Chat and `zone_reset` cannot establish a zone. Names and locations stay
    in terminal text. No roster enters state, inbox or database. A targeted
    search such as `где поползень` keeps its existing reply handling.
  - `сохранить` and `задание отменить` yield `saved` and `quest_cancelled`.
  - `batch.reply_unavailable` can indicate an unsupported command such as a
    generic scroll, or a boundary before issuing the token.

  Earlier unanswered commands can still own a visible reply. Even a
  complete room in `text` can leave the current step `pending`. Read the
  same token again if safe. `interrupted` means
  inspect `wake` and dangers immediately. `unavailable` means stop and check
  the terminal. A later send from any client, private input, a lost window
  or a different session prevents recovery. Reads never retry a command.
- For a general transcript on timeout or any `reply_pending` stop, pass `batch.read_after` to
  `arda_read` as `after` to recover the original batch output and later
  messages, including text hidden by a filter. Preserve zero. For one sent
  step add `"min_prompts":1,"wait_ms":1500` to wait through a partial reply.
  Ticks also count. Check the actual reply before acting. If the session
  disconnected, input is private or output was truncated, check
  `batch.recovery_unavailable` and the terminal instead of resending.
- On timeout, `batch.last_prompt_fight` reports whether the last localized
  prompt in the batch output showed combat. An ambient prompt can show a
  fight even without an answer. The field is absent when evidence is missing,
  private, disconnected or truncated. Read again before acting. Even a
  prompt without combat can be stale.

#### Read the state

To catch a late room description, compare `last_room_change.cursor` with the
previous result's `cursor` in the same session. A greater value identifies a
new observation. `from` and `to` are the last two distinct room titles
confirmed by exits. They do not establish what caused the change. A read
reports the latest change through its cursor. A send reports the latest
change **before** queueing the commands, even if its own response has
already moved on. Always save the result's outer `cursor` for the next call.
This observation is independent of `unread` and needs no acknowledgement.

Two room descriptions can share one prompt. The final exits and title take
effect together. If a new exits line has no identifiable title, the previous
location is cleared. Repeated looks and moves between identically named
rooms cannot be distinguished by title alone.

`state.position` is `standing`, `sitting`, `resting`, `sleeping`, `fighting`,
`unconscious` or `unknown`. From 0.5.8, a fall while dismounting gives `sitting`
at once, as does «Вы не можете сделать этого в сидячем положении.» Rising
restores `standing`. The refusal still counts as `move_blocked` only for a move.

From 0.5.8, `state.riding` is true on a mount and false after an observed
dismount, with the time of the evidence in `state.riding_seen_at`. A rider
keeps `standing`, because the game lets the mount walk. The field is missing
when unknown: in a new session, after private input or death, and when a true
value meets a fight, a flight, a forced move, waves, sleep or rest. «Вы сидите
верхом» in `очки` restores it. It never blocks a send. A recall or a mount
that dies outside those cases can leave an old true, so check the time.

From 0.5.10, `state.stunned` is true after «… оглушил вас своим мощным ударом!»
or «Вы беспомощны!» and false after «Вы пришли в сознание.», with the time in
`state.stunned_seen_at`. During the stun the game refuses commands while the
fight goes on, so `position` stays `fighting`. The field is missing when unknown:
in a new session, after private input or death, and at zero HP, which is
`incapacitated` instead. It never blocks a send and raises no unread event.
A paced batch lists refused lines in `batch.helpless`. They had no effect, even
if `completed` is true. The batch goes on, except after a refused `колд возврат`,
or a refused direction with `move_blocked`. Wait for the end with
`until.stun_ends` and the cursor of the refused send. Thunder and stuns of
other characters do not count.

`state.fight` has the opponent and its condition, in the game's own words.
`state.room` has `exits` with a `closed` flag and `contents` with a `count` per line.
From 0.5.33 directions in angle brackets go to the optional `windows` instead. One can
look through a window but not walk through it. A listed exit does not prove a passage,
and the gateway refuses no command because of either list.
From 0.5.35 the description after the exact line «В окне вы увидели...» stays out of
`state.room`, `location`, status tags and room changes. `state.window_view` holds its `title`
and `seen_at` until the next answer, a move, private input or a disconnect. A paced look
yields `reply_outcome` `window_view`, and no step or plain `смотреть` can claim the view. The
same line inside a scan changes nothing.
From 0.5.41 the same goes for a view with any other line of its own above the title, if it
answers `смотреть` at a side in `windows` or at a thing in a room with windows. If a description
could be a view or our own place, `room` and `location` are absent until the next `смотреть`.
ANSI colors identify creatures and items. Recognized blood pools, severed
limbs and corpses also get `kind: item` without color. A glowing halo stays
in the transcript without adding another creature. An unmarked line
can also be an event that arrived with the room. Recognized speech and
gestures such as «Торговец заплакал.» stay in `text` and are excluded from
the counts. Direct messages still reach the inbox.

The room is a snapshot taken at `seen_at`. Sending a direction or
`колд возврат` immediately marks the old room stale, even if the answer
never arrives. Fresh exits replace it. Arrivals, departures, door changes,
deaths, the end of combat and fleeing can set `stale`. The latest arrivals,
departures and door changes appear in `changes`. «Темно хоть глаз выколи...»
clears both `room` and `location` immediately and raises `light`.

From 0.5.9, a `light` event has a `cause`. `light_source` means that the text
names a lamp or orb that dims or goes out, perhaps another character's.
`dark_view` means that a described place is dark. The game prints the same
line, with or without exits, for the current room and for an adjacent one
viewed with `смотреть восток`. The gateway does not guess which. A plain
`смотреть` and `экипировка все` settle it. A lit view of an adjacent place can
also replace `room` until the next plain `смотреть`. The field changes no
stop, wait or acknowledgement.

From 0.3.18, compare `state.room.seen_at` across reads. The same timestamp
means you are still looking at the same observation. Time, empty prompts
and asking for a quest do not, by themselves, set `stale`. A stale room
includes `stale_reason`. A fresh description clears it.

| Reason | Evidence |
| --- | --- |
| `movement_command`, `attack_command` | A direction, recall or recognized attack went to the writer. It may have failed. In MCP reads the room stays stale for up to 10 seconds while a move is unanswered, even if an earlier line describes the old room again. |
| `arrival`, `departure`, `occupant_motion`, `open_close` | A change line was seen. Check `changes` for its wording. |
| `death`, `fight_ended`, `fled`, `swimming` | A death line, end of combat, flight or swimming was observed. The victim or destination may be unknown. |
| `zone_reset_warning` | The zone announced a possible reset. This cannot establish a respawn. |
| `passage_dug` | «Вы прокопали проход!» The listed exits predate it. |
| `forced_move` | The character fell, was summoned or was carried by the wind into an unseen place. Exits and contents are empty, and no later event replaces this reason until a new description. |
| `target_gone`, `quest_changed` | A missing-target response or a quest transition made the old observation unsafe. |
| `unsupported_prompt` | The parser lost a reliable prompt boundary. |

A complete, titled, non-stale room can have `quest_target: true` on an
individual `contents` entry. Only an explicit leading `[ЦЕЛЬ]` tag among
the occupant's status tags qualifies. The original text and separate
counts for marked and unmarked occupants remain available. Known status tags
are auras, `В полете`, `Пьян`, `Прячется` and, from 0.5.16, `Невидим`,
`Прозрачно`, `Плавает` and `В гневе`. An unknown tag next to `[ЦЕЛЬ]` hides the flag. A quest offer
or `где хоббит` cannot establish a marked occupant. A stale row can still
contain the old tag in its text. Check the timestamp and look again before
acting. Absence of the flag does not prove the target is absent.

A confirmed kill can reduce a single creature count by one. For example,
after fighting a tarantula, «Тарантул убит!» followed by
a noncombat prompt can remove «Тарантул резво бежит на своих восьми ногах.»
A standalone «Тарантул падает МЕРТВЫМ.» can also confirm a matching opponent.
For an instant kill with no combat prompt, the gateway requires an attack
on a known target and both verdicts in the next block. For example,
`убить змея` followed by «Маленькая змея убита!» and «Маленькая змея
падает МЕРТВОЙ.» removes one snake, even at zero XP. Only one description
can match. Red, gray and pink aura markers stay in the displayed text.
Consecutive confirmed kills can update the same room for up to one minute
from the original look. This limit is independent of game ticks. A reset warning, movement, darkness,
an ambiguous match or an unconfirmed fight end stops further adjustments.
The room remains stale either way. An anonymous «Кто-то убита!» marks it
stale immediately on line completion and leaves the counts intact. Use
`смотреть` after regaining sight.
The known descriptions include a small snake beside a wolf cub,
«(Прячется)(Красная Аура)Черная ольха», a gray toad with or without «(Розовая Аура)»
and «[ЦЕЛЬ] (В полете)Альбатрос парит над вашей головой.» The gateway
preserves the markers in the displayed text. A clear «Сколопендра уходит
на восток.» can remove one matching creature from a fresh look outside
combat. Arrivals and uncertain departures only mark the room stale.
No further adjustment follows a departure until a new look.

After `fight_ends` with `reply_pending`, a late answer to a skill may precede
the next room in `text`. Keep the text and use `state.room.title` for the last
observed room. A title alone cannot confirm movement. Check for new exits
in the reply. On timeout, read from the returned cursor without repeating
the command.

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
- **A guard lasts until dispatch.** The [hazard policy](backend/internal/state/hazard_policy.go)
  distinguishes unread alerts at admission from new evidence during a route.
  From 0.4.0 the final writer check also covers requested `fled` and
  `sight_restored` events. Old occurrences of these two still allow a new route.
- **An answer needs an owner.** The [matcher](backend/internal/reply/match.go)
  compares prompt evidence with recent actions in dispatch order. It cannot
  send commands. Identical attempts have distinct identities even at the same cursor.

## Local development

- `make test` runs Go race tests, Vitest, TypeScript and the production UI build.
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
