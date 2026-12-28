"""Одна дверь для всех команд копайлота. Нужен только Python 3.9+.

    ARDA_MCP=https://mud.troioi.top/mcp ARDA_KEY=… python3 examples/gate.py смотреть

Без ARDA_MCP обращается к локальному шлюзу, там ключ не нужен.
"""
import json
import os
import sys
import urllib.request


class Stop(Exception):
    """Дальше идти нельзя: сначала прочитать, что произошло."""


def http_call(tool, arguments):
    """Один вызов инструмента MCP. Повторов нет намеренно."""
    headers = {"Content-Type": "application/json",
               "Accept": "application/json, text/event-stream"}
    if os.environ.get("ARDA_KEY"):
        headers["Authorization"] = "Bearer " + os.environ["ARDA_KEY"]
    body = {"jsonrpc": "2.0", "id": 1, "method": "tools/call",
            "params": {"name": tool, "arguments": arguments}}
    url = os.environ.get("ARDA_MCP", "http://127.0.0.1:8787/mcp")
    request = urllib.request.Request(url, json.dumps(body).encode(), headers)
    with urllib.request.urlopen(request, timeout=40) as response:
        answer = json.load(response)
    if "error" in answer:
        raise Stop(answer["error"]["message"])
    result = answer["result"]
    if result.get("isError"):
        raise Stop(result["content"][0]["text"])
    return result["structuredContent"]


class Gate:
    def __init__(self, call=http_call):
        self.call = call
        self.unclear = None  # строка, судьба которой неизвестна

    def send(self, line, stop_on=(), rescue=False):
        """Отправить одну строку и вернуть ответ. Любое сомнение — Stop.

        rescue=True пропускает непрочитанные события: из воды надо уйти
        раньше, чем разбирать почту. Неясную строку не повторяет и он.
        """
        if self.unclear and (not rescue or line == self.unclear):
            raise Stop(f"«{self.unclear}» осталась без ответа, она могла сработать")
        now = self.call("arda_read", {})
        if not now.get("connected") or now.get("private_input"):
            raise Stop("игра не подключена или идёт ввод пароля")
        events = (now.get("unread") or {}).get("events") or []
        if events and not rescue:
            raise Stop("сначала прочитай события: "
                       + "; ".join(e.get("text", e["kind"]) for e in events))

        self.unclear = line  # снимем, только когда увидим ответ
        try:
            result = self.call("arda_send", {
                "session_id": now["session_id"], "commands": [line],
                "stop_on": {name: True for name in stop_on}, "wait_ms": 12000})
        except OSError as error:
            raise Stop(f"связь оборвалась на «{line}»: {error}") from error
        batch = result.get("batch") or {}
        if line not in batch.get("sent", []) or not batch.get("reply_pending"):
            self.unclear = None
        if batch.get("reasons") or not batch.get("completed") or result.get("timed_out"):
            raise Stop(f"«{line}»: {', '.join(batch.get('reasons') or ['нет ответа'])}"
                       f"\n{result.get('text', '')}")
        return result


if __name__ == "__main__":
    try:
        print(Gate().send(" ".join(sys.argv[1:]) or "смотреть")["text"])
    except Stop as why:
        sys.exit(f"СТОП. {why}")
