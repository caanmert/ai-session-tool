import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend, ChatState } from "../api";
import RunSummary, { overlaps } from "./RunSummary";
import { fakeDesktop } from "../fakeDesktop";

const part = (id: string, title: string, patch: Partial<ChatState> = {}) =>
  ({
    id,
    title,
    tool: "codex",
    project: `/data/copies/${id}/shop`,
    status: "idle",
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
    ...patch,
  }) as ChatState;
const files: Record<string, string[]> = {
  a: ["src/retry.ts"],
  b: ["src/checkout.ts", "src/log.ts"],
  c: ["src/checkout.ts"],
  d: [],
};
let backend: Record<string, ReturnType<typeof vi.fn>>;
beforeEach(() => {
  backend = {
    CopyChanges: vi.fn(async (id: string) => ({
      root: "",
      base: "abc",
      hash: "",
      diff: "",
      warnings: [],
      files: files[id].map((path) => ({ path })),
    })),
    BringBackCopy: vi.fn(async (id: string) => files[id]),
  };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});

test("finds the files that more than one part changed", () => {
  expect(overlaps(files)).toEqual({
    b: [{ file: "src/checkout.ts", with: ["c"] }],
    c: [{ file: "src/checkout.ts", with: ["b"] }],
  });
});

test("flags overlaps and brings back only the parts without them", async () => {
  const open = vi.fn();
  render(
    <RunSummary
      run="checkout-retries"
      onOpen={open}
      chats={[
        part("a", "Retry helper"),
        part("b", "Use it in checkout"),
        part("c", "Log retries"),
        part("d", "Docs"),
        part("e", "Tests", { status: "running" }),
      ]}
    />,
  );
  const items = await screen.findAllByRole("listitem");
  await waitFor(() => expect(items[0]).toHaveTextContent("1 changed file"));
  expect(items[1]).toHaveTextContent(
    "Shares src/checkout.ts with Log retries.",
  );
  expect(items[2]).toHaveTextContent(
    "Shares src/checkout.ts with Use it in checkout.",
  );
  expect(items[3]).toHaveTextContent("No changes");
  expect(items[4]).toHaveTextContent("Still working");
  expect(screen.getByText("5 parts · 1 running")).toBeVisible();
  // Running parts aren't read.
  expect(backend.CopyChanges).not.toHaveBeenCalledWith("e");
  await userEvent.click(
    within(items[0]).getByRole("button", { name: /Retry helper/ }),
  );
  expect(open).toHaveBeenCalledWith("a");

  // Only the part with changes and no overlap comes back.
  await userEvent.click(
    screen.getByRole("button", { name: "Bring back 1 part without overlaps…" }),
  );
  const dialog = screen.getByRole("dialog", { name: "Bring back 1 part?" });
  expect(dialog).toHaveTextContent("Retry helper");
  await userEvent.click(
    within(dialog).getByRole("button", { name: "Bring back 1 part" }),
  );
  expect(backend.BringBackCopy).toHaveBeenCalledTimes(1);
  expect(backend.BringBackCopy).toHaveBeenCalledWith("a");
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Brought back 1 part as uncommitted changes.",
  );
});

test("says why a part could not come back", async () => {
  backend.BringBackCopy = vi
    .fn()
    .mockRejectedValue(
      new Error("you have your own uncommitted changes in src/retry.ts"),
    );
  render(
    <RunSummary
      run="checkout-retries"
      onOpen={vi.fn()}
      chats={[part("a", "Retry helper")]}
    />,
  );
  await userEvent.click(
    await screen.findByRole("button", {
      name: "Bring back 1 part without overlaps…",
    }),
  );
  await userEvent.click(
    screen.getByRole("button", { name: "Bring back 1 part" }),
  );
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Retry helper: you have your own uncommitted changes in src/retry.ts",
  );
});

test("a part already brought back is not offered again", async () => {
  render(
    <RunSummary
      run="checkout-retries"
      onOpen={vi.fn()}
      chats={[
        part("a", "Retry helper", {
          copy: { ...part("a", "x").copy!, brought: "f1" },
        }),
      ]}
    />,
  );
  expect(
    await screen.findByText("1 changed file · brought back"),
  ).toBeVisible();
  expect(
    screen.getByRole("button", { name: "Nothing to bring back yet" }),
  ).toBeDisabled();
});
