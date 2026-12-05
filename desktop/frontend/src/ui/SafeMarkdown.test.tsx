import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";
import { SafeMarkdown } from "./SafeMarkdown";

test("renders tables, task lists and strikethrough", () => {
  render(
    <SafeMarkdown
      text={[
        "| File | Change |",
        "| --- | --- |",
        "| app.ts | retry |",
        "",
        "- [x] Add retries",
        "- [ ] Update docs",
        "",
        "~~old plan~~",
      ].join("\n")}
    />,
  );
  const table = screen.getByRole("table");
  expect(
    within(table).getByRole("columnheader", { name: "File" }),
  ).toBeVisible();
  expect(within(table).getByRole("cell", { name: "retry" })).toBeVisible();
  // Task boxes show state; they are not checkboxes the reader can toggle.
  expect(screen.getByRole("img", { name: "Done" })).toBeVisible();
  expect(screen.getByRole("img", { name: "Not done" })).toBeVisible();
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  expect(screen.getByText("old plan").tagName).toBe("DEL");
});

test("highlights named languages and copies the code as written", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  });
  const { container } = render(
    <SafeMarkdown
      text={
        '```ts\nconst retries = 3;\nreturn "ok";\n```\n\n```\nplain <b>text</b>\n```'
      }
    />,
  );
  expect(screen.getByText("ts")).toBeVisible();
  expect(container.querySelector(".hljs-keyword")).toHaveTextContent("const");
  expect(container.querySelector(".hljs-string")).toHaveTextContent('"ok"');
  // A block without a language is left alone and never becomes markup.
  expect(screen.getByText("text")).toBeVisible();
  expect(container.querySelector("b")).toBeNull();
  const [copy] = screen.getAllByRole("button", { name: "Copy code" });
  await userEvent.click(copy);
  expect(writeText).toHaveBeenCalledWith('const retries = 3;\nreturn "ok";');
  expect(await within(copy).findByText("Copied")).toBeVisible();
});

test("keeps provider output inert: no links, images, scripts or raw HTML", () => {
  const { container } = render(
    <SafeMarkdown
      text={
        '[docs](https://example.com) https://example.org ![x](https://example.com/a.png)\n\n<script>alert(1)</script><img src="x" onerror="alert(1)">'
      }
    />,
  );
  expect(container.querySelector("a, img, script")).toBeNull();
  expect(screen.getByText("docs")).toHaveClass("transcript-link");
  expect(screen.getByText("[Image omitted]")).toBeVisible();
});

test("turns GitHub alerts into labelled callouts", () => {
  render(
    <SafeMarkdown
      text={[
        "> [!WARNING]",
        "> Declined cards are still retried.",
        "",
        "> [!note]",
        "> Lower case works too.",
        "",
        "> [!TIP] The marker needs a line of its own, as on GitHub.",
        "",
        "> A plain quote stays a quote.",
      ].join("\n")}
    />,
  );
  const [warning, note] = screen.getAllByRole("note");
  expect(warning).toHaveClass("callout-warning");
  expect(within(warning).getByText("Warning")).toBeVisible();
  expect(warning).toHaveTextContent("Declined cards are still retried.");
  expect(warning).not.toHaveTextContent("[!WARNING]");
  expect(note).toHaveClass("callout-note");
  expect(note).toHaveTextContent("Lower case works too.");
  expect(screen.getAllByRole("note")).toHaveLength(2);
  for (const quote of [
    "A plain quote stays a quote.",
    "[!TIP] The marker needs a line of its own, as on GitHub.",
  ])
    expect(screen.getByText(quote).closest("blockquote")).not.toBeNull();
});

test("turns paragraphs that open with a bold Note or Warning into callouts", () => {
  render(
    <SafeMarkdown
      text={[
        "**Note:** The key is kept for a day.",
        "",
        "**Warning**: run the migration first.",
        "",
        "Some **note:** in the middle stays a paragraph.",
        "",
        "**Note:**",
        "",
        "- **Warning:** inside a list stays as written.",
      ].join("\n")}
    />,
  );
  const notes = screen.getAllByRole("note");
  expect(notes).toHaveLength(2);
  expect(notes[0]).toHaveClass("callout-note");
  const body = (note: HTMLElement) => note.querySelector(".callout-body");
  // The bold word becomes the label, so it is not repeated in the body.
  expect(within(notes[0]).getByText("Note")).toBeVisible();
  expect(body(notes[0])).toHaveTextContent(/^The key is kept for a day\.$/);
  expect(notes[1]).toHaveClass("callout-warning");
  expect(body(notes[1])).toHaveTextContent(/^run the migration first\.$/);
  // A bold word alone, mid-sentence or in a list is left as the agent wrote it.
  expect(screen.getByText("note:").tagName).toBe("STRONG");
  expect(screen.getByText("Note:").tagName).toBe("STRONG");
  expect(screen.getByText("Warning:").closest("li")).not.toBeNull();
});

test("callouts stay inert like the rest of the text", () => {
  const { container } = render(
    <SafeMarkdown
      text={
        "> [!CAUTION]\n> See [the docs](https://example.com) ![x](https://example.com/x.png) <b>bold</b>"
      }
    />,
  );
  const caution = screen.getByRole("note");
  expect(caution).toHaveClass("callout-caution");
  expect(container.querySelector("a, img, b")).toBeNull();
});
