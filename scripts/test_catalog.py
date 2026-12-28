"""Offline acceptance test. Only a temporary local gateway and a CP1251 fixture."""
from hashlib import sha256
import json
from pathlib import Path
import signal
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request


ROOT = Path(__file__).resolve().parents[1]
DEFAULTS = (ROOT / "backend/internal/catalog/phrases.txt").read_bytes()
EXTRA = """zone | Роща | Деревья зашумели. | fixture
start | плавать | Волна поднимает вас. | fixture
end | плавать | Вода перестала вас держать. | fixture
notice | ветер | Тихий ветер стих. | fixture
"""
ADDED = DEFAULTS.replace(b"\nEND", ("\n" + EXTRA + "END").encode())
HOST = "127.0.0.1"
PROMPT = "<188/188зд 100/100ма 150/170дв 176189оп 31мон 7ч> "
HTTP = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def exercise(binary, directory, upstream):
    with socket.socket() as reserve:
        reserve.bind((HOST, 0))
        port = reserve.getsockname()[1]
    if port == 8787:
        raise RuntimeError("refusing the live port")
    url = f"http://{HOST}:{port}"
    path = directory / "active.txt"
    path.write_bytes(DEFAULTS)
    env = dict(APP_HOST=HOST, APP_PORT=str(port), APP_CATALOG=str(path),
               MUD_HOST=HOST, MUD_PORT=str(upstream.getsockname()[1]),
               APP_SQLITE_PATH="test.sqlite")
    log = directory / "log"

    def read(**arguments):
        body = dict(jsonrpc="2.0", id=1, method="tools/call",
                    params=dict(name="arda_read", arguments=arguments))
        req = urllib.request.Request(url + "/mcp", json.dumps(body).encode(), {
            "Content-Type": "application/json", "Accept": "application/json, text/event-stream"})
        with HTTP.open(req, timeout=4) as response:
            raw = response.read().decode()
        if raw.lstrip().startswith(("event:", "data:")):
            raw = next(line[5:] for line in raw.splitlines() if line.startswith("data:"))
        return json.loads(raw)["result"]["structuredContent"]

    def wait_log(offset, message, active):
        for _ in range(150):
            for line in log.read_bytes()[offset:].splitlines():
                item = json.loads(line)
                if item["msg"] == message:
                    assert item["active_id"] == sha256(active).hexdigest(), item
                    return
            time.sleep(.02)
        raise AssertionError(log.read_text())

    def reload(data, expected, valid=True):
        stage = directory / "candidate.txt"
        stage.write_bytes(data)
        check = subprocess.run([binary, "catalog", "check", stage], capture_output=True, timeout=5)
        assert (check.returncode == 0) == valid, check
        if valid:
            assert check.stdout.decode().split()[0] == sha256(data).hexdigest()
        else:
            assert str(stage) in check.stderr.decode()
        previous = directory / "active.txt.previous"
        before = path.read_bytes()
        candidate = previous if valid and data == DEFAULTS else stage
        result = subprocess.run([ROOT / "scripts/stage-catalog.sh", binary, candidate, path],
                                capture_output=True, timeout=5)
        assert (result.returncode == 0) == valid, result
        if valid:
            assert path.read_bytes() == data and previous.read_bytes() == DEFAULTS
        else:
            assert path.read_bytes() == before and previous.read_bytes() == DEFAULTS
            # Deliberately bypass staging. The server must independently reject damage.
            stage.replace(path)
        before = log.stat().st_size
        server.send_signal(signal.SIGHUP)
        wait_log(before, "catalog active" if valid else "catalog rejected", expected)
        assert server.poll() is None

    with log.open("wb") as logs, subprocess.Popen([binary], cwd=directory, env=env, stdout=logs) as server:
        try:
            wait_log(0, "catalog active", DEFAULTS)
            for _ in range(150):
                try:
                    with HTTP.open(url + "/api/v0/health", timeout=1):
                        break
                except OSError:
                    time.sleep(.02)
            else:
                raise AssertionError("startup timed out")
            with HTTP.open(url + "/api/v0/session/connect", data=b"{}", timeout=3):
                pass
            conn, _ = upstream.accept()
            with conn:
                session = read()["session_id"]

                def push(text):
                    cursor = read()["cursor"]
                    conn.sendall(text.encode("cp1251").replace(b"\xff", b"\xff\xff"))
                    out = read(after=cursor, wait_ms=1800, quiet_ms=60)
                    assert out["session_id"] == session and out["cursor"] > cursor, out
                    return out

                def events(out):
                    return [(e["id"], e["kind"], e.get("effect", e.get("zone")))
                            for e in out["unread"]["events"]]

                old = push(PROMPT + "Деревья зашумели.\nВолна поднимает вас.\n"
                           "Издали слышен шум голосов.\nДеревья зашу")
                assert not old.get("spells") and events(old) == [(1, "zone_reset", "Брыль (включая ров)")]
                reload(ADDED, ADDED)
                def zone_after(cursor):
                    return read(after=cursor, until={"zone_reset": True})

                same = zone_after(old["cursor"])
                assert not same.get("wake")
                assert same["cursor"] == old["cursor"] and same["unread"] == old["unread"]
                split = PROMPT.replace("188/188", "199/199")
                new = push("мели!\nВолна поднимает вас.\n" + split[:12])
                assert events(new)[1:] == [(2, "zone_reset", "Роща")]
                wake = zone_after(old["cursor"])["wake"]
                assert wake["reasons"] == ["zone_reset"] and wake["detail"] == "Деревья зашумели!"
                assert not read(until={"zone_reset": True}).get("wake")
                timer = new["spells"][0]
                assert timer["effect"] == "плавать" and timer["start_observed"]
                for invalid in (ADDED[:-4], ADDED.replace(b"start |", b"strat |", 1),
                                ADDED.replace(b"\nEND", "\nzone|Тест|Вы ослепли!|bad\nEND".encode()),
                                ADDED.replace(b"\nEND", "\nend|доспех|ДЕРЕВЬЯ ЗАШУМЕЛИ!|bad\nEND".encode())):
                    reload(invalid, ADDED, False)
                    same = read()
                    assert same["cursor"] == new["cursor"] and same["unread"] == new["unread"]
                    assert same["spells"][0]["since"] == timer["since"]
                completed = push(split[12:])
                assert completed["state"]["prompt"]["hp_current"] == 199
                after = push("Гость говорит 'Деревья зашумели.'\n"
                             "Вода перестала вас держать.\nТихий ветер стих.\n" + PROMPT)
                assert after["prompt_count"] == 1 and not after.get("spells"), after
                assert events(after)[2:] == [(3, "effect_expired", "плавать"), (4, "effect_expired", "ветер")]
                reload(DEFAULTS, DEFAULTS)
                assert read()["unread"] == after["unread"]
                back = push("Деревья зашумели.\nВолна поднимает вас.\nТихий ветер стих.\n"
                            "Вы ослепли!\nМагический доспех, окружающий ваше тело, исчез.\n" + PROMPT)
                assert not back.get("spells") and back["vision"] == "blinded"
                assert events(back)[4:] == [(5, "blinded", None), (6, "effect_expired", "доспех")]
                # Rollback must neither erase an earlier observation nor let
                # a removed rule wake us on the same text arriving later.
                historical = zone_after(old["cursor"])
                assert historical["unread"] == back["unread"] and historical["wake"] == wake
                assert not zone_after(new["cursor"]).get("wake")
                conn.settimeout(.12)
                try:
                    raise AssertionError(("unexpected write or disconnect", conn.recv(1)))
                except socket.timeout:
                    pass
                print("One session, split line and prompt, four rejected reloads, rollback, IDs 1–6, no writes")
        finally:
            server.terminate()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp, socket.socket() as fixture:
        fixture.bind((HOST, 0))
        fixture.listen()
        fixture.settimeout(4)
        exercise(Path(sys.argv[1]).resolve(strict=True), Path(tmp), fixture)
