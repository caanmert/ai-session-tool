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

test("starts one conversation per task in its own copy, grouped by the run", async () => {
  const create = vi
    .spyOn(api, "NewChatInRun")
    .mockResolvedValueOnce(chat("one"))
    .mockResolvedValueOnce(chat("two"))
    .mockResolvedValueOnce(chat("three"));
  const send = vi.spyOn(api, "SendChat").mockResolvedValue(undefined);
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
  await userEvent.click(screen.getByRole("button", { name: "Start 3 tasks" }));
  expect(create).toHaveBeenCalledTimes(3);
  expect(create).toHaveBeenCalledWith(
    "/work/checkout",
    "codex",
    "checkout-retries",
  );
  expect(send.mock.calls).toEqual([
    ["one", "Retry with backoff"],
    ["two", "Log each retry"],
    ["three", "Document it"],
  ]);
  expect(started).toHaveBeenCalledWith(
    "checkout-retries",
    [chat("one"), chat("two"), chat("three")],
    "",
  );
});

test("says which task did not start and keeps the ones that did", async () => {
  vi.spyOn(api, "NewChatInRun")
    .mockResolvedValueOnce(chat("one"))
    .mockRejectedValueOnce(new Error("the copy could not be created"));
  vi.spyOn(api, "SendChat").mockResolvedValue(undefined);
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
    expect.stringMatching(
      /^Started 1 of 2 tasks\. Task 2 could not start: the copy could not be created/,
    ),
  );
});

test("when nothing starts, the dialog stays open with the reason", async () => {
  vi.spyOn(api, "NewChatInRun").mockRejectedValue(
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
