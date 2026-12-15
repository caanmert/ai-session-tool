import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend, WorkCopyInfo } from "../api";
import WorkCopiesSection, { size } from "./WorkCopiesSection";
import { fakeDesktop } from "../fakeDesktop";

const copy = (patch: Partial<WorkCopyInfo>): WorkCopyInfo => ({
  chatId: "c1",
  title: "Retry checkout",
  tool: "codex",
  project: "/work/checkout",
  branch: "ais/1a2b",
  worktree: "/data/copies/1a2b/checkout",
  open: true,
  busy: false,
  size: 1_400_000,
  changedAt: new Date().toISOString(),
  files: 0,
  unbrought: false,
  ...patch,
});
let list: WorkCopyInfo[];
let backend: {
  WorkCopies: ReturnType<typeof vi.fn>;
  RemoveCopy: ReturnType<typeof vi.fn>;
};
beforeEach(() => {
  list = [
    copy({ chatId: "safe", title: "Retry checkout", files: 2 }),
    copy({
      chatId: "unsaved",
      title: "Log retries",
      branch: "ais/3c4d",
      files: 3,
      unbrought: true,
      run: "checkout-retries",
      size: 2_000_000_000,
    }),
    copy({ chatId: "busy", title: "Document it", busy: true }),
  ];
  backend = {
    WorkCopies: vi.fn(async () => list),
    RemoveCopy: vi.fn(async (id: string) => {
      list = list.filter((item) => item.chatId !== id);
    }),
  };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});

test("lists each copy with its size and whether removing it loses changes", async () => {
  render(<WorkCopiesSection />);
  const items = await screen.findAllByRole("listitem");
  expect(screen.getByText("3 copies · 2.0 GB")).toBeVisible();
  expect(items[0]).toHaveTextContent("Brought back");
  expect(items[1]).toHaveTextContent("3 files not brought back");
  expect(items[1]).toHaveTextContent("checkout-retries");
  expect(items[2]).toHaveTextContent("Agent is working");
  // A working agent's copy can't be removed.
  expect(
    within(items[2]).getByRole("button", { name: "Remove" }),
  ).toBeDisabled();
});

test("removing a copy with changes says they will be lost", async () => {
  render(<WorkCopiesSection />);
  const items = await screen.findAllByRole("listitem");
  await userEvent.click(
    within(items[1]).getByRole("button", { name: "Remove" }),
  );
  const dialog = screen.getByRole("dialog", {
    name: "Remove this copy and lose its changes?",
  });
  expect(dialog).toHaveTextContent(
    "3 changed files in ais/3c4d were never brought back",
  );
  await userEvent.click(within(dialog).getByRole("button", { name: "Keep" }));
  expect(backend.RemoveCopy).not.toHaveBeenCalled();
  await userEvent.click(
    within(items[1]).getByRole("button", { name: "Remove" }),
  );
  await userEvent.click(
    screen.getByRole("button", { name: "Remove and lose changes" }),
  );
  expect(backend.RemoveCopy).toHaveBeenCalledWith("unsaved", true);
  expect(await screen.findByText("2 copies · 2.8 MB")).toBeVisible();
});

test("removes only the copies with nothing to lose, after listing them", async () => {
  render(<WorkCopiesSection />);
  await userEvent.click(
    await screen.findByRole("button", {
      name: "Remove copies with nothing to lose (1)",
    }),
  );
  const dialog = screen.getByRole("dialog", { name: "Remove this copy?" });
  await userEvent.click(
    within(dialog).getByRole("button", { name: "Remove copy" }),
  );
  expect(backend.RemoveCopy).toHaveBeenCalledTimes(1);
  expect(backend.RemoveCopy).toHaveBeenCalledWith("safe", false);
});

test("sizes read in plain units", () => {
  expect(size(512)).toBe("512 bytes");
  expect(size(1_400_000)).toBe("1.4 MB");
  expect(size(25_000_000_000)).toBe("25 GB");
});
