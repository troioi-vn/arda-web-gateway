import { useEffect, useRef, useState } from "react";
import { Check, Copy, X } from "lucide-react";
import { postCopilotLink, postCopilotRevoke, postSessionConnect } from "./lib/api/generated/gateway";
import type { CopilotLinkPayload, CopilotState } from "./lib/api/generated/model";

const time = (at: string) => new Date(at).toLocaleTimeString("ru", { hour: "2-digit", minute: "2-digit" });

const invitation = (url: string) =>
  `Подключись копайлотом к моей игре в Арду, это текстовая ролевая игра по Средиземью. Открой ссылку: там инструкция, как подключиться, войти или создать персонажа. Пройди её по шагам, потом осмотрись и расскажи, что видишь.
Часть ссылки после # — ключ от моей игры, никому его не показывай.

${url}`;

type Props = {
  connected: boolean;
  state: CopilotState;
  until: string;
  link?: CopilotLinkPayload;
  setLink: (link?: CopilotLinkPayload) => void;
  onError: (text: string) => void;
  onClose: () => void;
};

export function Copilot({ connected, state, until, link, setLink, onError, onClose }: Props) {
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const text = useRef<HTMLTextAreaElement>(null);
  const active = state !== "none";
  // Another tab may have replaced the link since. Its key is unknown here.
  const url = active && link?.expires_at === until ? link.url : "";

  async function run(action: () => Promise<boolean>) {
    setBusy(true);
    setCopied(false);
    onError("");
    try {
      if (!(await action())) onError("Не вышло. Проверь, что терминал на связи, и попробуй ещё раз.");
    } catch {
      onError("Нет ответа от шлюза.");
    } finally {
      setBusy(false);
    }
  }
  const create = () =>
    run(async () => {
      const response = await postCopilotLink();
      if (response.status !== 200) return false;
      setLink(response.data.data);
      if (!connected) void connect();
      return true;
    });
  // The message is ready at once. A slow or failed dial must not hide it.
  async function connect() {
    const failed = "Арда пока не отвечает. Копайлот попробует подключиться сам.";
    try {
      const response = await postSessionConnect({});
      if (response.status !== 200 && response.data?.error?.code !== "SESSION_ALREADY_CONNECTED") onError(failed);
    } catch {
      onError(failed);
    }
  }
  // Opening the panel is the request. After «Отключить» a new message takes a click.
  const asked = useRef(false);
  useEffect(() => {
    if (state === "none" && !asked.current) void create();
    asked.current = true;
  }, []);
  const revoke = () =>
    run(async () => {
      const response = await postCopilotRevoke();
      if (response.status !== 200) return false;
      setLink(undefined);
      return true;
    });

  return (
    <aside className="copilot" role="dialog" aria-label="Копайлот" onKeyDown={(e) => e.key === "Escape" && onClose()}>
      <header>
        <h2>Копайлот</h2>
        <button aria-label="Закрыть панель" onClick={onClose}>
          <X size={18} />
        </button>
      </header>
      {active && (
        <p className={state === "connected" ? "online" : ""}>
          {state === "connected" ? "На связи" : "Ссылка ждёт агента"}, действует до {time(until)}
        </p>
      )}
      <p>
        {url
          ? "Скопируй сообщение и вставь своему ИИ-агенту. Он сам войдёт в игру или поможет создать персонажа."
          : "Твой ИИ-агент подключится к игре, войдёт и будет помогать. Ты играешь как обычно, а его команды видишь в терминале с пометкой «MCP ›»."}
      </p>
      {url && (
        <div className="link">
          <textarea
            readOnly
            rows={7}
            ref={text}
            aria-label="Сообщение для агента"
            value={invitation(url)}
            onFocus={(e) => e.target.select()}
          />
          <button
            className="primary"
            onClick={() =>
              navigator.clipboard.writeText(invitation(url)).then(
                () => setCopied(true),
                () => {
                  text.current?.focus();
                  onError("Не удалось скопировать. Текст выделен, скопируй его вручную.");
                },
              )
            }
          >
            {copied ? <Check size={16} /> : <Copy size={16} />}
            {copied ? "Скопировано" : "Скопировать сообщение"}
          </button>
        </div>
      )}
      <p className="warning">
        {active && !url
          ? "Показать сообщение ещё раз нельзя. Новое отключит прежнюю ссылку."
          : "Ссылка работает как ключ от персонажа. Отдавай её только своему агенту. Пароль в чат не присылай: введи его здесь, агент его не увидит."}
      </p>
      <div className="choices">
        {!url && (
          <button className="primary" disabled={busy} onClick={create}>
            {active ? "Новое сообщение" : "Получить сообщение для агента"}
          </button>
        )}
        {active && (
          <button className="reconnect" disabled={busy} onClick={revoke}>
            Отключить копайлота
          </button>
        )}
      </div>
    </aside>
  );
}
