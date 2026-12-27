# Updating local game phrases

The [reference](phrases.md) comes from [phrases.txt](../backend/internal/catalog/phrases.txt).
A local 0.5.0 gateway can apply an edited copy while its Telnet socket stays open.
Only a person editing a trusted local file can request this. There is no HTTP
or MCP administration endpoint.

## One-time setup

An ordinary launch uses the embedded catalog. To enable live edits, prepare
a private copy **before** starting the local executable. Keep it outside the web
root, SQLite directory and working tree. These commands assume Bash and GNU
coreutils at the repository root.

```sh
(cd backend && go build -trimpath -o bin/gateway ./cmd/gateway)
bin=$PWD/backend/bin/gateway
dir=$HOME/.local/share/arda
mkdir -p -m 700 "$dir"
active=$dir/phrases.txt
test -e "$active" || install -m 600 backend/internal/catalog/phrases.txt "$active"
"$bin" catalog check "$active"
```

At the next agreed start pass `APP_CATALOG` with the absolute path to the
local service, preserving all other settings. For a standalone process with
no service already running, the foreground launch is
`(cd backend && APP_CATALOG="$active" APP_STATIC_DIR=../frontend/dist exec "$bin")`.
Use the actual gateway PID for signalling. Never send HUP to an older
gateway, a shell, `make` or `go run`. Public mode rejects this option.

## Add a line without rebuilding

In the same shell, or with `bin` and `active` set to the installed paths,
copy the active file once and edit the copy.

```sh
cp -i "$active" "$active.next"
"$EDITOR" "$active.next"
```

Keep the header. Insert rows above `END`. These examples are synthetic and
belong only in a test file.

```text
zone | Роща | Деревья зашумели. | fixture
start | плавать | Волна поднимает вас. | fixture
end | плавать | Вода перестала вас держать. | fixture
notice | ветер | Тихий ветер стих. | fixture
```

- `zone` gives a `zone_reset` warning and marks the old room stale.
  It gives no reset time or guarantee that creatures have returned.
- `start` and `end` only name `доспех` or `плавать`. A recast restarts
  the timer. An ending removes it and emits `effect_expired`.
- `notice` reports an ending without a matching `start` rule, such as
  `закаменеть`. From 0.5.6 the table of effects gives that spell a timer,
  and this ending removes it. Keep the row as `notice`. From
  0.5.7 `подводное дыхание` also has a table timer but no known ending. Add
  a `notice` only after seeing the exact line in play. It uses
  the same `effect_expired` event and existing wait, stop and overflow rules.
  Use stable, lowercase Russian names. Each distinct effect has its own
  retained stop in the current session, including after removing a row.

Use UTF-8, four pipe-separated fields and a final `END` line. The file limit
is 64 KiB. The phrase is a whole Russian sentence with single spaces, up
to 240 characters. Dashes and `,.!?` are allowed. Outer spaces and letter
case are ignored. Only zone matching ignores trailing `.` and `!`.
For conflict checks those suffixes reserve the same key across all kinds.
Keep `ё` distinct from `е`. Spell punctuation must match the actual line.
No quotes, patterns, commands, blank rows or extra fields. Use a short
source note without player data. Retain all shipped rules and their names.

Check the exact copy with the **running version's** binary. Review the
difference, especially the spelling, source and meaning. Validation cannot
establish whether an unfamiliar sentence is genuine or unique to one zone.

```sh
"$bin" catalog check "$active.next"
diff -u "$active" "$active.next"
"$bin" catalog docs "$active.next"
```

When satisfied, stage the checked copy and request one reload. Set `pid`
to the PID of the configured local gateway. Perform one update at a time.

```sh
scripts/stage-catalog.sh "$bin" "$active.next" "$active" && kill -HUP "$pid"
```

The helper rechecks the staged bytes, saves the previous valid file as
`$active.previous` and renames the new file on the same filesystem. The
gateway reopens and independently validates the file. Compare the newest
`catalog active` log entry's `active_id` with the SHA-256 printed by
`catalog check`. Sending the signal alone does not confirm activation.
A `catalog rejected` entry includes the error and the still-active ID.
There is no file watcher. If the signal fails, the staged file is still on
disk and will be read on the next start.

## Undo and verify

```sh
scripts/stage-catalog.sh "$bin" "$active.previous" "$active" && kill -HUP "$pid"
"$bin" catalog check "$active"
```

Verify the logged ID again. The backup is one level deep. Keep an unedited
copy of the shipped file for a full reset. On startup a configured missing
or invalid file logs an error and falls back to the embedded rules. A valid
configured file survives restart. A rejected live reload leaves the current
in-memory set intact. Fix or restore the file before restarting. With no
configured path HUP simply reloads the embedded rules.

The terminating newline or prompt determines which snapshot classifies a
split line. Reloading emits no event and changes no cursor, timer, unread
item or pending command. Earlier chunks keep their snapshots for reply checks.

## Publish a reference locally

`"$bin" catalog docs "$active"` prints the current file's Markdown.
`"$bin" catalog zones "$active"` prints just the zone table for a guide.
Replace only that table, leaving personal observations and links intact.
Both commands work offline during play. Check the file ID against the log
before describing the file as active.

For a repository update, edit the source file and run `make catalog-docs`
then `make catalog-check`. The tests compare generated bytes and exercise
each entry plus independent historical and negative examples. Run
`python3 scripts/test_catalog.py "$bin"` against a binary built from the
same source for a single-connection reload and rollback test. It uses a
temporary database and a loopback simulator and sends no game commands.
