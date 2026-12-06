import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";
import type { ChatMessage, SentTurn } from "../api";
import MessageList from "./MessageList";
import { sentRows } from "./SentDetails";

const words = (sent: SentTurn) => Object.fromEntries(sentRows(sent));

test("words what was sent, in the agent's terms", () => {
  expect(
    words({
      tool: "claude",
      folder: "/work/shop",
      resumed: true,
      configured: true,
      model: "opus",
      effort: "high",
      permissions: "Plan: Reads and proposes a plan. Changes nothing.",
      bytes: 1530,
    }),
  ).toEqual({
    Agent: "Claude Code, continuing its session",
    Folder: "/work/shop",
    Model: "opus, high effort",
    Permissions: "Plan: Reads and proposes a plan. Changes nothing.",
    Message: "1.5 KB, as shown",
  });
  const codex = words({
    tool: "codex",
    folder: "/copies/a/shop",
    permissions: "Default: Edits files in the project.",
    webSearch: "live",
    bytes: 12,
    images: [{ name: "shot.png", mediaType: "image/png", bytes: 48_000 }],
  });
  expect(codex.Agent).toBe("Codex, in a new session");
  expect(codex.Model).toBe("Codex's own setting");
  expect(codex["Web search"]).toBe("Live");
  expect(codex.Image).toBe("shot.png · PNG · 48 KB");
  expect(
    words({ tool: "codex", configured: true, permissions: "", bytes: 1 }).Model,
  ).toBe("Codex's default model");
  const review = words({
    tool: "claude",
    review: true,
    permissions: "Review only: it works in an empty folder.",
    bytes: 52_000,
    text: "Review only the diff below.",
    withDiff: true,
  });
  expect(review.Folder).toBe(
    "An empty temporary folder: only this message is sent",
  );
  expect(review.Message).toBe(
    "52 KB: the instructions below, then the captured diff shown in this review",
  );
});

test("a sent message opens what was sent; an older one has no button", async () => {
  const sent: ChatMessage = {
    id: "u1",
    role: "user",
    kind: "text",
    text: "Review this working-tree snapshot with claude.",
    sent: {
      tool: "claude",
      review: true,
      permissions: "Review only: it works in an empty folder.",
      bytes: 9000,
      text: "Review only the immutable working-tree diff below.",
      withDiff: true,
    },
  };
  const older: ChatMessage = {
    id: "u0",
    role: "user",
    kind: "text",
    text: "Before records were kept",
  };
  render(
    <MessageList
      tool="claude"
      messages={[
        older,
        { id: "a0", role: "assistant", kind: "text", text: "Done." },
        sent,
      ]}
    />,
  );
  const buttons = screen.getAllByRole("button", { name: "What was sent" });
  expect(buttons).toHaveLength(1);
  expect(buttons[0]).toHaveAttribute("aria-expanded", "false");
  await userEvent.click(buttons[0]);
  expect(buttons[0]).toHaveAttribute("aria-expanded", "true");
  const panel = screen.getByRole("region", {
    name: "What was sent to Claude Code",
  });
  expect(
    within(panel).getByText(
      "Review only the immutable working-tree diff below.",
    ),
  ).toBeVisible();
  expect(
    within(panel).getByRole("button", { name: "Copy the text sent" }),
  ).toBeVisible();
  // A review sees no project files, so there is no note about them.
  expect(within(panel).queryByText(/instruction files/)).toBeNull();
  await userEvent.click(buttons[0]);
  expect(screen.queryByRole("region", { name: /What was sent/ })).toBeNull();
});
