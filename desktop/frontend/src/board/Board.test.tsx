import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend, ChatState, Run, RunTaskStatus, Tool } from "../api";
import Board from "./Board";
import { runTaskState } from "./runTasks";
import { fakeDesktop } from "../fakeDesktop";

const chat = (id: string, patch: Partial<ChatState>): ChatState =>
  ({
    id,
    tool: "codex",
    project: "/work/checkout",
    title: `Task ${id}`,
    status: "idle",
    error: "",
    messages: [],
    approvals: [],
    ...patch,
  }) as ChatState;
const tools: Tool[] = [
  { name: "codex", path: "/bin/codex", available: true },
  { name: "claude", path: "", available: false },
];
const answer = vi.fn();
type FakeRun = { run: Run; tasks: RunTaskStatus[]; fail?: boolean };
let runs: FakeRun[] = [];
const run = (id: string, createdAt: string): Run => ({
  id,
  tool: "claude",
  repository: "/work/checkout",
  base: "abc",
  createdAt,
  notifications: true,
  tasks: [],
});
const task = (
  window: string,
  patch: Partial<RunTaskStatus>,
): RunTaskStatus => ({
  task: { window, prompt: `Prompt ${window}`, branch: "b", path: "/p" },
  state: "running",
  attention: false,
  quiet: false,
  files: [],
  ...patch,
});
beforeEach(() => {
  answer.mockReset().mockResolvedValue(undefined);
  runs = [];
  window.go = fakeDesktop({
    main: {
      App: {
        AnswerChat: answer,
        ListRuns: async () => runs.map((item) => item.run),
        RunStatus: async (id: string) => {
          const item = runs.find((entry) => entry.run.id === id)!;
          if (item.fail) throw new Error("tmux is not running");
          return { id, base: "abc", tasks: item.tasks };
        },
      } as unknown as Backend,
    },
  });
});

test("groups conversations by what they need, with Needs you first", () => {
  render(
    <Board
      tools={tools}
      onOpen={vi.fn()}
      onOpenRun={vi.fn()}
      chats={[
        chat("a", { status: "running", activeModel: "codex-demo" }),
        chat("b", { status: "error", error: "The agent exited (1)." }),
        chat("c", { tool: "claude", status: "stopped" }),
      ]}
    />,
  );
  const headings = screen
    .getAllByRole("heading", { level: 2 })
    .map((h) => h.textContent);
  expect(headings).toEqual(["Needs you0", "Running1", "Queued0", "Done2"]);
  // Empty columns stay in place so the layout does not jump.
  expect(screen.getByText("Nothing is waiting for you.")).toBeVisible();
  expect(screen.getByText("The agent exited (1).")).toBeVisible();
  expect(screen.getByText(/Stopped by you/)).toBeVisible();
  // Each agent in one line: what it is running, or that it is missing.
  expect(screen.getByText("1 running")).toBeVisible();
  // Each card says when it last changed.
  expect(
    screen
      .getByRole("article", { name: "Task a, Codex" })
      .querySelector("time"),
  ).toBeTruthy();
  expect(screen.getByText("Not installed")).toBeVisible();
});

test("approves or denies a simple request in place and opens the conversation on request", async () => {
  const open = vi.fn();
  render(
    <Board
      tools={tools}
      onOpen={open}
      onOpenRun={vi.fn()}
      chats={[
        chat("a", {
          status: "waiting",
          approvals: [
            {
              id: "req-1",
              title: "Run checkout tests",
              detail: "npm test -- checkout",
              questions: [],
            },
          ],
        }),
      ]}
    />,
  );
  const card = screen.getByRole("article", { name: "Task a, Codex" });
  expect(within(card).getByText("Needs approval")).toBeVisible();
  expect(within(card).getByText("npm test -- checkout")).toBeVisible();
  await userEvent.click(within(card).getByRole("button", { name: "Deny" }));
  expect(answer).toHaveBeenCalledWith("a", "req-1", false, {});
  await userEvent.click(within(card).getByRole("button", { name: "Task a" }));
  expect(open).toHaveBeenCalledWith("a");
});

test("sends questions to the conversation and reports a failed answer", async () => {
  const open = vi.fn();
  answer.mockRejectedValue(new Error("This request was already answered."));
  render(
    <Board
      tools={tools}
      onOpen={open}
      onOpenRun={vi.fn()}
      chats={[
        chat("q", {
          status: "waiting",
          approvals: [
            {
              id: "req-q",
              title: "Choose a target",
              detail: "",
              questions: [{ id: "t", text: "Which target?", options: [] }],
            },
          ],
        }),
        chat("a", {
          status: "waiting",
          approvals: [
            {
              id: "req-a",
              title: "Delete dist",
              detail: "rm -rf dist",
              questions: [],
            },
          ],
        }),
      ]}
    />,
  );
  const question = screen.getByRole("article", { name: "Task q, Codex" });
  expect(within(question).getByText("Has a question")).toBeVisible();
  expect(
    within(question).queryByRole("button", { name: "Allow once" }),
  ).not.toBeInTheDocument();
  await userEvent.click(
    within(question).getByRole("button", { name: "Reply in conversation" }),
  );
  expect(open).toHaveBeenCalledWith("q");
  const approval = screen.getByRole("article", { name: "Task a, Codex" });
  await userEvent.click(
    within(approval).getByRole("button", { name: "Allow once" }),
  );
  expect(await within(approval).findByRole("alert")).toHaveTextContent(
    "already answered",
  );
});

test("shows parallel-run tasks in the same columns, with process state and attention kept apart", async () => {
  runs = [
    {
      run: run("ais-new", "2026-11-15T10:00:00Z"),
      tasks: [
        task("task-1", {
          attention: true,
          files: [{ status: "M", path: "a.ts" }],
        }),
        task("task-2", {}),
        task("task-3", {
          state: "exited",
          exitCode: 0,
          files: [
            { status: "M", path: "a.ts" },
            { status: "A", path: "b.ts" },
          ],
        }),
        task("task-4", { state: "missing", error: "The worktree is missing." }),
      ],
    },
    { run: run("ais-broken", "2026-11-14T10:00:00Z"), tasks: [], fail: true },
  ];
  const openRun = vi.fn();
  const agents: Tool[] = [
    { name: "claude", path: "/bin/claude", available: true },
  ];
  render(
    <Board tools={agents} chats={[]} onOpen={vi.fn()} onOpenRun={openRun} />,
  );
  const needs = await screen.findByRole("article", {
    name: "Prompt task-1, terminal run task",
  });
  // The agent strip counts running run tasks, like the Running column.
  expect(screen.getByText("1 running")).toBeVisible();
  // Still running, and separately marked as wanting attention.
  expect(within(needs).getByText("Running")).toBeVisible();
  expect(within(needs).getByText("Agent alert")).toBeVisible();
  expect(within(needs).getByText("1 changed file to review")).toBeVisible();
  const headings = screen
    .getAllByRole("heading", { level: 2 })
    .map((h) => h.textContent);
  expect(headings).toEqual(["Needs you1", "Running1", "Queued0", "Done2"]);
  const done = screen.getByRole("article", {
    name: "Prompt task-3, terminal run task",
  });
  expect(within(done).getByText("Finished")).toBeVisible();
  expect(runTaskState({ state: "exited", exitCode: 2 } as RunTaskStatus)).toBe(
    "Ended with an error (2)",
  );
  expect(within(done).getByText("2 changed files to review")).toBeVisible();
  expect(screen.getByText("The worktree is missing.")).toBeVisible();
  // A run that cannot be inspected is reported without hiding the others.
  expect(screen.getByRole("status")).toHaveTextContent(
    "ais-broken: tmux is not running",
  );
  await userEvent.click(
    within(done).getByRole("button", { name: "Prompt task-3" }),
  );
  expect(openRun).toHaveBeenCalledWith("ais-new", "task-3");
});

test("tasks of a parallel run carry its name and can be shown on their own", async () => {
  const copy = (run?: string) => ({
    project: "/work/checkout",
    base: "abc",
    branch: "ais/1",
    worktree: "/data/copies/1/checkout",
    run,
  });
  render(
    <Board
      chats={[
        chat("a", { status: "running", copy: copy("checkout-retries") }),
        chat("b", { status: "idle", copy: copy("checkout-retries") }),
        chat("c", { status: "idle" }),
      ]}
      tools={tools}
      onOpen={vi.fn()}
      onOpenRun={vi.fn()}
    />,
  );
  const card = screen.getByRole("article", { name: "Task a, Codex" });
  expect(within(card).getByText("checkout-retries")).toBeVisible();
  expect(screen.getByRole("article", { name: "Task c, Codex" })).toBeVisible();
  await userEvent.click(
    within(screen.getByRole("group", { name: "Show" })).getByRole("button", {
      name: "Run: checkout-retries",
    }),
  );
  expect(screen.queryByRole("article", { name: "Task c, Codex" })).toBeNull();
  expect(screen.getAllByRole("article")).toHaveLength(2);
});

test("without runs there is no run filter", () => {
  render(
    <Board
      chats={[chat("c", { status: "idle" })]}
      tools={tools}
      onOpen={vi.fn()}
      onOpenRun={vi.fn()}
    />,
  );
  expect(screen.queryByRole("group", { name: "Show" })).toBeNull();
});

test("shows one agent's work, and waiting parts of a run in Queued", async () => {
  render(
    <Board
      chats={[
        chat("a", { status: "running" }),
        chat("b", { tool: "claude", status: "idle" }),
        chat("q", {
          status: "idle",
          limits: { part: 2, agents: 1, waiting: "Do it" },
          copy: {
            project: "/work/checkout",
            base: "abc",
            branch: "ais/2",
            worktree: "/data/copies/2/checkout",
            run: "retries",
          },
        }),
      ]}
      tools={[
        { name: "codex", path: "/bin/codex", available: true },
        { name: "claude", path: "/bin/claude", available: true },
      ]}
      onOpen={vi.fn()}
      onOpenRun={vi.fn()}
    />,
  );
  const queued = screen.getByRole("region", { name: /Queued/ });
  const part = within(queued).getByRole("article", { name: "Task q, Codex" });
  expect(within(part).getByText("Waiting for a free agent")).toBeVisible();
  expect(within(part).getByText("retries · 2")).toBeVisible();
  const show = screen.getByRole("group", { name: "Show" });
  expect(
    within(show)
      .getAllByRole("button")
      .map((b) => b.textContent),
  ).toEqual(["All", "Codex", "Claude Code", "Run: retries"]);
  await userEvent.click(
    within(show).getByRole("button", { name: "Claude Code" }),
  );
  expect(
    within(show).getByRole("button", { name: "Claude Code" }),
  ).toHaveAttribute("aria-pressed", "true");
  expect(screen.getAllByRole("article")).toHaveLength(1);
  expect(
    screen.getByRole("article", { name: "Task b, Claude Code" }),
  ).toBeVisible();
});

test("says how long ago, in a few characters", async () => {
  const { since } = await import("./since");
  const now = Date.parse("2026-12-08T12:00:00Z");
  expect(since("2026-12-08T11:59:40Z", now)).toBe("now");
  expect(since("2026-12-08T11:54:00Z", now)).toBe("6m");
  expect(since("2026-12-08T09:30:00Z", now)).toBe("2h");
  expect(since("2026-12-05T12:00:00Z", now)).toBe("3d");
  expect(since(undefined, now)).toBe("");
});
