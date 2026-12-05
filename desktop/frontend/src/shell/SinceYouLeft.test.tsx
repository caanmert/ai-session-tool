import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import type { ChatState } from "../api";
import SinceYouLeft, {
  AWAY_MS,
  awayChanges,
  useSinceYouLeft,
} from "./SinceYouLeft";

const chat = (id: string, status: string, title = id): ChatState =>
  ({
    id,
    tool: id.startsWith("c") ? "claude" : "codex",
    title,
    status,
    approvals: [],
    messages: [],
  }) as unknown as ChatState;

afterEach(() => {
  vi.useRealTimers();
});

test("lists what changed, needs-you first", () => {
  const items = awayChanges(
    { x1: "running", x2: "running", c1: "running", x3: "idle", c2: "idle" },
    [
      chat("x1", "idle", "Retry checkout"),
      chat("x2", "error", "Fix token refresh"),
      chat("c1", "waiting", "Map the services"),
      chat("x3", "idle", "Unchanged"),
      chat("c2", "running", "Started again"),
      chat("x4", "running", "Opened by a schedule"),
    ],
  );
  expect(items.map((item) => [item.kind, item.title])).toEqual([
    ["needs", "Map the services"],
    ["failed", "Fix token refresh"],
    ["finished", "Retry checkout"],
    ["new", "Opened by a schedule"],
  ]);
  expect(items[0].state).toBe("Needs your input");
});

function Harness({ chats, open }: { chats: ChatState[]; open: () => void }) {
  const { summary, dismiss } = useSinceYouLeft(chats);
  return summary ? (
    <SinceYouLeft {...summary} onOpen={open} onDismiss={dismiss} />
  ) : null;
}

test("shows a summary only after a long absence with changes", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  vi.setSystemTime(new Date(2026, 11, 5, 14, 2));
  const open = vi.fn();
  const before = [chat("x1", "running", "Retry checkout")];
  const { rerender } = render(<Harness chats={before} open={open} />);

  // A short absence shows nothing.
  act(() => {
    window.dispatchEvent(new Event("blur"));
  });
  vi.setSystemTime(Date.now() + AWAY_MS - 1000);
  rerender(
    <Harness chats={[chat("x1", "idle", "Retry checkout")]} open={open} />,
  );
  act(() => {
    window.dispatchEvent(new Event("focus"));
  });
  expect(screen.queryByRole("region")).toBeNull();

  // A long one lists what changed since leaving.
  rerender(<Harness chats={before} open={open} />);
  act(() => {
    window.dispatchEvent(new Event("blur"));
  });
  vi.setSystemTime(Date.now() + AWAY_MS + 1000);
  rerender(
    <Harness
      chats={[
        chat("x1", "idle", "Retry checkout"),
        chat("c1", "waiting", "Map the services"),
      ]}
      open={open}
    />,
  );
  act(() => {
    window.dispatchEvent(new Event("focus"));
  });
  const summary = screen.getByRole("region", { name: /^Since you left at/ });
  const [first, second] = within(summary).getAllByRole("listitem");
  expect(first).toHaveTextContent("Needs you");
  expect(first).toHaveTextContent("Map the services");
  expect(second).toHaveTextContent("Finished");
  await userEvent.click(
    within(second).getByRole("button", { name: /Retry checkout/ }),
  );
  expect(open).toHaveBeenCalledWith("x1");
  await userEvent.click(
    screen.getByRole("button", { name: "Dismiss summary" }),
  );
  expect(screen.queryByRole("region")).toBeNull();
});

test("a long absence with nothing changed shows nothing", () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const chats = [chat("x1", "idle")];
  render(<Harness chats={chats} open={vi.fn()} />);
  act(() => {
    document.dispatchEvent(new Event("visibilitychange"));
    window.dispatchEvent(new Event("blur"));
  });
  vi.setSystemTime(Date.now() + 2 * AWAY_MS);
  act(() => {
    window.dispatchEvent(new Event("focus"));
  });
  expect(screen.queryByRole("region")).toBeNull();
});
