import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ChatWorkspace from "./ChatWorkspace";
import type { Backend, ChatState, ReviewDraft } from "./api";
import { fakeDesktop } from "./fakeDesktop";
import { LOCAL, showMachine } from "./machine";

const initial: ChatState = {
  id: "chat",
  tool: "codex",
  project: "/project",
  sessionId: "native",
  sourceKey: "",
  title: "Fix checkout",
  status: "idle",
  error: "",
  messages: [],
  approvals: [],
  updatedAt: "2026-10-04T10:00:00Z",
  shortened: false,
  version: 1,
};
const draft: ReviewDraft = {
  id: "draft",
  sourceId: "chat",
  tool: "claude",
  created: initial.updatedAt,
  snapshot: {
    root: "/project",
    base: "abcdef123456",
    hash: "abcdef0123456789",
    diff: "",
    warnings: [],
    files: [{ path: "app.txt", patch: "@@ -1 +1 @@\n-before\n+after\n" }],
  },
};
let state: ChatState;
let backend: Backend;
const handlers = {
  onOpen: vi.fn(),
  onSelect: vi.fn(),
  onClose: vi.fn(),
  onState: vi.fn(),
};
beforeEach(() => {
  vi.restoreAllMocks();
  vi.clearAllMocks();
  window.localStorage.clear();
  state = structuredClone(initial);
  backend = {
    ChatModels: vi
      .fn()
      .mockResolvedValue({ models: [], defaultModel: "", defaultEffort: "" }),
    SetChatSettings: vi.fn().mockResolvedValue(undefined),
    ReadChat: vi.fn(async (_id: string, version: number) => ({
      version: state.version,
      state: version === state.version ? null : structuredClone(state),
    })),
    SendChat: vi.fn().mockResolvedValue(undefined),
    StopChat: vi.fn().mockResolvedValue(undefined),
    CloseChat: vi.fn().mockResolvedValue(undefined),
    AnswerChat: vi.fn().mockResolvedValue(undefined),
    PrepareReview: vi.fn().mockResolvedValue(draft),
    PickFiles: vi.fn().mockResolvedValue([]),
    SendChatWithImages: vi.fn().mockResolvedValue(undefined),
    ChatModes: vi.fn().mockResolvedValue([]),
    SetChatMode: vi.fn().mockResolvedValue(undefined),
    AnswerChatOption: vi.fn().mockResolvedValue(undefined),
    ProjectFiles: vi.fn().mockResolvedValue([]),
    RevealProject: vi.fn().mockResolvedValue(undefined),
    ChatChanges: vi.fn().mockResolvedValue({
      available: true,
      files: [
        { path: "app.txt", status: "M", added: 1, removed: 1 },
        { path: "notes.md", status: "?", added: 4, removed: 0 },
      ],
      added: 5,
      removed: 1,
    }),
    ChatDiff: vi.fn().mockResolvedValue(draft.snapshot),
    StartReview: vi
      .fn()
      .mockResolvedValue({ ...initial, id: "review", tool: "claude" }),
    SendReviewFindings: vi.fn().mockResolvedValue("chat"),
  } as unknown as Backend;
  window.go = fakeDesktop({ main: { App: backend } });
});
function show() {
  return render(
    <ChatWorkspace chat={initial} active reviewerAvailable {...handlers} />,
  );
}
describe("graphical conversations", () => {
  it("says when another Codex program has the conversation open", async () => {
    const holder = vi
      .fn()
      .mockResolvedValueOnce("the Codex app")
      .mockResolvedValue("");
    (backend as unknown as Record<string, unknown>).CodexHolder = holder;
    show();
    const note = await screen.findByText(/^Open in the Codex app\./);
    expect(note).toHaveTextContent(
      "sending here fails until you close it there",
    );
    expect(holder).toHaveBeenCalledWith("chat");
    await userEvent.click(screen.getByRole("button", { name: "Check again" }));
    await waitFor(() =>
      expect(screen.queryByText(/^Open in the Codex app/)).toBeNull(),
    );
  });
  it("lists changed files beside the conversation and opens the diff on request", async () => {
    show();
    const panel = await screen.findByRole("complementary", {
      name: "Conversation details",
    });
    expect(await within(panel).findByText("2 files")).toBeVisible();
    expect(within(panel).getByText("+5")).toBeVisible();
    expect(backend.ChatDiff).not.toHaveBeenCalled();
    await userEvent.click(
      within(panel).getByRole("button", {
        name: /^(Modified )?app\.txt/,
      }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Uncommitted changes",
    });
    expect(backend.ChatDiff).toHaveBeenCalledWith("chat");
    expect(await within(dialog).findByText(/after/)).toBeVisible();
    expect(within(dialog).getByText(/read-only/)).toBeVisible();
  });
  it("comments on changed lines and drafts them as one message", async () => {
    show();
    const panel = await screen.findByRole("complementary", {
      name: "Conversation details",
    });
    const box = screen.getByRole("textbox", { name: /Message/ });
    await userEvent.type(box, "Also:");
    await userEvent.click(
      await within(panel).findByRole("button", {
        name: /^(Modified )?app\.txt/,
      }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Uncommitted changes",
    });
    await userEvent.click(
      await within(dialog).findByRole("button", { name: "Comment on line 1" }),
    );
    await userEvent.type(
      within(dialog).getByRole("textbox", { name: /Comment on app\.txt:1/ }),
      "Keep the old wording.",
    );
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Add comment" }),
    );
    expect(within(dialog).getByText("Keep the old wording.")).toBeVisible();
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Close changes" }),
    );
    // Listed in the panel, kept for this conversation.
    const comments = await within(panel).findByRole("region", {
      name: "Comments on changes",
    });
    expect(within(comments).getByText("app.txt:1")).toBeVisible();
    expect(window.localStorage.getItem("ais:line-comments:v1:chat")).toContain(
      "Keep the old wording.",
    );
    await userEvent.click(
      within(comments).getByRole("button", { name: "Send to agent" }),
    );
    expect((box as HTMLTextAreaElement).value).toBe(
      "Also:\n\nPlease address these comments on the changes:\n\n1. app.txt:1\n   ```\n   after\n   ```\n   Keep the old wording.",
    );
    expect(backend.SendChat).not.toHaveBeenCalled();
    expect(
      within(panel).queryByRole("region", { name: "Comments on changes" }),
    ).toBeNull();
    expect(window.localStorage.getItem("ais:line-comments:v1:chat")).toBeNull();
  });
  it("shows what changed since one of your messages", async () => {
    state.version = 2;
    state.messages = [
      { id: "u", role: "user", kind: "text", text: "Fix the copy" },
    ];
    state.checkpoints = [
      { id: "p1", messageId: "u", commit: "abc", at: "", kind: "turn" },
    ];
    backend.TurnDiff = vi.fn().mockResolvedValue({
      ...draft.snapshot,
      files: [{ path: "copy.txt", patch: "@@ -1 +1 @@\n-old\n+new copy\n" }],
    });
    show();
    await userEvent.click(
      await screen.findByRole("button", { name: "Changes since this message" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Changes since this message",
    });
    expect(backend.TurnDiff).toHaveBeenCalledWith("chat", "p1");
    expect(await within(dialog).findByText("+new copy")).toBeVisible();
    // Read-only: no commenting here.
    expect(
      within(dialog).queryByRole("button", { name: /Comment on line/ }),
    ).toBeNull();
  });
  it("shows the project folder in Finder on request", async () => {
    show();
    const panel = await screen.findByRole("complementary", {
      name: "Conversation details",
    });
    await userEvent.click(
      within(panel).getByRole("button", { name: "More actions" }),
    );
    await userEvent.click(
      within(panel).getByRole("menuitem", { name: "Show in Finder" }),
    );
    expect(backend.RevealProject).toHaveBeenCalledWith("chat");
  });
  it("on another machine, leaves out what it does not offer yet", async () => {
    showMachine("m-home", "Home", [
      "ReadChat",
      "SendChat",
      "ChatModels",
      "ChatModes",
      "AgentTools",
      "AgentSkills",
      "SavedPrompts",
      "ProjectFiles",
      "HandOffChat",
      "CompactChat",
    ]);
    try {
      show();
      const panel = await screen.findByRole("complementary", {
        name: "Conversation details",
      });
      // No Git: no changes, commits or project commands, and no Finder.
      expect(
        within(panel).getByRole("heading", { name: "Details" }),
      ).toBeVisible();
      expect(within(panel).queryByText("Reading changes…")).toBeNull();
      await userEvent.click(
        within(panel).getByRole("button", { name: "More actions" }),
      );
      expect(
        within(panel).queryByRole("menuitem", { name: "Show in Finder" }),
      ).toBeNull();
      expect(
        within(panel).queryByRole("menuitem", { name: /File an issue/ }),
      ).toBeNull();
      expect(
        screen.queryByRole("button", { name: /Second opinion/ }),
      ).toBeNull();
      await userEvent.click(
        screen.getByRole("button", { name: "Add images or files" }),
      );
      const menu = screen.getByRole("menu", { name: "Add to the message" });
      expect(
        within(menu).queryByRole("menuitem", { name: /Mention files/ }),
      ).toBeNull();
      expect(backend.ChatChanges).not.toHaveBeenCalled();
    } finally {
      showMachine(LOCAL, "This Mac", null);
    }
  });
  it("reuses one of your messages without losing what you have written", async () => {
    state.version = 2;
    state.messages = [
      { id: "u", role: "user", kind: "text", text: "Run the checkout tests" },
    ];
    show();
    const box = screen.getByRole("textbox", { name: /Message/ });
    await userEvent.click(
      await screen.findByRole("button", { name: "Reuse this message" }),
    );
    expect(box).toHaveValue("Run the checkout tests");
    expect(box).toHaveFocus();
    await userEvent.clear(box);
    await userEvent.type(box, "Also lint");
    await userEvent.click(
      screen.getByRole("button", { name: "Reuse this message" }),
    );
    expect(box).toHaveValue("Also lint\n\nRun the checkout tests");
    expect(backend.SendChat).not.toHaveBeenCalled();
  });
  it("queues a message while the agent works and sends it when the turn ends", async () => {
    state.status = "running";
    state.version = 2;
    show();
    await screen.findByRole("button", { name: /Stop response/ });
    const box = screen.getByRole("textbox", { name: /Message/ });
    await userEvent.type(box, "Now add docs{Enter}");
    const queued = screen.getByRole("group", { name: "Queued message" });
    expect(queued).toHaveTextContent("Now add docs");
    expect(queued).toHaveTextContent("Sent when Codex finishes this response.");
    expect(box).toHaveValue("");
    // A second message joins the first.
    await userEvent.type(box, "And a changelog entry{Enter}");
    expect(queued).toHaveTextContent("Now add docs And a changelog entry");
    // A question in between does not send it.
    state.status = "waiting";
    state.version = 3;
    await screen.findByText("Needs your input");
    expect(backend.SendChat).not.toHaveBeenCalled();
    state.status = "idle";
    state.version = 4;
    await waitFor(() =>
      expect(backend.SendChat).toHaveBeenCalledWith(
        "chat",
        "Now add docs\n\nAnd a changelog entry",
      ),
    );
    expect(backend.SendChat).toHaveBeenCalledTimes(1);
    await waitFor(() =>
      expect(
        screen.queryByRole("group", { name: "Queued message" }),
      ).toBeNull(),
    );
  });
  it("holds a queued message when the turn fails, and sends it only on request", async () => {
    state.status = "running";
    state.version = 2;
    show();
    await screen.findByRole("button", { name: /Stop response/ });
    await userEvent.type(
      screen.getByRole("textbox", { name: /Message/ }),
      "Retry it{Enter}",
    );
    state.status = "error";
    state.error = "The agent stopped unexpectedly.";
    state.version = 3;
    const held = await screen.findByRole("group", {
      name: "Message not sent",
    });
    expect(held).toHaveTextContent("the response ended with an error.");
    expect(backend.SendChat).not.toHaveBeenCalled();
    await userEvent.click(
      within(held).getByRole("button", { name: "Send now" }),
    );
    expect(backend.SendChat).toHaveBeenCalledWith("chat", "Retry it");
    await waitFor(() =>
      expect(
        screen.queryByRole("group", { name: "Message not sent" }),
      ).toBeNull(),
    );
  });
  it("never sends a message queued before ais restarted", async () => {
    window.localStorage.setItem(
      "ais:chat-queued:v1:chat",
      JSON.stringify({ text: "Leftover" }),
    );
    show();
    const held = await screen.findByRole("group", {
      name: "Message not sent",
    });
    expect(held).toHaveTextContent("Leftover");
    expect(held).toHaveTextContent(/ais closed before the response ended/);
    await userEvent.click(within(held).getByRole("button", { name: "Edit" }));
    expect(screen.getByRole("textbox", { name: /Message/ })).toHaveValue(
      "Leftover",
    );
    expect(
      screen.queryByRole("group", { name: "Message not sent" }),
    ).toBeNull();
    expect(backend.SendChat).not.toHaveBeenCalled();
  });
  it("puts a saved prompt in the message box with its placeholders filled", async () => {
    backend.AgentSkills = vi
      .fn()
      .mockResolvedValue({ tool: "codex", skills: [] });
    backend.SavedPrompts = vi.fn().mockResolvedValue([
      {
        id: "p1",
        name: "Write tests",
        text: "Write tests on {branch} in {project} for {changed files}.",
      },
    ]);
    backend.ChatChanges = vi.fn().mockResolvedValue({
      available: true,
      branch: "feat/retries",
      files: [
        { path: "app.txt", status: "M", added: 1, removed: 1 },
        { path: "b.ts", status: "A", added: 3, removed: 0 },
      ],
      added: 4,
      removed: 1,
    });
    show();
    const box = screen.getByRole("textbox", { name: /Message/ });
    await waitFor(() => expect(backend.ChatChanges).toHaveBeenCalled());
    await userEvent.type(box, "/tests");
    const list = await screen.findByRole("listbox", {
      name: "Saved prompts and skills",
    });
    await userEvent.click(
      await within(list).findByRole("option", { name: /Write tests/ }),
    );
    expect(box).toHaveValue(
      "Write tests on feat/retries in /project for app.txt, b.ts.",
    );
    expect(backend.SendChat).not.toHaveBeenCalled();
  });
  it("adds a skill from the / list without sending anything", async () => {
    backend.AgentSkills = vi.fn().mockResolvedValue({
      tool: "codex",
      skills: [
        { name: "probe", description: "Say banana", scope: "repo", path: "/s" },
        {
          name: "pdf:pdf",
          description: "Read PDFs",
          scope: "user",
          path: "/p",
        },
      ],
    });
    show();
    const box = screen.getByRole("textbox", { name: /Message/ });
    await userEvent.type(box, "/pro");
    const list = await screen.findByRole("listbox", {
      name: "Saved prompts and skills",
    });
    expect(backend.AgentSkills).toHaveBeenCalledWith(
      "codex",
      "/project",
      false,
    );
    expect(within(list).getAllByRole("option")).toHaveLength(1);
    expect(within(list).getByRole("option")).toHaveTextContent("$probe");
    await userEvent.keyboard("{Enter}");
    // Codex names a skill with $; the backend adds it to the turn.
    expect(box).toHaveValue("$probe ");
    expect(
      screen.queryByRole("listbox", { name: "Saved prompts and skills" }),
    ).toBeNull();
    await userEvent.type(box, "then /zzz");
    expect(
      await screen.findByText("No saved prompt or skill matches “zzz”."),
    ).toBeVisible();
    await userEvent.keyboard("{Escape}");
    expect(
      screen.queryByText("No saved prompt or skill matches “zzz”."),
    ).toBeNull();
    expect(backend.SendChat).not.toHaveBeenCalled();
    // A path is not a skill.
    await userEvent.clear(box);
    await userEvent.type(box, "see src/app");
    expect(
      screen.queryByRole("listbox", { name: "Saved prompts and skills" }),
    ).toBeNull();
  });
  it("chooses Codex's web search from the next message", async () => {
    backend.SetChatWebSearch = vi.fn(async (_id: string, mode: string) => {
      state.webSearch = mode;
      state.version += 1;
    });
    show();
    const globe = await screen.findByRole("button", {
      name: "Web search: Codex's own setting",
    });
    await userEvent.click(globe);
    const menu = screen.getByRole("menu", { name: "Web search" });
    expect(
      within(menu).getByRole("menuitemradio", { name: /Codex's own setting/ }),
    ).toHaveFocus();
    await userEvent.keyboard("{ArrowDown}{ArrowDown}{ArrowDown}");
    expect(
      within(menu).getByRole("menuitemradio", { name: /Live/ }),
    ).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    expect(backend.SetChatWebSearch).toHaveBeenCalledWith("chat", "live");
    expect(
      await screen.findByRole("button", { name: "Web search: Live" }),
    ).toHaveClass("on");
    expect(screen.queryByRole("menu")).toBeNull();
    expect(backend.SendChat).not.toHaveBeenCalled();
  });
  it("Claude Code conversations have no web search setting", async () => {
    state.tool = "claude";
    render(
      <ChatWorkspace
        chat={{ ...initial, tool: "claude" }}
        active
        reviewerAvailable
        {...handlers}
      />,
    );
    await screen.findByRole("textbox", { name: /Message/ });
    expect(screen.queryByRole("button", { name: /Web search/ })).toBeNull();
  });
  it("keeps the toolbar short: a + menu and one model pill", async () => {
    backend.ChatModels = vi.fn().mockResolvedValue({
      models: [
        {
          id: "model-a",
          name: "Model A",
          description: "",
          efforts: ["low", "high"],
        },
      ],
      defaultModel: "model-a",
      defaultEffort: "",
    });
    state.settings = { model: "model-a", effort: "high", configured: true };
    render(
      <ChatWorkspace
        chat={{ ...initial, settings: state.settings }}
        active
        reviewerAvailable
        {...handlers}
      />,
    );
    const pill = await screen.findByRole("button", {
      name: "Model: Model A · High",
    });
    // The + menu holds images and files; arrows move, Escape goes back.
    const add = screen.getByRole("button", { name: "Add images or files" });
    await userEvent.click(add);
    const menu = screen.getByRole("menu", { name: "Add to the message" });
    expect(
      within(menu).getByRole("menuitem", { name: /Attach images/ }),
    ).toHaveFocus();
    await userEvent.keyboard("{ArrowDown}");
    expect(
      within(menu).getByRole("menuitem", { name: /Mention files/ }),
    ).toHaveFocus();
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("menu")).toBeNull();
    expect(add).toHaveFocus();
    // The pill opens the model and reasoning choices.
    await userEvent.click(pill);
    const panel = screen.getByRole("menu", { name: "Model and reasoning" });
    // The current choice is checked and has focus.
    expect(
      within(panel).getByRole("menuitemradio", { name: "Model A" }),
    ).toBeChecked();
    expect(
      within(panel).getByRole("menuitemradio", { name: "Model A" }),
    ).toHaveFocus();
    expect(
      within(panel).getByRole("menuitemradio", { name: "High" }),
    ).toBeChecked();
    expect(
      within(panel)
        .getAllByRole("menuitemradio")
        .map((item) => item.textContent),
    ).toEqual([
      "Agent defaultmodel-a",
      "Model A",
      "Agent default",
      "Low",
      "High",
    ]);
    await userEvent.keyboard("{Escape}");
    expect(pill).toHaveFocus();
    expect(pill).toHaveAttribute("aria-expanded", "false");
  });
  it("restores a turn only after showing which files change", async () => {
    state.version = 2;
    state.messages = [
      { id: "u1", role: "user", kind: "text", text: "Add retries" },
      { id: "a1", role: "assistant", kind: "text", text: "Done." },
    ];
    state.checkpoints = [
      { id: "p1", messageId: "u1", commit: "abc", at: "", kind: "turn" },
    ];
    backend.RestorePlan = vi.fn().mockResolvedValue([
      { path: "src/retry.ts", change: "remove" },
      { path: "src/checkout.ts", change: "restore" },
    ]);
    backend.RestoreCheckpoint = vi.fn().mockResolvedValue([]);
    show();
    await userEvent.click(
      await screen.findByRole("button", {
        name: "Restore files to before this turn",
      }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Restore files to before this turn?",
    });
    expect(backend.RestorePlan).toHaveBeenCalledWith("chat", "p1");
    expect(await within(dialog).findByText("src/retry.ts")).toBeVisible();
    expect(within(dialog).getByText("removed (new since)")).toBeVisible();
    // The safe choice has focus; nothing changed yet.
    expect(
      within(dialog).getByRole("button", { name: "Cancel" }),
    ).toHaveFocus();
    expect(backend.RestoreCheckpoint).not.toHaveBeenCalled();
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Restore 2 files" }),
    );
    expect(backend.RestoreCheckpoint).toHaveBeenCalledWith("chat", "p1");
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: /Restore files/ }),
      ).toBeNull(),
    );
  });
  it("discards one file's changes after a confirmation", async () => {
    backend.DiscardFile = vi.fn().mockResolvedValue(undefined);
    show();
    const panel = await screen.findByRole("complementary", {
      name: "Conversation details",
    });
    await userEvent.click(
      await within(panel).findByRole("button", {
        name: "Discard changes to app.txt",
      }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Discard changes to app.txt?",
    });
    expect(
      within(dialog).getByRole("button", { name: "Keep them" }),
    ).toHaveFocus();
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Discard changes" }),
    );
    expect(backend.DiscardFile).toHaveBeenCalledWith("chat", "app.txt");
    expect(
      await within(panel).findByText("Discarded the changes to app.txt"),
    ).toBeVisible();
  });
  it("continues with the other agent: drafts the summary and sends nothing", async () => {
    const view = render(
      <ChatWorkspace chat={initial} active reviewerAvailable {...handlers} />,
    );
    await userEvent.click(screen.getByRole("button", { name: "Continue" }));
    const handOff = screen.getByRole("menuitem", {
      name: /Continue with Claude Code/,
    });
    // Nothing to hand over before a message.
    expect(handOff).toBeDisabled();
    view.unmount();
    state.version = 2;
    state.messages = [
      { id: "u1", role: "user", kind: "text", text: "Fix checkout" },
      { id: "a1", role: "assistant", kind: "text", text: "Fixed." },
    ];
    const next: ChatState = {
      ...initial,
      id: "next",
      tool: "claude",
      handedFrom: "chat",
      title: "New conversation",
    };
    backend.HandOffChat = vi.fn().mockResolvedValue({
      chat: next,
      prompt: "I'm continuing work…\n\nWhat I asked:\n1. Fix checkout",
    });
    render(
      <ChatWorkspace
        chat={{ ...initial, ...state }}
        active
        reviewerAvailable
        {...handlers}
      />,
    );
    await userEvent.click(
      await screen.findByRole("button", { name: "Continue" }),
    );
    await userEvent.click(
      screen.getByRole("menuitem", { name: /Continue with Claude Code/ }),
    );
    await waitFor(() => expect(handlers.onOpen).toHaveBeenCalledWith(next));
    expect(backend.HandOffChat).toHaveBeenCalledWith("chat");
    expect(window.localStorage.getItem("ais:chat-draft:v1:next")).toBe(
      "I'm continuing work…\n\nWhat I asked:\n1. Fix checkout",
    );
    expect(backend.SendChat).not.toHaveBeenCalled();
  });

  it("offers to compact or continue afresh once the context is 80% full", async () => {
    state.context = { used: 150_000, window: 200_000 };
    const view = render(
      <ChatWorkspace chat={state} active reviewerAvailable {...handlers} />,
    );
    // 75% is not yet worth a notice.
    expect(screen.queryByText(/The context is/)).not.toBeInTheDocument();
    view.unmount();
    state.context = { used: 172_000, window: 200_000 };
    state.version = 2;
    backend.CompactChat = vi.fn().mockResolvedValue(undefined);
    const next: ChatState = {
      ...initial,
      id: "next",
      continuedFrom: "chat",
      title: "New conversation",
    };
    backend.ContinueChat = vi
      .fn()
      .mockResolvedValue({ chat: next, prompt: "Where it stands" });
    render(
      <ChatWorkspace chat={state} active reviewerAvailable {...handlers} />,
    );
    const note = (await screen.findByText(/The context is 86% full\./))
      .parentElement!;
    await userEvent.click(
      within(note).getByRole("button", { name: "Compact" }),
    );
    await waitFor(() =>
      expect(backend.CompactChat).toHaveBeenCalledWith("chat"),
    );
    await userEvent.click(
      within(note).getByRole("button", {
        name: "Continue in a new conversation",
      }),
    );
    await waitFor(() => expect(handlers.onOpen).toHaveBeenCalledWith(next));
    expect(window.localStorage.getItem("ais:chat-draft:v1:next")).toBe(
      "Where it stands",
    );
    expect(backend.SendChat).not.toHaveBeenCalled();
    // Dismissed, it stays away until the context is nearly full.
    await userEvent.click(
      within(note).getByRole("button", { name: "Dismiss" }),
    );
    expect(screen.queryByText(/The context is/)).not.toBeInTheDocument();
  });

  it("hides the context note while the agent works", async () => {
    state.context = { used: 195_000, window: 200_000 };
    state.status = "running";
    render(
      <ChatWorkspace chat={state} active reviewerAvailable {...handlers} />,
    );
    await screen.findByRole("button", { name: /Stop response/ });
    expect(screen.queryByText(/The context is/)).not.toBeInTheDocument();
  });

  it("shows a guided task's steps above its conversation", async () => {
    state.pipeline = {
      id: "pl-1",
      step: "plan",
      task: "Fix checkout",
      planner: "codex",
      builder: "claude",
    };
    backend.PipelineView = vi.fn().mockResolvedValue({
      id: "pl-1",
      task: "Fix checkout",
      project: "/project",
      planner: "codex",
      builder: "claude",
      planChat: "chat",
      plan: "1. Retry",
      step: "planned",
    });
    render(
      <ChatWorkspace chat={state} active reviewerAvailable {...handlers} />,
    );
    const strip = await screen.findByRole("region", { name: "Guided task" });
    expect(
      await within(strip).findByRole("button", {
        name: "Build with Claude Code…",
      }),
    ).toBeVisible();
    expect(within(strip).getByText("Plan · Codex")).toHaveAttribute(
      "aria-current",
      "step",
    );
  });

  it("links a conversation continued afresh both ways", async () => {
    state.continuedFrom = "earlier";
    state.continuedIn = ["later"];
    render(
      <ChatWorkspace chat={state} active reviewerAvailable {...handlers} />,
    );
    await userEvent.click(
      screen.getByRole("button", { name: /Continues an earlier conversation/ }),
    );
    expect(handlers.onSelect).toHaveBeenCalledWith("earlier");
    await userEvent.click(
      screen.getByRole("button", { name: /Continued in a new conversation/ }),
    );
    expect(handlers.onSelect).toHaveBeenCalledWith("later");
  });

  it("links a conversation and its continuation both ways", async () => {
    window.localStorage.setItem("ais:chat-draft:v1:next", "Summary to edit");
    const next: ChatState = {
      ...initial,
      id: "next",
      tool: "claude",
      handedFrom: "chat",
    };
    state = structuredClone(next);
    const view = render(
      <ChatWorkspace chat={next} active reviewerAvailable {...handlers} />,
    );
    // The drafted summary is in the message box, ready to edit and send.
    expect(screen.getByRole("textbox", { name: /Message/ })).toHaveValue(
      "Summary to edit",
    );
    await userEvent.click(
      screen.getByRole("button", { name: /Continued from Codex/ }),
    );
    expect(handlers.onSelect).toHaveBeenCalledWith("chat");
    view.unmount();
    state = { ...structuredClone(initial), handedTo: ["next"] };
    render(
      <ChatWorkspace chat={state} active reviewerAvailable {...handlers} />,
    );
    await userEvent.click(
      screen.getByRole("button", { name: /Continued in Claude Code/ }),
    );
    expect(handlers.onSelect).toHaveBeenLastCalledWith("next");
  });

  it("in a split, only the focused pane takes the keyboard", async () => {
    const focusPane = vi.fn();
    const closePane = vi.fn();
    const view = render(
      <ChatWorkspace
        chat={initial}
        active
        reviewerAvailable
        {...handlers}
        pane="second"
        focused={false}
        onFocusPane={focusPane}
        onClosePane={closePane}
      />,
    );
    const pane = screen.getByRole("region", { name: "Codex conversation" });
    expect(pane).toHaveClass("pane", "second");
    expect(pane).not.toHaveClass("focused");
    await userEvent.keyboard("{Meta>}f{/Meta}");
    expect(
      screen.queryByRole("textbox", { name: "Find in conversation" }),
    ).toBeNull();
    // A click inside asks for focus.
    await userEvent.click(
      screen.getByRole("heading", { name: "Fix checkout" }),
    );
    expect(focusPane).toHaveBeenCalled();
    view.rerender(
      <ChatWorkspace
        chat={initial}
        active
        reviewerAvailable
        {...handlers}
        pane="second"
        focused
        onFocusPane={focusPane}
        onClosePane={closePane}
      />,
    );
    expect(pane).toHaveClass("focused");
    await userEvent.keyboard("{Meta>}f{/Meta}");
    expect(
      await screen.findByRole("textbox", { name: "Find in conversation" }),
    ).toBeVisible();
    await userEvent.click(
      screen.getByRole("button", { name: "Close this pane" }),
    );
    expect(closePane).toHaveBeenCalled();
  });

  it("shows a message found by search, unfolding what hides it", async () => {
    const tool = (id: string) => ({
      id,
      role: "assistant",
      kind: "tool",
      name: "Bash",
      status: "completed",
      text: JSON.stringify({ command: `step ${id}` }, null, 2),
    });
    state.version = 2;
    state.messages = [
      { id: "u1", role: "user", kind: "text", text: "Go" },
      tool("t1"),
      tool("t2"),
      tool("t3"),
      tool("t4"),
      { id: "a1", role: "assistant", kind: "text", text: "Done." },
    ];
    const view = render(
      <ChatWorkspace chat={initial} active reviewerAvailable {...handlers} />,
    );
    const summary = await screen.findByRole("button", { name: /^4 steps/ });
    expect(summary).toHaveAttribute("aria-expanded", "false");
    view.rerender(
      <ChatWorkspace
        chat={initial}
        active
        reviewerAvailable
        {...handlers}
        focusMessage={{ id: "t3", at: 1 }}
      />,
    );
    await waitFor(() =>
      expect(summary).toHaveAttribute("aria-expanded", "true"),
    );
    await waitFor(() =>
      expect(document.querySelector('[data-message-id="t3"]')).toHaveClass(
        "found",
      ),
    );
  });
  it("hides and shows the details panel on a wide window", async () => {
    const hidden = vi.fn();
    const view = render(
      <ChatWorkspace
        chat={initial}
        active
        reviewerAvailable
        {...handlers}
        onDetailsHidden={hidden}
      />,
    );
    await screen.findByRole("complementary", { name: "Conversation details" });
    const toggle = screen.getByRole("button", { name: /^Changes/ });
    expect(toggle).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(toggle);
    expect(hidden).toHaveBeenLastCalledWith(true);
    view.rerender(
      <ChatWorkspace
        chat={initial}
        active
        reviewerAvailable
        {...handlers}
        detailsHidden
        onDetailsHidden={hidden}
      />,
    );
    expect(
      screen.queryByRole("complementary", { name: "Conversation details" }),
    ).not.toBeInTheDocument();
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    // The count of changed files stays visible while the panel is hidden.
    await waitFor(() => expect(toggle).toHaveTextContent("2"));
    fireEvent.keyDown(document, { key: "\\", metaKey: true });
    expect(hidden).toHaveBeenLastCalledWith(false);
  });
  it("opens details as a drawer in a narrow window and returns focus on Escape", async () => {
    Object.defineProperty(window, "matchMedia", {
      configurable: true,
      value: (query: string) => ({
        matches: query.includes("max-width: 1199px"),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
      }),
    });
    try {
      show();
      const toggle = await screen.findByRole("button", { name: /^Changes/ });
      await waitFor(() => expect(toggle).toHaveTextContent("2"));
      expect(toggle).toHaveAttribute("aria-pressed", "false");
      expect(
        screen.queryByRole("complementary", { name: "Conversation details" }),
      ).not.toBeInTheDocument();
      fireEvent.keyDown(document, { key: "\\", metaKey: true });
      const drawer = await screen.findByRole("complementary", {
        name: "Conversation details",
      });
      expect(toggle).toHaveAttribute("aria-pressed", "true");
      const close = within(drawer).getByRole("button", {
        name: "Close details",
      });
      expect(close).toHaveFocus();
      fireEvent.keyDown(close, { key: "Escape" });
      expect(
        screen.queryByRole("complementary", { name: "Conversation details" }),
      ).not.toBeInTheDocument();
      expect(toggle).toHaveFocus();
    } finally {
      Reflect.deleteProperty(window, "matchMedia");
    }
  });
  it("applies partial updates and reads everything again after a missed one", async () => {
    const text = (id: string, value: string) => ({
      id,
      role: "assistant",
      kind: "text",
      text: value,
    });
    const replies = [
      { version: 1, state: { ...initial, messages: [text("a", "First")] } },
      {
        version: 2,
        partial: true,
        first: "a",
        count: 2,
        state: { ...initial, version: 2, messages: [text("b", "Second")] },
      },
      // Claims three messages, but the reader only has two: out of step.
      {
        version: 4,
        partial: true,
        first: "a",
        count: 4,
        state: { ...initial, version: 4, messages: [text("d", "Fourth")] },
      },
      {
        version: 4,
        state: {
          ...initial,
          version: 4,
          messages: [
            text("a", "First"),
            text("b", "Second"),
            text("c", "Third"),
            text("d", "Fourth"),
          ],
        },
      },
    ];
    const read = vi.fn(
      async (_id: string, _version: number) =>
        replies.shift() ?? { version: 4, state: null },
    );
    backend.ReadChat = read;
    show();
    await screen.findByText("Fourth");
    expect(screen.getByText("First")).toBeVisible();
    expect(screen.getByText("Third")).toBeVisible();
    expect(read.mock.calls.slice(0, 4).map((call) => call[1])).toEqual([
      -1, 1, 2, -1,
    ]);
  });
  it("respects reading position and offers a jump back to the latest reply", async () => {
    const view = show();
    const messages = view.container.querySelector(
      ".chat-messages",
    ) as HTMLDivElement;
    Object.defineProperties(messages, {
      scrollHeight: { configurable: true, value: 1400 },
      clientHeight: { configurable: true, value: 300 },
    });
    messages.scrollTop = 100;
    fireEvent.scroll(messages);
    expect(
      screen.getByRole("button", { name: "Jump to latest ↓" }),
    ).toBeVisible();
    state = {
      ...state,
      version: 2,
      messages: [
        {
          id: "later",
          role: "assistant",
          kind: "text",
          text: "A later response",
        },
      ],
    };
    await screen.findByText("A later response");
    expect(messages.scrollTop).toBe(100);
    await userEvent.click(
      screen.getByRole("button", { name: "Jump to latest ↓" }),
    );
    expect(messages.scrollTop).toBe(1400);
    expect(
      screen.queryByRole("button", { name: "Jump to latest ↓" }),
    ).not.toBeInTheDocument();
  });
  it("recovers multiline drafts across remounts and keeps conversations separate", async () => {
    const view = show();
    const text = "  Investigate checkout\nKeep the existing API.  ";
    fireEvent.change(screen.getByLabelText("Message agent"), {
      target: { value: text },
    });
    expect(screen.getByRole("status")).toHaveTextContent(
      "Draft saved on this Mac",
    );
    view.unmount();
    state = { ...initial, id: "another-chat" };
    const other = render(
      <ChatWorkspace chat={state} active reviewerAvailable {...handlers} />,
    );
    expect(screen.getByLabelText("Message agent")).toHaveValue("");
    other.unmount();
    state = structuredClone(initial);
    show();
    expect(screen.getByLabelText("Message agent")).toHaveValue(text);
    expect(screen.getByRole("status")).toHaveTextContent(
      "Draft restored from this Mac",
    );
    expect(backend.SendChat).not.toHaveBeenCalled();
    await userEvent.click(
      screen.getByRole("button", { name: "Discard draft" }),
    );
    expect(screen.getByLabelText("Message agent")).toHaveValue("");
    expect(window.localStorage.getItem("ais:chat-draft:v1:chat")).toBeNull();
  });
  it("retains a failed send on disk and clears only after a successful send", async () => {
    backend.SendChat = vi
      .fn()
      .mockRejectedValueOnce(new Error("Offline"))
      .mockResolvedValue(undefined);
    const view = show();
    fireEvent.change(screen.getByLabelText("Message agent"), {
      target: { value: "Keep my request" },
    });
    await userEvent.click(screen.getByRole("button", { name: "Send" }));
    await screen.findByText("Offline");
    view.unmount();
    show();
    expect(screen.getByLabelText("Message agent")).toHaveValue(
      "Keep my request",
    );
    await userEvent.click(screen.getByRole("button", { name: "Send" }));
    await waitFor(() =>
      expect(screen.getByLabelText("Message agent")).toHaveValue(""),
    );
    expect(window.localStorage.getItem("ais:chat-draft:v1:chat")).toBeNull();
  });
  it("keeps writing and sending available when draft storage fails", async () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw Error("Unavailable");
    });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw Error("Full");
    });
    show();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Draft storage is unavailable",
    );
    fireEvent.change(screen.getByLabelText("Message agent"), {
      target: { value: "Still send this" },
    });
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Could not save this draft",
    );
    expect(screen.getByLabelText("Message agent")).toHaveValue(
      "Still send this",
    );
    await userEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(backend.SendChat).toHaveBeenCalledWith("chat", "Still send this");
  });
  it("warns when a sent draft cannot be removed from storage", async () => {
    show();
    fireEvent.change(screen.getByLabelText("Message agent"), {
      target: { value: "Saved request" },
    });
    vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
      throw Error("Unavailable");
    });
    await userEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "It may reappear",
    );
    expect(screen.getByLabelText("Message agent")).toHaveValue("");
  });
  it("does not send during IME composition or for Shift+Enter", async () => {
    show();
    const input = screen.getByLabelText("Message agent");
    fireEvent.change(input, { target: { value: "入力中" } });
    fireEvent.keyDown(input, { key: "Enter", isComposing: true });
    fireEvent.keyDown(input, { key: "Enter", keyCode: 229 });
    fireEvent.keyDown(input, { key: "Enter", shiftKey: true });
    expect(backend.SendChat).not.toHaveBeenCalled();
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() =>
      expect(backend.SendChat).toHaveBeenCalledWith("chat", "入力中"),
    );
  });
  it("asks before sending a message that looks like it holds a secret", async () => {
    show();
    const box = screen.getByLabelText("Message agent");
    await userEvent.type(
      box,
      "Use the key ghp_abcdefghijklmnopqrstuvwxyz0123456789AB",
    );
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    const dialog = await screen.findByRole("dialog", {
      name: "This message may contain a secret",
    });
    // The match is named and mostly hidden; nothing has been sent.
    expect(within(dialog).getByText("GitHub token")).toBeVisible();
    expect(within(dialog).getByText("ghp_••••••••")).toBeVisible();
    expect(backend.SendChat).not.toHaveBeenCalled();
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Edit message" }),
    );
    expect(box).toHaveValue(
      "Use the key ghp_abcdefghijklmnopqrstuvwxyz0123456789AB",
    );
    expect(backend.SendChat).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await userEvent.click(
      await screen.findByRole("button", { name: "Send anyway" }),
    );
    expect(backend.SendChat).toHaveBeenCalledWith(
      "chat",
      "Use the key ghp_abcdefghijklmnopqrstuvwxyz0123456789AB",
    );
  });
  it("sends a message once and uses current server state after a late acknowledgement", async () => {
    let finish!: () => void;
    backend.SendChat = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          finish = resolve;
        }),
    );
    show();
    await userEvent.type(
      screen.getByLabelText("Message agent"),
      "Explain checkout",
    );
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(backend.SendChat).toHaveBeenCalledTimes(1);
    state = {
      ...state,
      version: 2,
      messages: [
        {
          id: "reply",
          role: "assistant",
          kind: "text",
          text: "Checkout explained",
        },
      ],
    };
    await screen.findByText("Checkout explained");
    await act(async () => finish());
    expect(screen.getByLabelText("Message agent")).toHaveValue("");
    expect(
      screen.queryByRole("button", { name: "Stop response" }),
    ).not.toBeInTheDocument();
  });
  it("preserves a failed message and shows the failure", async () => {
    backend.SendChat = vi
      .fn()
      .mockRejectedValue(new Error("Agent unavailable"));
    show();
    await userEvent.type(
      screen.getByLabelText("Message agent"),
      "Keep this draft",
    );
    await userEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Agent unavailable",
    );
    expect(screen.getByLabelText("Message agent")).toHaveValue(
      "Keep this draft",
    );
  });
  it("shows streamed text, expandable tool output and stops the current response", async () => {
    state = {
      ...state,
      status: "running",
      messages: [
        {
          id: "text",
          role: "assistant",
          kind: "text",
          text: "Checking checkout",
        },
        {
          id: "tool",
          role: "assistant",
          kind: "tool",
          name: "Run tests",
          text: "2 tests passed",
          status: "completed",
        },
      ],
    };
    show();
    await screen.findByText("Checking checkout");
    expect(
      screen.getByText("2 tests passed").closest("details"),
    ).not.toHaveAttribute("open");
    await userEvent.click(screen.getByText("Run tests"));
    expect(screen.getByText("2 tests passed")).toBeVisible();
    await userEvent.click(
      screen.getByRole("button", { name: "Stop response" }),
    );
    // Stopping asks first, says what is kept, and focuses the safe choice.
    const confirm = await screen.findByRole("dialog", { name: "Stop Codex?" });
    expect(within(confirm).getByText(/already edited stay/)).toBeVisible();
    expect(
      within(confirm).getByRole("button", { name: "Keep running" }),
    ).toHaveFocus();
    expect(backend.StopChat).not.toHaveBeenCalled();
    await userEvent.click(
      within(confirm).getByRole("button", { name: "Stop response" }),
    );
    expect(backend.StopChat).toHaveBeenCalledWith("chat");
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "Stop Codex?" }),
      ).not.toBeInTheDocument(),
    );
  });
  it("shows the command and answers from the keyboard only while the card has focus", async () => {
    state = {
      ...state,
      status: "waiting",
      approvals: [
        {
          id: "approval",
          title: "Run checkout tests",
          detail: "npm test -- checkout",
          questions: [],
        },
      ],
    };
    show();
    const card = await screen.findByRole("region", {
      name: "Run checkout tests",
    });
    const command = within(card).getByLabelText("Action details");
    expect(command).toHaveTextContent("npm test -- checkout");
    // Enter in the message box must not approve anything.
    fireEvent.keyDown(screen.getByLabelText("Message agent"), {
      key: "Escape",
    });
    expect(backend.AnswerChat).not.toHaveBeenCalled();
    command.focus();
    fireEvent.keyDown(command, { key: "Enter" });
    expect(backend.AnswerChat).toHaveBeenCalledWith(
      "chat",
      "approval",
      true,
      {},
    );
  });
  it("denies an approval with Escape inside the card", async () => {
    state = {
      ...state,
      status: "waiting",
      approvals: [
        {
          id: "approval",
          title: "Delete build output",
          detail: "rm -rf dist",
          questions: [],
        },
      ],
    };
    show();
    const card = await screen.findByRole("region", {
      name: "Delete build output",
    });
    fireEvent.keyDown(
      within(card).getByRole("button", { name: "Allow once" }),
      {
        key: "Escape",
      },
    );
    expect(backend.AnswerChat).toHaveBeenCalledWith(
      "chat",
      "approval",
      false,
      {},
    );
  });
  it("adds chosen file paths to the message without sending it", async () => {
    backend.PickFiles = vi
      .fn()
      .mockResolvedValueOnce(["src/app.ts", "docs/release notes.md"])
      .mockResolvedValueOnce([]);
    show();
    const message = screen.getByLabelText("Message agent");
    await userEvent.type(message, "Compare");
    await userEvent.click(
      screen.getByRole("button", { name: "Add images or files" }),
    );
    await userEvent.click(
      screen.getByRole("menuitem", { name: /Mention files/ }),
    );
    await waitFor(() =>
      expect(message).toHaveValue(
        'Compare src/app.ts "docs/release notes.md" ',
      ),
    );
    expect(message).toHaveFocus();
    // Canceling the picker changes nothing.
    await userEvent.click(
      screen.getByRole("button", { name: "Add images or files" }),
    );
    await userEvent.click(
      screen.getByRole("menuitem", { name: /Mention files/ }),
    );
    expect(backend.PickFiles).toHaveBeenCalledTimes(2);
    expect(message).toHaveValue('Compare src/app.ts "docs/release notes.md" ');
    expect(backend.SendChat).not.toHaveBeenCalled();
  });
  it("requires question answers and submits only one approval decision", async () => {
    state = {
      ...state,
      status: "waiting",
      approvals: [
        {
          id: "approval",
          title: "Choose a target",
          detail: "Details",
          questions: [
            {
              id: "target",
              text: "Which target?",
              options: ["Local", "Preview"],
            },
          ],
        },
      ],
    };
    show();
    const card = await screen.findByRole("region", { name: "Choose a target" });
    expect(
      within(card).getByRole("button", { name: "Send answers" }),
    ).toBeDisabled();
    await userEvent.selectOptions(
      within(card).getByLabelText("Options for Which target?"),
      "Local",
    );
    fireEvent.click(within(card).getByRole("button", { name: "Send answers" }));
    fireEvent.click(within(card).getByRole("button", { name: "Sending…" }));
    await waitFor(() => expect(backend.AnswerChat).toHaveBeenCalledTimes(1));
    expect(backend.AnswerChat).toHaveBeenCalledWith("chat", "approval", true, {
      target: "Local",
    });
  });
  it("shows the exact diff before starting the other agent and surfaces a stale diff", async () => {
    backend.StartReview = vi
      .fn()
      .mockRejectedValue(new Error("working tree changed since preview"));
    show();
    await userEvent.click(
      screen.getByRole("button", { name: "Second opinion" }),
    );
    await userEvent.click(
      screen.getByRole("menuitem", { name: /Review with Claude Code/ }),
    );
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("+after")).toBeVisible();
    expect(backend.StartReview).not.toHaveBeenCalled();
    await userEvent.click(
      within(dialog).getByRole("button", {
        name: "Send snapshot to Claude Code",
      }),
    );
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "working tree changed",
    );
    expect(handlers.onOpen).not.toHaveBeenCalled();
  });
  it("links a finding to its diff line and sends only selected findings back", async () => {
    state = {
      ...state,
      id: "review",
      tool: "claude",
      review: {
        sourceId: "chat",
        snapshot: draft.snapshot,
        summary: "Check the result",
        complete: true,
        findings: [
          {
            id: "finding",
            priority: "P2",
            file: "app.txt",
            line: 1,
            title: "Handle failure",
            body: "Check before using the result.",
            sent: false,
          },
        ],
      },
    };
    render(
      <ChatWorkspace chat={state} active reviewerAvailable {...handlers} />,
    );
    await screen.findByText("Handle failure");
    await userEvent.click(screen.getByRole("button", { name: "app.txt:1" }));
    expect(screen.getByText("+after").parentElement).toHaveClass("focused");
    // Until a finding is ticked, the button says what to do.
    expect(
      screen.getByRole("button", { name: "Select findings to send to Codex" }),
    ).toBeDisabled();
    await userEvent.click(screen.getByLabelText("Select Handle failure"));
    expect(screen.getByText("Handle failure").closest("article")).toHaveClass(
      "selected",
    );
    await userEvent.click(
      screen.getByRole("button", { name: "Send 1 finding to Codex" }),
    );
    expect(backend.SendReviewFindings).toHaveBeenCalledWith("review", [
      "finding",
    ]);
    expect(handlers.onSelect).toHaveBeenCalledWith("chat");
  });
  it("renders provider output without active HTML or remote images", async () => {
    state = {
      ...state,
      messages: [
        {
          id: "unsafe",
          role: "assistant",
          kind: "text",
          text: "<script>alert(1)</script>\n\n![image](https://example.invalid/track)\n\n[link](javascript:alert(1))",
        },
      ],
    };
    show();
    await screen.findByText("[Image omitted]");
    expect(
      document.querySelector(
        ".chat-messages script, .chat-messages img, .chat-messages a",
      ),
    ).toBeNull();
  });
});

it("does not send a message until model preferences finish saving", async () => {
  let finish!: () => void;
  backend.ChatModels = vi.fn().mockResolvedValue({
    models: [
      {
        id: "model-a",
        name: "Model A",
        description: "",
        efforts: ["high"],
        defaultEffort: "high",
      },
    ],
    defaultModel: "model-a",
    defaultEffort: "high",
  });
  backend.SetChatSettings = vi.fn(
    () =>
      new Promise<void>((resolve) => {
        finish = resolve;
      }),
  );
  show();
  await userEvent.type(
    screen.getByLabelText("Message agent"),
    "Use my selected model",
  );
  // The model choices are in the model pill's panel.
  await userEvent.click(await screen.findByRole("button", { name: /^Model:/ }));
  await userEvent.click(
    await screen.findByRole("menuitemradio", { name: "Model A" }),
  );
  expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
  fireEvent.keyDown(screen.getByLabelText("Message agent"), { key: "Enter" });
  expect(backend.SendChat).not.toHaveBeenCalled();
  await act(async () => finish());
  await userEvent.click(screen.getByRole("button", { name: "Send" }));
  expect(backend.SendChat).toHaveBeenCalledTimes(1);
});
it("shows the reported response model independently of the selected model", async () => {
  state = {
    ...state,
    settings: { model: "requested-model", effort: "high" },
    messages: [
      {
        id: "answer",
        role: "assistant",
        kind: "text",
        text: "Answer",
        model: "reported-model",
      },
    ],
  };
  show();
  expect(await screen.findByText("reported-model")).toBeVisible();
});

it("shows the reported reviewer model after structured review text is hidden", async () => {
  state = {
    ...state,
    id: "review",
    tool: "claude",
    activeModel: "reviewer-reported-model",
    review: {
      sourceId: "chat",
      snapshot: draft.snapshot,
      summary: "No issues",
      complete: true,
      findings: [],
    },
  };
  render(<ChatWorkspace chat={state} active reviewerAvailable {...handlers} />);
  expect(await screen.findByText(/reviewer-reported-model/)).toBeVisible();
});
