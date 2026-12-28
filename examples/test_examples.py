"""Проверка без игры и сети: python3 -m unittest discover -s examples"""
import unittest

from gate import Gate, Stop
from walk import walk


class Game:
    """Подставной шлюз. Помнит, что до него дошло."""

    def __init__(self, *rooms, **last):
        self.rooms, self.last = list(rooms), last  # last меняет последний ответ
        self.sent, self.events = [], []

    def __call__(self, tool, arguments):
        if tool == "arda_read":
            return {"connected": True, "session_id": "s", "unread": {"events": self.events}}
        line = arguments["commands"][0]
        self.sent.append(line)
        title = self.rooms.pop(0)
        if isinstance(title, Exception):
            raise title
        batch = {"completed": True, "sent": [line]}
        if not self.rooms:
            batch.update(self.last)
        return {"text": title, "batch": batch, "state": {"room": {"title": title}}}


class Examples(unittest.TestCase):
    route = [("север", "Сад"), ("восток", "Беседка")]

    def test_walks_the_route(self):
        game = Game("Двор.", "Сад.", "Беседка.")
        walk(Gate(game), "Двор", self.route)
        self.assertEqual(game.sent, ["смотреть", "север", "восток"])

    def test_wrong_start_sends_no_step(self):
        game = Game("Сад.")
        with self.assertRaises(Stop):
            walk(Gate(game), "Двор", self.route)
        self.assertEqual(game.sent, ["смотреть"])

    def test_forced_move_drops_the_rest(self):
        game = Game("Двор.", "Канава.", completed=False, reasons=["forced_move"])
        with self.assertRaises(Stop):
            walk(Gate(game), "Двор", self.route)
        self.assertEqual(game.sent, ["смотреть", "север"])

    def test_completed_step_to_another_place_stops(self):
        game = Game("Двор.", "Канава.")
        with self.assertRaises(Stop):
            walk(Gate(game), "Двор", self.route)
        self.assertEqual(game.sent, ["смотреть", "север"])

    def test_unanswered_line_is_never_repeated(self):
        for game in (Game("", completed=False, reply_pending=True), Game(TimeoutError("нет связи"))):
            gate = Gate(game)
            for rescue in (False, False, True):
                with self.assertRaises(Stop):
                    gate.send("север", rescue=rescue)
            self.assertEqual(game.sent, ["север"])

    def test_unread_events_wait_for_a_reader_but_not_rescue(self):
        game = Game("Двор.")
        game.events = [{"kind": "tell", "text": "Вам говорят: привет"}]
        with self.assertRaises(Stop):
            Gate(game).send("север")
        self.assertEqual(game.sent, [])
        Gate(game).send("всплыть", rescue=True)
        self.assertEqual(game.sent, ["всплыть"])


if __name__ == "__main__":
    unittest.main()
