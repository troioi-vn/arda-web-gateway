import { useState } from "react";
import { Check, Copy, X } from "lucide-react";
import { postCopilotLink, postCopilotRevoke } from "./lib/api/generated/gateway";
import type { CopilotLinkPayload, CopilotState } from "./lib/api/generated/model";

const time = (at: string) => new Date(at).toLocaleTimeString("ru", { hour: "2-digit", minute: "2-digit" });

type Props = {
  state: CopilotState;
  until: string;
  link?: CopilotLinkPayload;
  setLink: (link?: CopilotLinkPayload) => void;
  onError: (text: string) => void;
  onClose: () => void;
};

export function Copilot({ state, until, link, setLink, onError, onClose }: Props) {
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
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
      return true;
    });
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
        Отдай ссылку своему ИИ-агенту. Он подключится к твоей игре, будет видеть вывод и сможет отправлять
        команды. Ты играешь как обычно, а его команды видишь в терминале с пометкой «MCP ›».
      </p>
      {url && (
        <div className="link">
          <input readOnly aria-label="Ссылка для агента" value={url} onFocus={(e) => e.target.select()} />
          <button
            className="primary"
            onClick={() =>
              navigator.clipboard.writeText(url).then(
                () => setCopied(true),
                () => onError("Не удалось скопировать. Выдели ссылку и скопируй вручную."),
              )
            }
          >
            {copied ? <Check size={16} /> : <Copy size={16} />}
            {copied ? "Скопировано" : "Скопировать"}
          </button>
        </div>
      )}
      <p className="warning">
        {active && !url
          ? "Показать ссылку ещё раз нельзя. Новая отключит прежнюю."
          : "Ссылка работает как ключ от персонажа, пока действует. Дай её только своему агенту. Пароль вводи сам, агент его не увидит."}
      </p>
      <div className="choices">
        {!url && (
          <button className="primary" disabled={busy} onClick={create}>
            {active ? "Новая ссылка" : "Получить ссылку"}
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
