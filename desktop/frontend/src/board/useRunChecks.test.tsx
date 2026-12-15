import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend, ChatState, ProjectRunState } from "../api";
import RunSummary from "./RunSummary";
import { checkFailed, checkWords, preferredCommand } from "./useRunChecks";
import { fakeDesktop } from "../fakeDesktop";

const part = (id: string, title: string, status = "idle") =>
  ({
    id,
    title,
    tool: "codex",
    project: `/data/copies/${id}/shop`,
    status,
    error: "",
    messages: [],
    approvals: [],
    copy: {
      project: "/work/shop",
      base: "abc",
      branch: `ais/${id}`,
      worktree: `/data/copies/${id}/shop`,
      run: "checkout-retries",
    },
  }) as unknown as ChatState;
const ended = (exitCode: number, output = ""): ProjectRunState => ({
  command: "npm test",
  running: false,
  exitCode,
  output,
  startedAt: "2026-12-06T10:00:00Z",
});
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
    ProjectCommands: vi.fn(async () => [
      { label: "build", command: "npm run build", source: "package.json" },
      { label: "test", command: "npm test", source: "package.json" },
    ]),
    StartProjectCommand: vi.fn(async (id: string) =>
      id === "a" ? ended(0, "ok") : ended(1, "1 failing\nexpected 3, got 4"),
    ),
    ProjectRun: vi.fn(),
    SendChat: vi.fn().mockResolvedValue(undefined),
    BringBackCopy: vi.fn(),
  };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});

test("prefers a test or check command and words each outcome", () => {
  expect(
    preferredCommand([
      { label: "build", command: "make build", source: "Makefile" },
      { label: "verify", command: "make verify", source: "Makefile" },
    ])?.command,
  ).toBe("make verify");
  expect(checkWords(ended(0))).toBe("Checks passed");
  expect(checkWords(ended(2))).toBe("Checks failed (exit 2)");
  expect(checkWords({ ...ended(0), running: true })).toBe("Checking…");
  expect(checkFailed(ended(0))).toBe(false);
  expect(checkFailed({ error: "no folder" })).toBe(true);
});

test("checks run only on click, and a failure goes back only on click", async () => {
  render(
    <RunSummary
      run="checkout-retries"
      onOpen={vi.fn()}
      chats={[
        part("a", "Retry helper"),
        part("b", "Use it in checkout"),
        part("c", "Docs", "running"),
      ]}
    />,
  );
  const command = await screen.findByRole("combobox", { name: "Check with" });
  await waitFor(() => expect(command).toHaveValue("npm test"));
  expect(backend.StartProjectCommand).not.toHaveBeenCalled();
  await userEvent.click(
    screen.getByRole("button", { name: "Run checks in 2 finished parts" }),
  );
  // Each finished part is checked in its own copy; the running one isn't.
  expect(backend.StartProjectCommand.mock.calls).toEqual([
    ["a", "npm test"],
    ["b", "npm test"],
  ]);
  const items = screen.getAllByRole("listitem");
  expect(items[0]).toHaveTextContent("Checks passed");
  expect(items[1]).toHaveTextContent("Checks failed (exit 1)");
  expect(backend.SendChat).not.toHaveBeenCalled();
  // A failed part isn't brought back with the others.
  expect(
    screen.getByRole("button", { name: "Bring back 1 part without overlaps…" }),
  ).toBeVisible();

  await userEvent.click(
    within(items[1]).getByRole("button", { name: "Send the failure to Codex" }),
  );
  expect(backend.SendChat).toHaveBeenCalledTimes(1);
  const [id, message] = backend.SendChat.mock.calls[0];
  expect(id).toBe("b");
  expect(message).toContain("I ran `npm test` and it failed with exit code 1.");
  expect(message).toContain("expected 3, got 4");
  expect(within(items[1]).getByText("Failure sent")).toBeVisible();
});

test("a project without commands says how to check instead", async () => {
  backend.ProjectCommands = vi.fn().mockResolvedValue([]);
  render(
    <RunSummary
      run="checkout-retries"
      onOpen={vi.fn()}
      chats={[part("a", "Retry helper")]}
    />,
  );
  expect(
    await screen.findByText(/The project offers no command to check with/),
  ).toBeVisible();
  expect(screen.queryByRole("button", { name: /Run checks/ })).toBeNull();
});
