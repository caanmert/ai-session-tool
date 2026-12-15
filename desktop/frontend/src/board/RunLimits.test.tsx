import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend, ChatState, PartLimits } from "../api";
import RunSummary, { limitWords } from "./RunSummary";
import { fakeDesktop } from "../fakeDesktop";

const part = (id: string, title: string, limits: PartLimits, status = "idle") =>
  ({
    id,
    title,
    tool: "codex",
    project: `/data/copies/${id}/shop`,
    status,
    error: "",
    messages: [],
    approvals: [],
    limits,
    copy: {
      project: "/work/shop",
      base: "abc",
      branch: `ais/${id}`,
      worktree: `/data/copies/${id}/shop`,
      run: "checkout-retries",
    },
  }) as unknown as ChatState;
let backend: Record<string, ReturnType<typeof vi.fn>>;
beforeEach(() => {
  backend = {
    CopyChanges: vi.fn(async (id: string) => ({
      root: "",
      base: "abc",
      hash: "",
      diff: "",
      warnings: [],
      files: [{ path: `src/${id}.ts` }],
    })),
    ProjectCommands: vi.fn(async () => []),
    LiftPartLimits: vi.fn().mockResolvedValue(undefined),
    StartWaitingParts: vi.fn().mockResolvedValue(undefined),
  };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});

test("words what a part has used of its limits", () => {
  const limits = { part: 1, minutes: 30, turns: 3, sent: 1 };
  expect(limitWords(part("a", "A", limits, "running")).words).toBe(
    "Turn 1 of 3 · 30-min limit",
  );
  expect(
    limitWords(part("a", "A", { ...limits, worked: 4 * 60_000 + 59_000 }))
      .words,
  ).toBe("Turn 1 of 3 · 4 of 30 min");
  expect(limitWords(part("a", "A", { ...limits, sent: 3 }))).toEqual({
    words: "Used all 3 turns",
    reached: true,
  });
  expect(
    limitWords(part("a", "A", { ...limits, timedOut: true }, "stopped")),
  ).toEqual({ words: "Stopped at the 30-min limit", reached: true });
  expect(limitWords(part("a", "A", { part: 1, sent: 4 })).words).toBe("");
  expect(
    limitWords(part("a", "A", { ...limits, waiting: "Do it", sent: 0 })).words,
  ).toBe("");
});

test("lifts a part's limits and starts waiting parts on click", async () => {
  render(
    <RunSummary
      run="checkout-retries"
      onOpen={vi.fn()}
      chats={[
        part(
          "a",
          "Retry helper",
          { part: 1, agents: 1, minutes: 30, timedOut: true, sent: 1 },
          "stopped",
        ),
        part("b", "Use it in checkout", {
          part: 2,
          agents: 1,
          minutes: 30,
          waiting: "Use it in checkout",
        }),
      ]}
    />,
  );
  expect(screen.getByText("2 parts · 1 waiting")).toBeVisible();
  const rows = screen.getAllByRole("listitem");
  expect(within(rows[1]).getByText(/Waiting for a free agent/)).toBeVisible();
  expect(within(rows[1]).getByText("Not started")).toBeVisible();
  expect(backend.CopyChanges).not.toHaveBeenCalledWith("b");
  expect(
    within(rows[0]).getByText("Stopped at the 30-min limit"),
  ).toBeVisible();
  await userEvent.click(
    within(rows[0]).getByRole("button", { name: "Lift limits" }),
  );
  expect(backend.LiftPartLimits).toHaveBeenCalledWith("a");
  // Nothing in the run works, so the waiting parts can be started.
  await userEvent.click(
    screen.getByRole("button", { name: "Start waiting parts" }),
  );
  expect(backend.StartWaitingParts).toHaveBeenCalledWith("b");
});

test("waiting parts start on their own while another part works", () => {
  render(
    <RunSummary
      run="checkout-retries"
      onOpen={vi.fn()}
      chats={[
        part("a", "Retry helper", { part: 1, agents: 1, sent: 1 }, "running"),
        part("b", "Docs", { part: 2, agents: 1, waiting: "Docs" }),
      ]}
    />,
  );
  expect(screen.getByText("2 parts · 1 running · 1 waiting")).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "Start waiting parts" }),
  ).toBeNull();
});

test("a part held by a spending limit says why", () => {
  render(
    <RunSummary
      run="checkout-retries"
      onOpen={vi.fn()}
      chats={[
        part("a", "Retry helper", { part: 1, agents: 1, sent: 1 }, "stopped"),
        part("b", "Docs", {
          part: 2,
          agents: 1,
          waiting: "Docs",
          held: "Codex: Weekly is 92% used, at or over your stop at 90%",
        }),
      ]}
    />,
  );
  const row = screen.getAllByRole("listitem")[1];
  expect(within(row).getByText(/Held by a spending limit/)).toBeVisible();
  expect(
    within(row).getByText(
      "Codex: Weekly is 92% used, at or over your stop at 90%",
    ),
  ).toBeVisible();
  // Nothing works, so the user can start it anyway.
  expect(
    screen.getByRole("button", { name: "Start waiting parts" }),
  ).toBeVisible();
});
