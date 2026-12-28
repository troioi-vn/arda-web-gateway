import { FormEvent, KeyboardEvent, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowRight,
  Bot,
  Compass,
  CornerDownLeft,
  LockKeyhole,
  LockKeyholeOpen,
  LogOut,
  Minus,
  Plus,
  X,
} from "lucide-react";
import { postCommandsEnqueue, postSessionConnect, postSessionDisconnect } from "./lib/api/generated/gateway";
import type { CopilotLinkPayload } from "./lib/api/generated/model";
import { clean, useTerminal } from "./useTerminal";
import { Copilot } from "./Copilot";
import { Horizon } from "./Horizon";
import { renderAnsi } from "./ansi";

function App() {
  const { ready, connected, queue, session, output, error, setError, append, privateInput, copilot, copilotUntil, hiddenByCopilot } =
    useTerminal();
  const [panel, setPanel] = useState(false);
  const [link, setLink] = useState<CopilotLinkPayload>();
  const [busy, setBusy] = useState(false);
  const [input, setInput] = useState("");
  const [masked, setMasked] = useState(false);
  const [size, setSize] = useState(16);
  const [follow, setFollow] = useState(true);
  const field = useRef<HTMLInputElement>(null);
  const log = useRef<HTMLDivElement>(null);
  const history = useRef<string[]>([]);
  const index = useRef(0);
  const draft = useRef("");
  const sending = useRef(false);
  const ansi = useMemo(() => {
    const menu = output.indexOf("Viberite kodirovku:");
    if (menu < 0) return renderAnsi(output);
    return (
      <>
        <span className="banner">{output.slice(0, menu)}</span>
        {renderAnsi(output.slice(menu))}
      </>
    );
  }, [output]);
  const prompt = clean(output.slice(-512)).trimEnd().split("\n").pop() ?? "";
  const password = privateInput || /(?:парол[ья]|password|parol)[^.!?\n]{0,60}[:?]\s*$/i.test(prompt);
  const hidden = masked || password;
  const welcome = !connected && !output;
  const playing = ready && connected;

  useEffect(() => {
    history.current = [];
    index.current = 0;
    draft.current = "";
    setInput("");
    setMasked(false);
    setFollow(true);
  }, [session, connected]);

  // The copilot was quicker. A half-typed password must not stay in the field and
  // leave with the next Enter as an ordinary command.
  useEffect(() => {
    if (!hiddenByCopilot) return;
    setInput("");
    setMasked(false);
  }, [hiddenByCopilot]);

  useEffect(() => {
    if (playing) field.current?.focus();
  }, [playing]);
  useLayoutEffect(() => {
    if (follow && log.current) log.current.scrollTop = log.current.scrollHeight;
  }, [follow, output, size]);

  async function toggleSession() {
    setError("");
    setBusy(true);
    try {
      const response = connected ? await postSessionDisconnect() : await postSessionConnect({});
      if (response.status !== 200) {
        setError(connected ? "Не удалось закрыть соединение." : "Сервер Арды недоступен. Попробуй ещё раз.");
      }
    } catch {
      setError("Нет ответа от шлюза.");
    } finally {
      setBusy(false);
    }
  }

  async function send(event: FormEvent) {
    event.preventDefault();
    if (!playing || sending.current) return;
    sending.current = true;
    setError("");
    field.current?.focus();
    setFollow(true);
    const command = input;
    setInput("");
    try {
      const response = await postCommandsEnqueue({ command, session_id: session, literal: hidden || undefined });
      if (response.status !== 200) {
        setError(
          response.status === 429
            ? response.data?.error?.code === "REPEAT_LIMIT"
              ? "Лимит повторов. Команда отклонена. Остановите цикл."
              : "Очередь заполнена. Повтори команду позже."
            : response.status === 400
              ? "Нужна одна строка в кодировке Windows-1251."
              : response.data?.error?.code === "INPUT_ANSWERED"
                ? "Копайлот уже ответил на этот запрос. Твоя строка не отправлена."
                : "Сессия закрыта. Подключись заново.",
        );
        if (!hidden) setInput((current) => current || command);
        return;
      }
      if (!hidden) {
        if (command && history.current[history.current.length - 1] !== command) {
          history.current = [...history.current, command].slice(-100);
        }
        append(`\x1b[33m › ${command}\x1b[0m\n`);
      } else {
        append("\n");
        setMasked(false);
      }
      index.current = history.current.length;
      draft.current = "";
    } catch {
      setError("Ответ потерян. Проверь вывод перед повторной отправкой.");
    } finally {
      sending.current = false;
    }
  }

  function recall(event: KeyboardEvent<HTMLInputElement>) {
    if (hidden || (event.key !== "ArrowUp" && event.key !== "ArrowDown")) return;
    event.preventDefault();
    if (index.current === history.current.length) draft.current = input;
    index.current = Math.min(
      history.current.length,
      Math.max(0, index.current + (event.key === "ArrowUp" ? -1 : 1)),
    );
    setInput(history.current[index.current] ?? draft.current);
  }

  const label = !ready ? "Ожидание шлюза" : busy ? "Подожди…" : connected ? "Подключено" : "Нет соединения";
  return (
    <main>
      <header>
        <div className="brand">
          <Compass size={29} strokeWidth={1.3} />
          АРДА <small>MUD</small>
        </div>
        <div className="actions">
          <span role="status" className={playing ? "online" : ""}>
            {label}
          </span>
          {copilot && !welcome && (
            <button
              className={copilot === "connected" ? "reconnect online" : "reconnect"}
              aria-expanded={panel}
              title={copilot === "connected" ? "Копайлот на связи" : undefined}
              onClick={() => setPanel(!panel)}
              disabled={!ready}
            >
              <Bot size={16} />
              Копайлот
            </button>
          )}
          {!welcome && (
            <button className="reconnect" onClick={toggleSession} disabled={!ready || busy}>
              {connected ? <LogOut size={16} /> : <ArrowRight size={16} />}
              {connected ? "Отключиться" : "Подключиться"}
            </button>
          )}
        </div>
      </header>
      <section className="screen" aria-label="Терминал Арды">
        {welcome ? (
          <div className="welcome">
            <Horizon />
            <h1>Арда</h1>
            <div className="subtitle">Текстовый мир Средиземья</div>
            <button className="primary" onClick={toggleSession} disabled={!ready || busy}>
              {busy ? "Подключение…" : "Подключиться"} <ArrowRight size={19} />
            </button>
            {copilot && (
              <button className="reconnect second" aria-expanded={panel} onClick={() => setPanel(true)} disabled={!ready}>
                <Bot size={17} />
                {copilot === "none" ? "Подключить копайлота" : "Копайлот"}
              </button>
            )}
            <p>
              При выборе кодировки введи <kbd>1</kbd> для Windows-1251.
            </p>
            <p className="privacy">
              Используй отдельный пароль для Арды.<br />
              От шлюза до игры он передаётся без шифрования.
            </p>
          </div>
        ) : (
          <div
            className="log"
            role="log"
            ref={log}
            tabIndex={0}
            style={{ fontSize: size }}
            onScroll={({ currentTarget: el }) =>
              setFollow(el.scrollHeight - el.clientHeight - el.scrollTop < 30)
            }
          >
            <pre>
              {ansi}
              {playing && <span className="cursor" />}
            </pre>
          </div>
        )}
        {panel && copilot && (
          <Copilot
            connected={connected}
            state={copilot}
            until={copilotUntil}
            link={link}
            setLink={setLink}
            onError={setError}
            onClose={() => {
              setPanel(false);
              field.current?.focus();
            }}
          />
        )}
        {!follow && (
          <button className="latest" onClick={() => setFollow(true)}>
            <ArrowDown size={16} />К последней строке
          </button>
        )}
        {error && (
          <div role="alert">
            {error}
            <button aria-label="Закрыть" onClick={() => setError("")}>
              <X size={17} />
            </button>
          </div>
        )}
      </section>
      <form onSubmit={send}>
        <label htmlFor="command">›</label>
        <input
          ref={field}
          id="command"
          aria-label={hidden ? "Пароль" : "Команда"}
          type={hidden ? "password" : "text"}
          disabled={!playing}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          maxLength={512}
          placeholder={!playing ? "Нет подключения" : hidden ? "Скрытый ввод" : "Введи команду…"}
          value={input}
          onChange={(event) => {
            // An unsolicited game message must not reveal a partially typed password.
            if (password && event.target.value) setMasked(true);
            setInput(event.target.value);
          }}
          onKeyDown={recall}
        />
        <button
          type="button"
          disabled={!playing || password}
          aria-label="Скрыть ввод"
          title="Скрыть ввод и исключить из истории"
          aria-pressed={hidden}
          onClick={() => {
            setMasked(!masked);
            field.current?.focus();
          }}
        >
          {hidden ? <LockKeyhole size={18} /> : <LockKeyholeOpen size={18} />}
        </button>
        <button className="submit" disabled={!playing} aria-label="Отправить">
          <CornerDownLeft size={19} />
        </button>
      </form>
      <footer>
        <span>Очередь {queue}</span>
        <span className="keys">↑ ↓ История &nbsp; · &nbsp; Enter Отправить</span>
        <div className="size">
          <button aria-label="Уменьшить шрифт" disabled={size <= 11} onClick={() => setSize(size - 1)}>
            <Minus size={14} />
          </button>
          <span>{size} px</span>
          <button aria-label="Увеличить шрифт" disabled={size >= 24} onClick={() => setSize(size + 1)}>
            <Plus size={14} />
          </button>
        </div>
      </footer>
    </main>
  );
}

export default App;
