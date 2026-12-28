"""Пройти маршрут по одному шагу, каждый раз сверяя, где персонаж.

    python3 examples/walk.py "Двор" север "Сад" восток "Беседка"

Первое название — где стоим, дальше пары: направление и ожидаемое место.
Названия в игре повторяются, поэтому совпадение — хороший признак, а не доказательство.
"""
import sys

from gate import Gate, Stop

DANGER = ("fight_starts", "forced_move", "move_blocked", "blinded")


def check(result, expected):
    room = (result.get("state") or {}).get("room") or {}
    title = (room.get("title") or "").rstrip(".")
    if room.get("stale") or room.get("partial") or title != expected.rstrip("."):
        raise Stop(f"ожидали «{expected}», видим «{title or 'неизвестно что'}». "
                   "Остаток маршрута больше не годится")


def walk(gate, start, steps):
    check(gate.send("смотреть"), start)
    for direction, expected in steps:
        check(gate.send(direction, DANGER), expected)
        print(f"{direction} → {expected}")


if __name__ == "__main__":
    start, *rest = sys.argv[1:] or sys.exit(__doc__)
    if len(rest) % 2:
        sys.exit(__doc__)
    try:
        walk(Gate(), start, list(zip(rest[::2], rest[1::2])))
    except Stop as why:
        sys.exit(f"СТОП. {why}")
