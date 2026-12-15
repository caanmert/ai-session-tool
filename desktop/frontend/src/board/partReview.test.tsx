import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend, ChatState, ReviewFinding } from "../api";
import RunSummary from "./RunSummary";
import { partReview, reviewable } from "./partReview";
import { fakeDesktop } from "../fakeDesktop";

const part = (id: string, title: string, at = "2026-12-06T10:00:00Z") =>
  ({
    id,
    title,
    tool: id === "c" ? "claude" : "codex",
    project: `/data/copies/${id}/shop`,
    status: "idle",
    error: "",
    messages: [{ id: `${id}-1`, role: "user", kind: "text", text: "Do", at }],
    approvals: [],
    copy: {
      project: "/work/shop",
      base: "abc",
      branch: `ais/${id}`,
      worktree: `/data/copies/${id}/shop`,
      run: "checkout-retries",
    },
  }) as unknown as ChatState;
const finding = (priority: string, sent = false): ReviewFinding => ({
  id: priority + sent,
  priority,
  file: "src/a.ts",
  line: 1,
  title: "Check it",
  body: "Because.",
  sent,
});
const review = (
  id: string,
  source: string,
  findings: ReviewFinding[] | undefined,
  at = "2026-12-06T10:05:00Z",
  status = "idle",
) =>
  ({
    id,
    title: "Review with claude",
    tool: "claude",
    status,
    error: "",
    messages: [{ id: `${id}-1`, role: "user", kind: "text", text: "R", at }],
    approvals: [],
    review: {
      sourceId: source,
      snapshot: { root: "", base: "abc", hash: "h", diff: "", files: [] },
      summary: findings ? "Looked" : "",
      findings: findings || [],
      complete: !!findings,
    },
  }) as unknown as ChatState;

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
    ProjectCommands: vi.fn(async () => []),
    PrepareReview: vi.fn(async (id: string) => ({ id: `draft-${id}` })),
    StartReview: vi.fn(async (id: string) =>
      id === "draft-c"
        ? Promise.reject(new Error("the original agent is still running"))
        : { id: `review-${id}` },
    ),
    BringBackCopy: vi.fn().mockResolvedValue(["src/a.ts"]),
  };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});

test("words a part's latest review and whether it still holds", () => {
  const a = part("a", "A");
  expect(partReview(a, [])).toBeUndefined();
  expect(reviewable(partReview(a, []))).toBe(true);
  const clean = partReview(a, [review("r1", "a", [])]);
  expect(clean?.words).toBe("Review: no findings");
  expect(reviewable(clean)).toBe(false);
  const found = partReview(a, [
    review("r0", "a", [], "2026-12-06T10:01:00Z"),
    review("r1", "a", [finding("P1"), finding("P2"), finding("P1", true)]),
  ]);
  expect(found?.chat.id).toBe("r1");
  expect(found?.words).toBe("Review: 3 findings (1 P1)");
  expect(found?.blocking).toBe(true);
  expect(
    partReview(a, [review("r1", "a", undefined, undefined, "running")])?.words,
  ).toBe("Reviewing…");
  const failed = partReview(a, [review("r1", "a", undefined)]);
  expect(failed?.words).toBe("Review failed");
  expect(reviewable(failed)).toBe(true);
  // A turn after the review makes it out of date: no longer blocking, and
  // the part can be reviewed again.
  const later = part("a", "A", "2026-12-06T10:30:00Z");
  const stale = partReview(later, [review("r1", "a", [finding("P1")])]);
  expect(stale?.words).toBe("Review: 1 finding (1 P1), before the last turn");
  expect(stale?.blocking).toBe(false);
  expect(reviewable(stale)).toBe(true);
  expect(partReview(a, [review("r1", "b", [])])).toBeUndefined();
});

test("reviews finished parts on confirmation and shows each verdict", async () => {
  const onOpen = vi.fn();
  render(
    <RunSummary
      run="checkout-retries"
      onOpen={onOpen}
      chats={[part("a", "Retry helper"), part("b", "Docs"), part("c", "Log")]}
      reviews={[review("r-b", "b", [finding("P1")])]}
    />,
  );
  // b was reviewed with a P1 finding, so it is neither reviewed again nor
  // brought back.
  const button = await screen.findByRole("button", {
    name: "Review 2 parts with the other agent…",
  });
  expect(
    screen.getByRole("button", {
      name: "Bring back 2 parts without overlaps…",
    }),
  ).toBeVisible();
  const rows = screen.getAllByRole("listitem");
  expect(within(rows[1]).getByText(/Review: 1 finding \(1 P1\)/)).toBeVisible();
  await userEvent.click(
    within(rows[1]).getByRole("button", { name: "Open review" }),
  );
  expect(onOpen).toHaveBeenCalledWith("r-b");
  // Nothing is sent before the confirmation.
  await userEvent.click(button);
  expect(backend.PrepareReview).not.toHaveBeenCalled();
  const dialog = screen.getByRole("dialog", { name: "Review 2 parts?" });
  expect(within(dialog).getByText("reviewed by Claude Code")).toBeVisible();
  expect(within(dialog).getByText("reviewed by Codex")).toBeVisible();
  await userEvent.click(
    within(dialog).getByRole("button", { name: "Send 2 parts for review" }),
  );
  await waitFor(() => expect(backend.StartReview).toHaveBeenCalledTimes(2));
  expect(backend.PrepareReview.mock.calls).toEqual([["a"], ["c"]]);
  expect(backend.StartReview).toHaveBeenCalledWith("draft-a");
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Started 1 review. Log: the original agent is still running",
  );
});
