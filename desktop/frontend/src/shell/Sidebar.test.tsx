import { useState } from "react";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";
import type { ChatState, Snapshot } from "../api";
import Sidebar from "./Sidebar";

const snapshot = {
  sessions: [],
  projects: [],
  tools: [
    { name: "codex", available: true, path: "/bin/codex" },
    { name: "claude", available: true, path: "/bin/claude" },
  ],
} as unknown as Snapshot;
const chats = [
  {
    id: "a",
    title: "Fix webhook retries",
    tool: "codex",
    project: "/api",
    status: "idle",
  },
  {
    id: "b",
    title: "Review checkout",
    tool: "claude",
    project: "/api",
    status: "waiting",
  },
  {
    id: "c",
    title: "Docs pass",
    tool: "codex",
    project: "/docs",
    status: "running",
  },
] as ChatState[];

function Shell({ rail = false, select = vi.fn() }) {
  const [folded, setFolded] = useState<string[]>([]);
  const [active, setActive] = useState("a");
  return (
    <Sidebar
      view="chat"
      snapshot={snapshot}
      chats={chats}
      activeChat={active}
      closingChat=""
      newButton={{ current: null }}
      canStart
      rail={rail}
      folded={folded}
      onFold={(key) =>
        setFolded((keys) =>
          keys.includes(key) ? keys.filter((k) => k !== key) : [...keys, key],
        )
      }
      onNew={vi.fn()}
      onHistory={vi.fn()}
      onBoard={vi.fn()}
      onIssues={vi.fn()}
      onUsage={vi.fn()}
      onSelectChat={(id) => {
        select(id);
        setActive(id);
      }}
      onCloseChat={vi.fn()}
    />
  );
}

test("sections fold, say what they hold, and keep the open conversation in view", async () => {
  render(<Shell />);
  const agents = screen.getByRole("button", { name: "Agents" });
  expect(agents).toHaveAttribute("aria-expanded", "true");
  await userEvent.click(agents);
  expect(
    screen.getByRole("button", { name: "Agents, folded, 2" }),
  ).toHaveAttribute("aria-expanded", "false");
  // The agent rows are folded away.
  expect(screen.queryByTitle("/bin/codex")).toBeNull();

  // What needs you comes first, in its own group, naming its project.
  const needs = screen.getByRole("region", { name: "Needs you" });
  expect(
    within(needs).getByRole("button", { name: /^Review checkout/ }),
  ).toHaveTextContent("Needs your input · api");
  const api = screen.getByRole("region", { name: "api" });
  expect(within(api).queryByText("Review checkout")).toBeNull();

  await userEvent.click(screen.getByRole("button", { name: "Needs you" }));
  const folded = screen.getByRole("button", { name: "Needs you, folded, 1" });
  expect(within(folded).getByText("1")).toBeVisible();
  expect(screen.queryByRole("button", { name: /^Review checkout/ })).toBeNull();
  // Folding a group keeps the open conversation in view.
  await userEvent.click(screen.getByRole("button", { name: "api" }));
  expect(
    screen.getByRole("button", { name: /^Fix webhook retries/ }),
  ).toBeVisible();
  // Arrow keys move only through what is shown.
  screen.getByRole("button", { name: /^Fix webhook retries/ }).focus();
  await userEvent.keyboard("{ArrowDown}");
  expect(screen.getByRole("button", { name: /^Docs pass/ })).toHaveFocus();
  await userEvent.click(folded);
  expect(
    screen.getByRole("button", { name: /^Review checkout/ }),
  ).toBeVisible();
});

test("the narrow sidebar keeps every destination, agent and conversation reachable", async () => {
  const select = vi.fn();
  render(<Shell rail select={select} />);
  const sidebar = screen.getByRole("complementary", { name: "Workspace" });
  expect(
    within(sidebar).getByRole("button", { name: "New task" }),
  ).toHaveAttribute("title", "New task (⌘N)");
  for (const name of ["History", "Issues & PRs"])
    expect(within(sidebar).getByRole("button", { name })).toBeVisible();
  // Usage and Settings live in the top bar, Terminal runs on the board and
  // Saved work on History.
  for (const name of ["Usage", "Terminal runs", "Saved work", "Settings"])
    expect(within(sidebar).queryByRole("button", { name })).toBeNull();
  // A conversation waiting for you is counted on the board.
  expect(
    within(sidebar).getByRole("button", { name: "Agents board, 1 need you" }),
  ).toHaveTextContent("1");
  expect(
    within(sidebar).getByRole("button", {
      name: "Codex: Installed. Open usage limits",
    }),
  ).toBeVisible();
  const waiting = within(sidebar).getByRole("button", {
    name: "Review checkout, Claude, Needs your input",
  });
  await userEvent.click(waiting);
  expect(select).toHaveBeenCalledWith("b");
  expect(waiting).toHaveAttribute("aria-pressed", "true");
  await userEvent.keyboard("{ArrowDown}");
  expect(select).toHaveBeenLastCalledWith("c");
});
