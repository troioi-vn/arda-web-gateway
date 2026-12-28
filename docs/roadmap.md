# Arda prototype

| Goal | Outcome |
| --- | --- |
| Browser play | Connect to Arda, select Windows-1251, log in manually, read ANSI output and send paced commands. A tab can rejoin the existing session. |
| Public HTTPS | A separate session per browser profile. A brief outage preserves the character connection for 90 seconds, or up to ten minutes while a copilot is getting it to safety. |
| Copilot | An agent joins the player's session through MCP, reads the same output and can send commands. The player sees each one and can disconnect the agent at any time. On the public gateway a revocable link opens one session. Locally no link is needed. |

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

Autopilot is out of scope: a copilot accompanies a player and loses access soon
after the last tab closes. Reconsider it only with an explicit scope decision. Macros, trigger runners,
background model calls and map generation have no scheduled milestone.
