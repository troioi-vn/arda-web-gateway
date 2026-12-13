# Arda prototype

| Goal | Outcome |
| --- | --- |
| Browser play | Connect to Arda, select Windows-1251, log in manually, read ANSI output and send paced commands. A tab can rejoin the existing session. |
| Public HTTPS | A separate session per browser profile. A brief outage preserves the character connection for 90 seconds. |
| Local shared MCP session | An agent can inspect the same game, take an explicit turn, and read its outcome. The player can see agent commands and disconnect at any time. |

## TODO

- [ ] Mark the current room as unknown in MCP and the state snapshot when
  blindness prevents a room description. After `возврат` while blind, the
  gateway still reported the previous room as current. Add a regression test
  that keeps the location unconfirmed until a fresh room description arrives
  after sight returns, for example via `смотреть`.

## Next evidence to collect

Try longer sessions with a real character. Check password prompts, room transitions,
combat output and periods of inactivity. Record sanitized parser fixtures when
observed output differs from the [acceptance checks](../plan.md). Verify the
browser and MCP agree after a reconnect.

Autopilot is out of scope. Reconsider it only after hands-on MCP testing and
an explicit scope decision. Macros, trigger runners,
background model calls and map generation have no scheduled milestone.
