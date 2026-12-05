import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";
import type { ChatMessage } from "../api";
import { revealAround } from "../ui/Foldable";
import MessageList from "./MessageList";

const text = (id: string, role: string, value: string): ChatMessage => ({
  id,
  role,
  kind: "text",
  text: value,
});
const step = (id: string, status = "completed"): ChatMessage => ({
  id,
  role: "assistant",
  kind: "tool",
  name: "Read",
  status,
  text: "{}",
});

// A turn: your message, two notes with steps between, and the final reply.
const longTurn = (failed = false): ChatMessage[] => [
  text("u1", "user", "Make checkout retries safe"),
  text("n1", "assistant", "Let me look at the retry helper."),
  step("s1"),
  step("s2"),
  text("n2", "assistant", "Now the tests."),
  step("s3", failed ? "failed" : "completed"),
  text("a1", "assistant", "Retries now reuse one request key."),
];

test("a finished turn folds its progress notes and keeps the final reply open", async () => {
  render(<MessageList tool="codex" messages={longTurn()} />);
  const summary = screen.getByRole("button", {
    name: "2 progress notes · 3 steps",
  });
  expect(summary).toHaveAttribute("aria-expanded", "false");
  expect(
    screen.getByText("Let me look at the retry helper."),
  ).not.toBeVisible();
  expect(screen.getByText("Make checkout retries safe")).toBeVisible();
  expect(screen.getByText("Retries now reuse one request key.")).toBeVisible();
  await userEvent.click(summary);
  expect(summary).toHaveAttribute("aria-expanded", "true");
  expect(screen.getByText("Let me look at the retry helper.")).toBeVisible();
  expect(screen.getByText("Now the tests.")).toBeVisible();
});

test("a failed step is named in the folded line", () => {
  render(<MessageList tool="codex" messages={longTurn(true)} />);
  expect(
    screen.getByRole("button", { name: "2 progress notes · 3 steps 1 failed" }),
  ).toBeVisible();
});

test("running turns, short turns and turns with a notice stay open", () => {
  const { rerender } = render(
    <MessageList tool="codex" messages={longTurn()} busy />,
  );
  expect(screen.queryByRole("button", { name: /progress note/ })).toBeNull();
  // A turn with one note is short enough already.
  rerender(
    <MessageList
      tool="codex"
      messages={[
        text("u1", "user", "Fix it"),
        text("n1", "assistant", "Looking."),
        step("s1"),
        text("a1", "assistant", "Fixed."),
      ]}
    />,
  );
  expect(screen.queryByRole("button", { name: /progress note/ })).toBeNull();
  // A message from ais in the middle, such as an error, is never hidden.
  rerender(
    <MessageList
      tool="codex"
      messages={[
        ...longTurn().slice(0, 3),
        text("x1", "system", "The agent stopped responding."),
        ...longTurn().slice(3),
      ]}
    />,
  );
  expect(screen.queryByRole("button", { name: /progress note/ })).toBeNull();
  expect(screen.getByText("The agent stopped responding.")).toBeVisible();
});

test("only the turn before your latest message folds while a new one runs", () => {
  render(
    <MessageList
      tool="codex"
      busy
      messages={[
        ...longTurn(),
        text("u2", "user", "Also log the retries"),
        text("n3", "assistant", "Adding a log line."),
        step("s4", "running"),
        text("n4", "assistant", "Checking the format."),
      ]}
    />,
  );
  expect(screen.getAllByRole("button", { name: /progress note/ })).toHaveLength(
    1,
  );
  expect(screen.getByText("Checking the format.")).toBeVisible();
});

test("find opens the fold when a match is inside", () => {
  const { container } = render(
    <MessageList tool="codex" messages={longTurn()} />,
  );
  const note = screen.getByText("Now the tests.");
  act(() => revealAround(note, container));
  expect(
    screen.getByRole("button", { name: "2 progress notes · 3 steps" }),
  ).toHaveAttribute("aria-expanded", "true");
  expect(note).toBeVisible();
});
