import { act, cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "./App";

class Socket {
  static current: Socket;
  onmessage?: (event: MessageEvent) => void;
  onclose?: () => void;
  constructor() {
    Socket.current = this;
  }
  close() {
    this.onclose?.();
  }
  emit(event: string, payload: object) {
    act(() =>
      this.onmessage?.(
        new MessageEvent("message", {
          data: JSON.stringify({ session_id: "abc", event, ...payload }),
        }),
      ),
    );
  }
}

function open(text = "") {
  Socket.current.emit("session.status", { connected: true, queue_depth: 0, queue_max: 20, text });
  return screen.getByLabelText("Команда");
}

const fetchMock = vi.fn();
beforeEach(() => {
  vi.stubGlobal("WebSocket", Socket);
  vi.stubGlobal(
    "fetch",
    fetchMock.mockReset().mockImplementation(async () => Response.json({ data: {} })),
  );
  render(<App />);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("Arda terminal", () => {
  it("waits for subscription and starts only on a click", async () => {
    const user = userEvent.setup();
    const connect = screen.getByText("Подключиться");
    expect(connect).toBeDisabled();
    Socket.current.emit("session.status", { connected: false, queue_depth: 0, queue_max: 20 });
    expect(fetchMock).not.toHaveBeenCalled();
    await user.click(connect);
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v0/session/connect",
      expect.objectContaining({ body: "{}" }),
    );
    Socket.current.emit("session.connected", { connected: true, queue_depth: 0, queue_max: 20 });
    expect(screen.getByLabelText("Команда")).toHaveFocus();
    await user.click(screen.getByText("Отключиться"));
    expect(fetchMock).toHaveBeenLastCalledWith("/api/v0/session/disconnect", expect.anything());
    Socket.current.emit("session.disconnected", { connected: false, queue_depth: 0, queue_max: 20 });
    expect(screen.getByLabelText("Команда")).toBeDisabled();
  });

  it("joins split ANSI sequences, prompts and MCP turns without inserting extra lines", () => {
    open("\x1b[3");
    Socket.current.emit("terminal.output", { text: "2mБры" });
    Socket.current.emit("terminal.output", { text: "ль\x1b[0m" });
    expect(screen.getByText("Брыль")).toHaveStyle({ color: "#98c379" });
    Socket.current.emit("queue.accepted", { text: "MCP › север", queue_depth: 1, queue_max: 20 });
    expect(screen.getByRole("log")).toHaveTextContent("MCP › север");
    expect(screen.getByText("Очередь 1/20")).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("sends blank Enter, recalls nonempty commands and restores the draft", async () => {
    const user = userEvent.setup();
    const field = open();
    await user.keyboard("{Enter}");
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v0/commands/enqueue",
      expect.objectContaining({
        body: JSON.stringify({ command: "", session_id: "abc" }),
      }),
    );
    await user.keyboard("осмотреться{Enter}черновик{ArrowUp}");
    expect(field).toHaveValue("осмотреться");
    await user.keyboard("{ArrowDown}");
    expect(field).toHaveValue("черновик");
    expect(field).toHaveFocus();
  });

  it.each(["prompt", "toggle", "telnet"])(
    "keeps hidden input out of output and recall (%s)",
    async (mode) => {
      const user = userEvent.setup();
      open();
      if (mode === "prompt") Socket.current.emit("terminal.output", { text: "Введите пароль: " });
      if (mode === "toggle") await user.click(screen.getByLabelText("Скрыть ввод"));
      if (mode === "telnet") {
        Socket.current.emit("session.status", { connected: true, private_input: true });
        Socket.current.emit("terminal.output", { connected: true, text: "Код: " });
      }
      expect(screen.getByLabelText("Пароль")).toHaveAttribute("type", "password");
      await user.keyboard("secret{Enter}");
      expect(fetchMock).toHaveBeenCalledOnce();
      expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toMatchObject({ literal: true });
      Socket.current.emit("session.status", { connected: true, private_input: false });
      Socket.current.emit("terminal.output", { text: "\nТихая поляна" });
      await user.keyboard("{ArrowUp}");
      expect(screen.getByLabelText("Команда")).toHaveValue("");
      expect(screen.getByRole("log")).not.toHaveTextContent("secret");
    },
  );

  it("keeps an unfinished password masked across unrelated game output", async () => {
    const user = userEvent.setup();
    open();
    Socket.current.emit("terminal.output", { text: "Пароль: " });
    await user.keyboard("partial");
    Socket.current.emit("terminal.output", { text: "\nСообщение сервера" });
    expect(screen.getByLabelText("Пароль")).toHaveAttribute("type", "password");
    await user.keyboard("{Enter}");
    expect(screen.getByRole("log")).not.toHaveTextContent("partial");
  });

  it("shows connection failure and allows a retry", async () => {
    const user = userEvent.setup();
    Socket.current.emit("session.status", { connected: false, queue_depth: 0, queue_max: 20 });
    fetchMock.mockResolvedValueOnce(Response.json({ error: {} }, { status: 502 }));
    await user.click(screen.getByText("Подключиться"));
    expect(screen.getByRole("alert")).toHaveTextContent("Сервер Арды недоступен");
    expect(screen.getByText("Подключиться")).toBeEnabled();
  });

  it("replays output after websocket recovery without resending commands", () => {
    vi.useFakeTimers();
    const first = Socket.current;
    open("старое");
    act(() => first.close());
    expect(screen.getByLabelText("Команда")).toBeDisabled();
    act(() => vi.advanceTimersByTime(1500));
    expect(Socket.current).not.toBe(first);
    open("восстановлено");
    expect(screen.getByRole("log").textContent).toBe("восстановлено");
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("shows a repeat warning and refuses a loop without replay", async () => {
    const user = userEvent.setup();
    const field = open();
    Socket.current.emit("queue.repeat_warning", { text: "Остановите цикл." });
    expect(screen.getByRole("log")).toHaveTextContent("Остановите цикл.");
    fetchMock.mockResolvedValueOnce(Response.json({ error: { code: "REPEAT_LIMIT" } }, { status: 429 }));
    await user.keyboard("где поползень{Enter}");
    expect(screen.getByRole("alert")).toHaveTextContent("Лимит повторов");
    expect(field).toHaveValue("где поползень");
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("preserves rejected input and shows errors without replay", async () => {
    const user = userEvent.setup();
    const field = open();
    fetchMock.mockResolvedValueOnce(Response.json({ error: {} }, { status: 429 }));
    await user.keyboard("север{Enter}");
    expect(screen.getByRole("alert")).toHaveTextContent("Очередь заполнена");
    expect(field).toHaveValue("север");
    fetchMock.mockRejectedValueOnce(new Error("offline"));
    await user.keyboard("{Enter}");
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Ответ потерян"));
    expect(fetchMock).toHaveBeenCalledTimes(2);
    Socket.current.emit("queue.send_failed", { queue_depth: 0, queue_max: 20 });
    expect(screen.getByRole("alert")).toHaveTextContent("Не удалось отправить");
  });

  const until = "2026-12-28T14:00:00Z";
  const status = (copilot?: string, copilot_until?: string) =>
    Socket.current.emit("session.status", { connected: false, queue_depth: 0, queue_max: 20, copilot, copilot_until });

  it("hides copilots when the gateway has none", () => {
    status();
    expect(screen.queryByText("Подключить копайлота")).not.toBeInTheDocument();
  });

  const link = (url: string, connect = () => Response.json({ data: {} })) =>
    fetchMock.mockImplementation(async (path: string) =>
      path.endsWith("connect")
        ? connect()
        : Response.json({ data: path.endsWith("link") ? { url, expires_at: until } : { revoked: true } }),
    );
  const paths = () => fetchMock.mock.calls.map(([path]) => path);

  it("hands over one message, connects to the game and takes the link back", async () => {
    const user = userEvent.setup();
    const url = "https://arda.example/copilot#secret";
    link(url);
    status("none");
    await user.click(screen.getByText("Подключить копайлота"));
    status("waiting", until);
    expect(paths()).toEqual(["/api/v0/copilot/link", "/api/v0/session/connect"]);
    const text = (screen.getByLabelText("Сообщение для агента") as HTMLTextAreaElement).value;
    expect(text).toMatch(/^Подключись копайлотом/);
    expect(text.endsWith(`\n${url}`)).toBe(true);
    await user.click(screen.getByText("Скопировать сообщение"));
    expect(await navigator.clipboard.readText()).toBe(text);
    status("connected", until);
    expect(screen.getByText(/На связи, действует до/)).toBeInTheDocument();
    await user.click(screen.getByText("Отключить копайлота"));
    expect(fetchMock).toHaveBeenLastCalledWith("/api/v0/copilot/revoke", expect.anything());
    status("none");
    expect(screen.queryByLabelText("Сообщение для агента")).not.toBeInTheDocument();
    expect(screen.getByText("Получить сообщение для агента")).toBeInTheDocument();
    expect(paths()).toHaveLength(3); // No new link by itself.
  });

  it("keeps the message when the game does not answer", async () => {
    const user = userEvent.setup();
    link("https://arda.example/copilot#k", () => Response.json({ error: {} }, { status: 502 }));
    status("none");
    await user.click(screen.getByText("Подключить копайлота"));
    status("waiting", until);
    expect(screen.getByLabelText("Сообщение для агента")).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("Копайлот попробует подключиться сам");
  });

  it("does not show a link that another tab has replaced", async () => {
    const user = userEvent.setup();
    link("https://arda.example/copilot#old");
    status("none");
    await user.click(screen.getByText("Подключить копайлота"));
    status("waiting", "2026-12-28T14:05:00Z");
    expect(screen.queryByLabelText("Сообщение для агента")).not.toBeInTheDocument();
    expect(screen.getByText("Новое сообщение")).toBeInTheDocument();
  });

  it("leaves an open connection alone and drops a half-typed password", async () => {
    const user = userEvent.setup();
    link("https://arda.example/copilot#k");
    const base = { connected: true, queue_depth: 0, queue_max: 20, copilot: "none" };
    const emit = (event: string, payload: object) => Socket.current.emit(event, payload);
    emit("session.status", { ...base, text: "Пароль: ", private_input: true });
    await user.type(screen.getByLabelText("Пароль"), "полпаро");
    emit("queue.accepted", { ...base, text: "MCP › [скрытая строка]" });
    emit("session.status", { ...base, private_input: false });
    emit("terminal.output", { text: "\nДобро пожаловать\n" });
    expect(screen.getByLabelText("Команда")).toHaveValue("");
    expect(screen.getByRole("log")).toHaveTextContent("MCP › [скрытая строка]");
    await user.click(screen.getByText("Копайлот"));
    expect(paths()).toEqual(["/api/v0/copilot/link"]);
  });
});
