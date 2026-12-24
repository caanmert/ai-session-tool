import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend, UsageWarmup } from "../api";
import WarmupSection, { shiftClock, warmupLastText } from "./WarmupSection";
import { fakeDesktop } from "../fakeDesktop";

let backend: Record<string, ReturnType<typeof vi.fn>>;
let settings: UsageWarmup;
beforeEach(() => {
  settings = {
    claude: { enabled: false, start: "09:00", days: "weekdays" },
    codex: {
      enabled: true,
      start: "08:00",
      days: "daily",
      next: new Date(Date.now() + 3_600_000).toISOString(),
      lastAt: new Date(Date.now() - 86_400_000).toISOString(),
      lastResult: "skipped",
      lastNote: "A 5-hour window was already running; it resets at 08:00.",
    },
  };
  backend = {
    UsageWarmup: vi.fn(async () => structuredClone(settings)),
    SaveUsageWarmup: vi.fn(async (tool: "claude" | "codex", change) => {
      settings[tool] = { ...settings[tool], ...change };
      return settings[tool];
    }),
    SendUsageWarmup: vi.fn(async () => settings.claude),
  };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});

test("works out when the message goes and when the window resets", () => {
  expect(shiftClock("09:00", -150)).toBe("06:30");
  expect(shiftClock("01:00", -150)).toBe("22:30");
  expect(shiftClock("23:00", 150)).toBe("01:30");
  expect(shiftClock("bad", 10)).toBe("");
});

test("says what came of the last time", () => {
  const at = new Date().toISOString();
  expect(warmupLastText({ enabled: true, start: "09:00", days: "daily" })).toBe(
    "",
  );
  expect(
    warmupLastText({
      enabled: true,
      start: "09:00",
      days: "daily",
      lastAt: at,
      lastResult: "held",
      lastNote: "Held: Codex: Weekly is 92% used.",
    }),
  ).toBe("Held just now: Codex: Weekly is 92% used.");
  expect(
    warmupLastText({
      enabled: true,
      start: "09:00",
      days: "daily",
      lastAt: at,
      lastResult: "failed",
      lastNote: "Not sent: Codex is not signed in",
    }),
  ).toBe("Failed just now: Codex is not signed in");
});

test("shows each agent's setting, next message and last result", async () => {
  render(<WarmupSection />);
  const codex = await screen.findByRole("switch", {
    name: "Start a Codex usage window before work",
  });
  expect(codex).toBeChecked();
  expect(
    screen.getByRole("switch", {
      name: "Start a Claude Code usage window before work",
    }),
  ).not.toBeChecked();
  expect(screen.getByLabelText("Codex: I usually start at")).toHaveValue(
    "08:00",
  );
  expect(screen.getByLabelText("Claude Code: days")).toHaveValue("weekdays");
  expect(
    screen.getByText("Sends at 06:30; the window resets at 11:30."),
  ).toBeVisible();
  expect(
    screen.getByText("Sends at 05:30; the window resets at 10:30."),
  ).toBeVisible();
  expect(screen.getByText(/^Next: /)).toBeVisible();
  expect(
    screen.getByText(/A 5-hour window was already running/),
  ).toHaveTextContent(/^Skipped yesterday/);
  expect(screen.getByText(/It opens no conversation/)).toBeVisible();
});

test("asks before turning an agent on, and turns it off at once", async () => {
  render(<WarmupSection />);
  const claude = await screen.findByRole("switch", {
    name: "Start a Claude Code usage window before work",
  });
  await userEvent.click(claude);
  const dialog = await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent(
    "Weekdays at 06:30, if no 5-hour window is running then, ais will send Claude Code one short message on its own. The window it starts resets at 11:30.",
  );
  expect(backend.SaveUsageWarmup).not.toHaveBeenCalled();
  await userEvent.click(
    within(dialog).getByRole("button", { name: "Turn on" }),
  );
  expect(backend.SaveUsageWarmup).toHaveBeenCalledWith(
    "claude",
    expect.objectContaining({
      enabled: true,
      start: "09:00",
      days: "weekdays",
    }),
  );
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Claude Code: sends weekdays at 06:30.",
  );
  expect(claude).toBeChecked();

  await userEvent.click(
    screen.getByRole("switch", {
      name: "Start a Codex usage window before work",
    }),
  );
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(backend.SaveUsageWarmup).toHaveBeenLastCalledWith(
    "codex",
    expect.objectContaining({ enabled: false }),
  );
});

test("saves a new start time and days", async () => {
  render(<WarmupSection />);
  const start = await screen.findByLabelText("Codex: I usually start at");
  fireEvent.change(start, { target: { value: "10:15" } });
  await vi.waitFor(() =>
    expect(backend.SaveUsageWarmup).toHaveBeenCalledWith(
      "codex",
      expect.objectContaining({ start: "10:15", enabled: true }),
    ),
  );
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Codex: sends every day at 07:45.",
  );
  await userEvent.selectOptions(
    screen.getByLabelText("Claude Code: days"),
    "Mondays",
  );
  expect(backend.SaveUsageWarmup).toHaveBeenLastCalledWith(
    "claude",
    expect.objectContaining({ days: "mon" }),
  );
});

test("sends a message now and says why one failed", async () => {
  render(<WarmupSection />);
  await userEvent.click(
    await screen.findByRole("button", {
      name: "Send Claude Code a message now",
    }),
  );
  expect(backend.SendUsageWarmup).toHaveBeenCalledWith("claude");
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Claude Code: sent. A 5-hour window is running.",
  );
  backend.SendUsageWarmup.mockRejectedValue(
    new Error("Codex is not installed"),
  );
  await userEvent.click(
    screen.getByRole("button", { name: "Send Codex a message now" }),
  );
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Codex: Codex is not installed",
  );
});

test("says why the setting could not be read", async () => {
  backend.UsageWarmup.mockRejectedValue(new Error("disk full"));
  render(<WarmupSection />);
  expect(await screen.findByRole("alert")).toHaveTextContent("disk full");
});
