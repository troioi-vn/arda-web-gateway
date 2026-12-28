import { useEffect, useState } from "react";
import type { CopilotState, TerminalEvent } from "./lib/api/generated/model";

export const clean = (text: string) => text.replace(/\x1b\[[0-9;?]*[ -/]*[@-~]/g, "");
const limit = 64000;

export function useTerminal() {
  const [ready, setReady] = useState(false);
  const [connected, setConnected] = useState(false);
  const [session, setSession] = useState("");
  const [queue, setQueue] = useState("0/20");
  const [output, setOutput] = useState("");
  const [error, setError] = useState("");
  const [privateInput, setPrivateInput] = useState(false);
  // Undefined when this gateway offers no copilots.
  const [copilot, setCopilot] = useState<CopilotState>();
  const [hiddenByCopilot, setHiddenByCopilot] = useState(0); // Counts hidden lines from the copilot.
  const [copilotUntil, setCopilotUntil] = useState("");

  function append(text: string) {
    setOutput((old) => (old + text).slice(-limit));
  }

  useEffect(() => {
    let socket: WebSocket;
    let timer: number;
    let stopped = false;
    let retry = 1500;
    const unavailable = "Нет связи со шлюзом. Проверь, разрешены ли cookie, или попробуй позже.";

    function subscribe() {
      const protocol = location.protocol === "https:" ? "wss:" : "ws:";
      socket = new WebSocket(`${protocol}//${location.host}/api/v0/ws/terminal`);
      let initial = true;
      socket.onclose = () => {
        if (stopped) return;
        setReady(false);
        if (retry >= 6000) setError(unavailable);
        timer = window.setTimeout(subscribe, retry);
        retry = Math.min(15000, retry * 2);
      };
      socket.onmessage = ({ data }) => {
        if (stopped) return;
        let event: TerminalEvent;
        try {
          event = JSON.parse(data);
        } catch {
          setError("Не удалось прочитать ответ шлюза.");
          return;
        }
        if ("queue_depth" in event) setQueue(`${event.queue_depth}/${event.queue_max}`);
        if (
          event.event === "session.status" ||
          event.event === "session.connected" ||
          event.event === "session.disconnected"
        ) {
          retry = 1500;
          if (initial) setError((old) => (old === unavailable ? "" : old));
          setReady(true);
          setConnected(event.connected);
          setSession(event.session_id);
          setCopilot(event.copilot);
          setCopilotUntil(event.copilot_until ?? "");
          setPrivateInput(event.event === "session.status" && !!event.private_input);
        }
        switch (event.event) {
          case "session.status":
            if (initial) setOutput(event.text ?? "");
            initial = false;
            break;
          case "session.connected":
            setOutput("");
            setError("");
            break;
          case "session.disconnected":
            append("\n\n· Соединение закрыто ·\n");
            break;
          case "terminal.output":
            append(event.text);
            break;
          case "queue.accepted":
            if (event.text === "MCP › [скрытая строка]") setHiddenByCopilot((n) => n + 1);
            if (event.text.startsWith("MCP › ")) append(`\n\x1b[36m${event.text}\x1b[0m\n`);
            break;
          case "queue.repeat_warning":
            append(`\n· ${event.text} ·\n`);
            break;
          case "queue.rejected":
            setError(
              event.queue_reject_code === "INPUT_ANSWERED"
                ? "Копайлот уже ответил на этот запрос. Твоя строка не отправлена."
                : "Очередь заполнена. Повтори команду позже.",
            );
            break;
          case "queue.send_failed":
            setError("Не удалось отправить команду. Проверь соединение.");
        }
      };
    }
    subscribe();
    return () => {
      stopped = true;
      window.clearTimeout(timer);
      socket.close();
    };
  }, []);

  return { ready, connected, queue, session, output, error, setError, append, privateInput, copilot, copilotUntil, hiddenByCopilot };
}
