import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";
import type { AgentUsage } from "../api";
import TopBar from "./TopBar";

const agent = (
  tool: "claude" | "codex",
  percent: number,
  level: "normal" | "warning" | "reached",
): AgentUsage => ({
  tool,
  limits: [
    { label: "Session", window: "session", percent: 12, level: "normal" },
    { label: "Week", window: "weekly", percent, level },
  ],
  readAt: new Date().toISOString(),
});

const bar = (props: Partial<Parameters<typeof TopBar>[0]> = {}) => (
  <TopBar
    project=""
    busy={false}
    onProject={vi.fn()}
    onAddProject={vi.fn()}
    onSearch={vi.fn()}
    onUsage={vi.fn()}
    onSettings={vi.fn()}
    {...props}
  />
);

test("the top bar sums up each agent's tightest limit and opens Usage", async () => {
  const onUsage = vi.fn();
  render(
    bar({
      onUsage,
      usage: [agent("claude", 88, "warning"), agent("codex", 37, "normal")],
    }),
  );
  const usage = screen.getByRole("button", { name: "Usage" });
  expect(usage).toHaveAttribute(
    "title",
    "Claude Code Week 88%, Codex Week 37%. Open Usage",
  );
  // The percentage carries the level; colour only reinforces it.
  expect(within(usage).getByText("88%")).toHaveClass("warning");
  expect(within(usage).getByText("37%")).toHaveClass("normal");
  await userEvent.click(usage);
  expect(onUsage).toHaveBeenCalledOnce();
});

test("the top bar says how many conversations need you", async () => {
  const onNeeds = vi.fn();
  const { rerender } = render(bar({ needs: 0, onNeeds }));
  expect(screen.queryByRole("button", { name: /need you/ })).toBeNull();
  rerender(bar({ needs: 2, onNeeds }));
  await userEvent.click(screen.getByRole("button", { name: "2 need you" }));
  expect(onNeeds).toHaveBeenCalledOnce();
});

test("without usage data, the top bar still offers Usage and Settings", async () => {
  const onSettings = vi.fn();
  render(bar({ onSettings, page: "settings" }));
  expect(screen.getByRole("button", { name: "Usage" })).toHaveAttribute(
    "title",
    "Usage",
  );
  const settings = screen.getByRole("button", { name: "Settings" });
  expect(settings).toHaveAttribute("aria-current", "page");
  await userEvent.click(settings);
  expect(onSettings).toHaveBeenCalledOnce();
});
