import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";
import type { ChangedFile, ChatMessage } from "../api";
import MessageList from "../chat/MessageList";
import { ChangedFilesContext, changedFiles } from "./fileChips";
import { SafeMarkdown } from "./SafeMarkdown";

const files: ChangedFile[] = [
  { path: "src/checkout.ts", status: "M", added: 7, removed: 1 },
  { path: "src/retry.ts", status: "A", added: 24, removed: 0 },
  { path: "assets/logo.png", status: "M", added: 0, removed: 0, binary: true },
];

test("matches changed paths as agents write them, without guessing", () => {
  const { find } = changedFiles(files, () => {});
  for (const text of [
    "src/checkout.ts",
    "./src/checkout.ts",
    "src/checkout.ts:14",
    "src/checkout.ts:14:3",
    "/Users/me/work/checkout/src/checkout.ts",
  ])
    expect(find(text)?.path, text).toBe("src/checkout.ts");
  for (const text of [
    "checkout.ts",
    "src/checkout",
    "lib/src/checkout.ts",
    "/other/xsrc/checkout.ts",
    "npm test src/checkout.ts",
    "",
  ])
    expect(find(text), text).toBeUndefined();
});

test("inline code naming a changed file becomes a chip that opens its diff", async () => {
  const open = vi.fn();
  render(
    <ChangedFilesContext.Provider value={changedFiles(files, open)}>
      <SafeMarkdown
        text={[
          "Changed `src/checkout.ts:14` and added `./src/retry.ts`.",
          "Also `assets/logo.png` and `README.md`.",
          "",
          "```",
          "src/checkout.ts",
          "```",
        ].join("\n")}
      />
    </ChangedFilesContext.Provider>,
  );
  const chip = screen.getByRole("button", {
    name: "src/checkout.ts:14: modified, 7 added, 1 removed. Show changes",
  });
  expect(chip).toHaveTextContent("Msrc/checkout.ts:14+7−1");
  await userEvent.click(chip);
  expect(open).toHaveBeenCalledWith("src/checkout.ts");
  expect(
    screen.getByRole("button", {
      name: /^\.\/src\/retry\.ts: added, 24 added/,
    }),
  ).toHaveTextContent("A./src/retry.ts+24");
  expect(
    screen.getByRole("button", { name: /assets\/logo\.png: modified, binary/ }),
  ).toBeVisible();
  // Unchanged files and code blocks stay plain code.
  expect(screen.getByText("README.md").tagName).toBe("CODE");
  expect(screen.getAllByRole("button", { name: /Show changes/ })).toHaveLength(
    3,
  );
});

test("only agent replies get chips", () => {
  const messages: ChatMessage[] = [
    { id: "u", role: "user", kind: "text", text: "Look at `src/retry.ts`" },
    { id: "a", role: "assistant", kind: "text", text: "Added `src/retry.ts`." },
  ];
  render(
    <ChangedFilesContext.Provider value={changedFiles(files, () => {})}>
      <MessageList tool="codex" messages={messages} />
    </ChangedFilesContext.Provider>,
  );
  expect(screen.getAllByRole("button", { name: /Show changes/ })).toHaveLength(
    1,
  );
  expect(
    screen.getByText("src/retry.ts", { selector: "p > code" }),
  ).toBeVisible();
});

test("without changes, inline code renders as before", () => {
  render(<SafeMarkdown text="See `src/checkout.ts`." />);
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.getByText("src/checkout.ts").tagName).toBe("CODE");
});
