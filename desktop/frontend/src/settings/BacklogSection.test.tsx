import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend, Backlog, BacklogJob, BacklogRule, Tool } from "../api";
import { fakeDesktop } from "../fakeDesktop";
import BacklogSection, { runWords, STARTERS } from "./BacklogSection";

const projects = ["shop", "blog"].map((name) => ({
  path: `/work/${name}`,
  name,
  sessions: 1,
  available: true,
  recent: true,
}));
const tools = ["codex", "claude"].map((name) => ({
  name,
  available: true,
})) as Tool[];
const job = (id: string, change: Partial<BacklogJob> = {}): BacklogJob => ({
  id,
  name: id,
  project: "/work/shop",
  tool: "codex",
  prompt: "Do it",
  mode: "",
  weekly: false,
  ...change,
});
let backlog: Backlog;
let backend: Record<string, ReturnType<typeof vi.fn>>;
beforeEach(() => {
  backlog = {
    rule: {
      enabled: false,
      hours: 24,
      below: 60,
      stopAt: 80,
      atOnce: 1,
      perWeek: 3,
      minutes: 30,
    },
    jobs: [],
    holds: [],
    runs: [],
  };
  backend = {
    Backlog: vi.fn(async () => structuredClone(backlog)),
    SetBacklogRule: vi.fn(async (rule: BacklogRule) => {
      backlog.rule = rule;
    }),
    SaveBacklogJob: vi.fn(async (next: BacklogJob) => {
      const saved = { ...next, id: next.id || "new" };
      backlog.jobs = [...backlog.jobs.filter((j) => j.id !== saved.id), saved];
      return saved;
    }),
    MoveBacklogJob: vi.fn(async () => {}),
    DeleteBacklogJob: vi.fn(async (id: string) => {
      backlog.jobs = backlog.jobs.filter((j) => j.id !== id);
    }),
    RunBacklogJob: vi.fn(async () => ({ id: "chat-9" })),
  };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});

test("says what came of a run", () => {
  const run = {
    job: "a",
    name: "a",
    project: "/work/shop",
    tool: "codex" as const,
    chat: "c",
    startedAt: "2026-12-06T20:00:00Z",
    files: 0,
  };
  expect(runWords({ ...run, result: "running" })).toBe("Working…");
  expect(runWords({ ...run, result: "finished" })).toBe(
    "Finished · no files changed",
  );
  expect(runWords({ ...run, result: "stopped", files: 1, declined: 2 })).toBe(
    "Stopped · 1 file changed · 2 requests declined",
  );
});

test("turns on only after a confirmation that says what will happen", async () => {
  backlog.jobs = [job("Docs"), job("Old", { done: true })];
  render(<BacklogSection tools={tools} projects={projects} />);
  await userEvent.click(
    await screen.findByRole("switch", { name: "Run jobs on leftover usage" }),
  );
  const dialog = screen.getByRole("dialog", {
    name: "Run jobs on leftover usage?",
  });
  expect(dialog).toHaveTextContent(
    "at most 3 jobs per week, 30 minutes each, until any limit reaches 80%. 1 job is waiting.",
  );
  expect(within(dialog).getByRole("button", { name: "Cancel" })).toHaveFocus();
  expect(backend.SetBacklogRule).not.toHaveBeenCalled();
  await userEvent.click(
    within(dialog).getByRole("button", { name: "Turn on" }),
  );
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(backlog.rule.enabled).toBe(true);
  // Turning it off asks nothing.
  await userEvent.click(screen.getByRole("switch"));
  await waitFor(() => expect(backlog.rule.enabled).toBe(false));
});

test("changes the rule, and never offers a stop below the start", async () => {
  render(<BacklogSection tools={tools} projects={projects} />);
  await userEvent.selectOptions(
    await screen.findByRole("combobox", {
      name: "Start before the weekly reset",
    }),
    "48",
  );
  expect(backend.SetBacklogRule).toHaveBeenCalledWith({
    ...backlog.rule,
    hours: 48,
  });
  const stop = screen.getByRole("combobox", {
    name: "Stop when any limit reaches",
  });
  expect(within(stop).getByRole("option", { name: "60%" })).toBeDisabled();
  expect(within(stop).getByRole("option", { name: "70%" })).toBeEnabled();
});

test("adds a job from a starter in the agent's own mode", async () => {
  render(<BacklogSection tools={tools} projects={projects} />);
  await userEvent.click(await screen.findByRole("button", { name: "New job" }));
  const save = screen.getByRole("button", { name: "Save job" });
  expect(save).toBeDisabled();
  await userEvent.selectOptions(
    screen.getByRole("combobox", { name: "Start from" }),
    "Update the docs",
  );
  const mode = screen.getByRole("combobox", { name: "Mode" });
  expect(mode).toHaveValue("");
  // Claude Code needs Auto-edit to edit with nobody there.
  await userEvent.selectOptions(
    screen.getByRole("combobox", { name: "Agent" }),
    "claude",
  );
  expect(mode).toHaveValue("acceptEdits");
  await userEvent.selectOptions(
    screen.getByRole("combobox", { name: "Start from" }),
    "Review recent changes",
  );
  expect(mode).toHaveValue("plan");
  await userEvent.selectOptions(
    screen.getByRole("combobox", { name: "Runs" }),
    "weekly",
  );
  await userEvent.click(save);
  expect(backend.SaveBacklogJob).toHaveBeenCalledWith({
    id: "",
    name: "Review recent changes",
    project: "/work/shop",
    tool: "claude",
    prompt: STARTERS[0].prompt,
    mode: "plan",
    weekly: true,
  });
  expect(
    await screen.findByText("shop · Claude Code · Plan · every week"),
  ).toBeVisible();
});

test("keeps the form open when a job can't be saved", async () => {
  backend.SaveBacklogJob.mockRejectedValue(new Error("not a Git repository"));
  backlog.jobs = [job("Docs")];
  render(<BacklogSection tools={tools} projects={projects} />);
  await userEvent.click(
    await screen.findByRole("button", { name: "Edit Docs" }),
  );
  await userEvent.click(screen.getByRole("button", { name: "Save job" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "not a Git repository",
  );
  expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("Docs");
});

test("orders, runs and removes jobs", async () => {
  backlog.jobs = [
    job("Docs"),
    job("Lint", { note: "Not started: no commits yet" }),
    job("Tests", { done: true }),
  ];
  const open = vi.fn();
  render(
    <BacklogSection tools={tools} projects={projects} onOpenChat={open} />,
  );
  expect(await screen.findByText("Not started: no commits yet")).toBeVisible();
  expect(screen.getByRole("button", { name: "Move Docs up" })).toBeDisabled();
  expect(
    screen.getByRole("button", { name: "Move Tests down" }),
  ).toBeDisabled();
  await userEvent.click(screen.getByRole("button", { name: "Move Lint up" }));
  expect(backend.MoveBacklogJob).toHaveBeenCalledWith("Lint", 0);
  const run = screen.getByRole("button", { name: "Run Docs now" });
  await waitFor(() => expect(run).toBeEnabled());
  await userEvent.click(run);
  await waitFor(() => expect(open).toHaveBeenCalledWith("chat-9"));
  // A job that is done says that saving it queues it again.
  expect(screen.getByRole("button", { name: "Edit Tests" })).toHaveTextContent(
    "Queue again…",
  );
  const remove = screen.getByRole("button", { name: "Remove Docs" });
  await waitFor(() => expect(remove).toBeEnabled());
  await userEvent.click(remove);
  await userEvent.click(
    within(screen.getByRole("dialog", { name: "Remove “Docs”?" })).getByRole(
      "button",
      { name: "Remove" },
    ),
  );
  await waitFor(() => expect(screen.queryByText("Docs")).toBeNull());
});

test("shows why nothing starts, and what ran", async () => {
  backlog.rule.enabled = true;
  backlog.holds = [
    {
      tool: "claude",
      at: new Date().toISOString(),
      note: "Claude Code: Weekly is 90% used; jobs start below 60%.",
    },
  ];
  backlog.runs = [
    {
      job: "Docs",
      name: "Docs",
      project: "/work/shop",
      tool: "codex",
      chat: "chat-1",
      startedAt: new Date().toISOString(),
      result: "finished",
      files: 2,
      declined: 1,
      reply: "Corrected the README.",
    },
  ];
  const open = vi.fn();
  render(
    <BacklogSection tools={tools} projects={projects} onOpenChat={open} />,
  );
  expect(
    await screen.findByText(/^Not now: Claude Code: Weekly/),
  ).toBeVisible();
  expect(
    screen.getByText("Finished · 2 files changed · 1 request declined"),
  ).toBeVisible();
  expect(screen.getByText("Corrected the README.")).toBeVisible();
  await userEvent.click(screen.getByRole("button", { name: "Open Docs" }));
  expect(open).toHaveBeenCalledWith("chat-1");
});
