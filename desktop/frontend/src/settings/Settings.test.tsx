import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend } from "../api";
import Settings from "./Settings";
import { fakeDesktop } from "../fakeDesktop";

beforeEach(() => {
  window.go = fakeDesktop({
    main: {
      App: {
        SavedPrompts: vi.fn().mockResolvedValue([]),
        Schedules: vi.fn().mockResolvedValue([]),
        AgentSkills: vi.fn().mockResolvedValue([]),
        WorkCopies: vi.fn().mockResolvedValue([]),
        SpendingLimits: vi.fn().mockResolvedValue({ claude: 0, codex: 0 }),
        UsageWarmup: vi.fn().mockResolvedValue({
          claude: { enabled: false, start: "09:00", days: "weekdays" },
          codex: { enabled: false, start: "09:00", days: "weekdays" },
        }),
      } as unknown as Backend,
    },
  });
});

const props = {
  appearance: {
    choice: "system",
    onChange: vi.fn(),
  } as never,
  tools: [],
  health: [],
  checking: false,
  onCheck: vi.fn(),
};

test("shows one page at a time, chosen from the side", async () => {
  const view = render(<Settings {...props} />);
  const nav = screen.getByRole("navigation", { name: "Settings sections" });
  expect(
    within(nav)
      .getAllByRole("button")
      .map((a) => a.textContent),
  ).toEqual([
    "General",
    "Agents",
    "Without asking",
    "Skills",
    "Saved prompts",
    "Scheduled tasks",
    "Leftover usage",
    "Work copies",
    "Machines",
    "Keyboard shortcuts",
  ]);
  // General: look, notifications and your data.
  expect(within(nav).getByRole("button", { name: "General" })).toHaveAttribute(
    "aria-current",
    "page",
  );
  expect(screen.getByRole("heading", { name: "Look" })).toBeVisible();
  expect(screen.getByRole("heading", { name: "Your data" })).toBeVisible();
  expect(screen.queryByRole("heading", { name: "Agents" })).toBeNull();
  await userEvent.click(within(nav).getByRole("button", { name: "Agents" }));
  expect(screen.getByRole("heading", { name: "Agents" })).toBeVisible();
  expect(
    screen.getByRole("heading", { name: "Spending limits" }),
  ).toBeVisible();
  expect(screen.queryByRole("heading", { name: "Look" })).toBeNull();
  // Opened from ⌘K on a section: its page shows, marked in the side menu.
  view.rerender(
    <Settings {...props} focusSection={{ id: "shortcuts", at: 1 }} />,
  );
  expect(
    screen.getByRole("heading", { name: "Keyboard shortcuts" }),
  ).toBeVisible();
  expect(
    within(nav).getByRole("button", { name: "Keyboard shortcuts" }),
  ).toHaveAttribute("aria-current", "page");
});
