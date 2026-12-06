import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import { api, type ChatState, type Project, type Tool } from "../api";
import NewRunDialog from "./NewRunDialog";

const projects: Project[] = [
  {
    path: "/work/checkout",
    name: "checkout",
    sessions: 3,
    available: true,
    recent: true,
  },
];
const tools: Tool[] = [
  { name: "codex", path: "/bin/codex", available: true },
  { name: "claude", path: "", available: false },
];
const chat = (id: string) => ({ id }) as ChatState;

afterEach(() => vi.restoreAllMocks());

async function fill(tasks: string[]) {
  await userEvent.type(screen.getByLabelText("Run name"), "checkout-retries");
  for (const [index, text] of tasks.entries()) {
    if (index > 1)
      await userEvent.click(screen.getByRole("button", { name: "Add task" }));
    await userEvent.type(screen.getByLabelText(`Task ${index + 1}`), text);
  }
}

test("starts the run's tasks within the limits chosen", async () => {
  const run = vi.spyOn(api, "StartParallelRun").mockResolvedValue({
    chats: [chat("one"), chat("two"), chat("three")],
  });
  const started = vi.fn();
  render(
    <NewRunDialog
      projects={projects}
      tools={tools}
      onStarted={started}
      onClose={vi.fn()}
    />,
  );
  const start = screen.getByRole("button", { name: "Start tasks" });
  expect(start).toBeDisabled();
  await fill(["Retry with backoff", "Log each retry", "Document it"]);
  // All at once, 30 minutes and 3 turns per part unless changed.
  expect(screen.getByLabelText("Agents at once")).toHaveValue("0");
  expect(screen.getByLabelText("Time per part")).toHaveValue("30");
  expect(screen.getByLabelText("Turns per part")).toHaveValue("3");
  await userEvent.selectOptions(screen.getByLabelText("Agents at once"), "2");
  await userEvent.selectOptions(
    screen.getByLabelText("Time per part"),
    "No limit",
  );
  await userEvent.click(screen.getByRole("button", { name: "Start 3 tasks" }));
  expect(run).toHaveBeenCalledWith(
    "/work/checkout",
    "codex",
    "checkout-retries",
    ["Retry with backoff", "Log each retry", "Document it"],
    { agents: 2, minutes: 0, turns: 3 },
  );
  expect(started).toHaveBeenCalledWith(
    "checkout-retries",
    [chat("one"), chat("two"), chat("three")],
    "",
  );
});

test("passes on what went wrong after the first part", async () => {
  vi.spyOn(api, "StartParallelRun").mockResolvedValue({
    chats: [chat("one")],
    problem: "Created 1 of 2 parts. Part 2 could not be created: no space",
  });
  const started = vi.fn();
  render(
    <NewRunDialog
      projects={projects}
      tools={tools}
      onStarted={started}
      onClose={vi.fn()}
    />,
  );
  await fill(["Retry with backoff", "Log each retry"]);
  await userEvent.click(screen.getByRole("button", { name: "Start 2 tasks" }));
  expect(started).toHaveBeenCalledWith(
    "checkout-retries",
    [chat("one")],
    "Created 1 of 2 parts. Part 2 could not be created: no space",
  );
});

test("when nothing starts, the dialog stays open with the reason", async () => {
  vi.spyOn(api, "StartParallelRun").mockRejectedValue(
    new Error("a separate copy needs a Git repository"),
  );
  const started = vi.fn();
  render(
    <NewRunDialog
      projects={projects}
      tools={tools}
      onStarted={started}
      onClose={vi.fn()}
    />,
  );
  await fill(["Retry with backoff"]);
  await userEvent.click(screen.getByRole("button", { name: "Start 1 task" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "a separate copy needs a Git repository",
  );
  expect(started).not.toHaveBeenCalled();
});
