import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend } from "../api";
import SpendingSection from "./SpendingSection";
import { fakeDesktop } from "../fakeDesktop";

let backend: Record<string, ReturnType<typeof vi.fn>>;
beforeEach(() => {
  backend = {
    SpendingLimits: vi.fn().mockResolvedValue({ claude: 90, codex: 0 }),
    SetSpendingLimits: vi.fn().mockResolvedValue(undefined),
  };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});

test("shows each agent's stop and saves a change at once", async () => {
  render(<SpendingSection />);
  const claude = await screen.findByLabelText("Claude Code: stop at");
  await vi.waitFor(() => expect(claude).toHaveValue("90"));
  expect(screen.getByLabelText("Codex: stop at")).toHaveValue("0");
  expect(
    screen.getByText(/What you start yourself is never held/),
  ).toBeVisible();
  await userEvent.selectOptions(
    screen.getByLabelText("Codex: stop at"),
    "75% of a limit",
  );
  expect(backend.SetSpendingLimits).toHaveBeenCalledWith({
    claude: 90,
    codex: 75,
  });
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Codex stops at 75%.",
  );
});

test("says why a change was not saved", async () => {
  backend.SetSpendingLimits.mockRejectedValue(new Error("disk full"));
  render(<SpendingSection />);
  const claude = await screen.findByLabelText("Claude Code: stop at");
  await vi.waitFor(() => expect(claude).toHaveValue("90"));
  await userEvent.selectOptions(claude, "Off");
  expect(await screen.findByRole("alert")).toHaveTextContent("disk full");
  expect(claude).toHaveValue("90");
});
