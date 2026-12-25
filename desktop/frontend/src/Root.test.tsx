import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import Root from "./Root";
import type { DesktopApp, Machine, MachineInfo, Snapshot } from "./api";
import { LOCAL, showMachine } from "./machine";

const session = (key: string, title: string, tool: "claude" | "codex") => ({
  key,
  id: key.split("/")[1],
  tool,
  title,
  cwd: "/srv/app",
  project: "/srv/app",
  updatedAt: "2026-10-04T10:00:00Z",
  userTurns: 1,
  assistantTurns: 1,
  usage: { input: 10, output: 5, cacheRead: 0, cacheWrite: 0 },
});
const snapshot = (sessions: Snapshot["sessions"]): Snapshot => ({
  sessions,
  projects: [
    {
      name: "app",
      path: "/srv/app",
      sessions: 1,
      available: true,
      recent: false,
    },
  ],
  tools: [
    { name: "claude", path: "/bin/claude", available: true },
    { name: "codex", path: "/bin/codex", available: true },
  ],
  warnings: [],
});
const home: Machine = { id: "m-home", alias: "homeserver", name: "Home" };
const browse = [
  "AgentHealth",
  "Refresh",
  "Search",
  "SearchMessages",
  "Transcript",
];
// What a machine offers for conversations, as the app asks it to.
const conversations = [
  ...browse,
  "AddProjectFolder",
  "ListFolders",
  "ListChats",
  "NewChat",
  "ResumeChat",
  "ReopenChat",
  "AnnotateSession",
  "UsageLimits",
  "Schedules",
  "SavedPrompts",
];
const info: MachineInfo = {
  machine: home,
  version: "0.1.0",
  protocolVersion: 1,
  os: "linux",
  arch: "amd64",
  methods: browse,
};

let calls: { machine: string; method: string; args: unknown[] }[];
let app: Record<string, ReturnType<typeof vi.fn>>;
let events: Record<string, (event: unknown) => void>;

beforeEach(() => {
  calls = [];
  events = {};
  window.localStorage.clear();
  showMachine(LOCAL, "This Mac", null);
  const local: Record<string, unknown> = {
    Refresh: snapshot([session("claude/mac", "On the Mac", "claude")]),
    ListChats: [],
    AgentHealth: [],
    UsageLimits: { agents: [] },
    Transcript: { messages: [], truncated: false },
  };
  const remote: Record<string, unknown> = {
    Refresh: snapshot([
      session("claude/srv", "On the server", "claude"),
      session("codex/srv2", "Codex on the server", "codex"),
    ]),
    AgentHealth: [],
    Transcript: {
      messages: [{ role: "user", text: "Deploy it", time: "" }],
      truncated: false,
    },
    Search: ["codex/srv2"],
    ListChats: [],
    UsageLimits: { agents: [] },
    ListFolders: (dir: string) => ({
      path: dir || "/home/me",
      parent: "/home",
      home: "/home/me",
      folders: dir
        ? []
        : [{ name: "app", path: "/home/me/app", project: true }],
      truncated: false,
    }),
    AddProjectFolder: "/home/me/app",
    ListRuns: [],
  };
  app = {
    Machines: vi.fn().mockResolvedValue([home]),
    PickProject: vi.fn(),
    Notify: vi.fn().mockResolvedValue(undefined),
    ShowingMachine: vi.fn().mockResolvedValue(undefined),
    ReconnectMachines: vi.fn().mockResolvedValue(undefined),
    AnswerPrompt: vi.fn().mockResolvedValue(undefined),
    MachineStatus: vi.fn().mockResolvedValue({ machine: "m-home", state: "" }),
    InstallAIS: vi.fn().mockResolvedValue(info),
    MachineBoot: vi.fn(),
    SetMachineBoot: vi.fn(),
    ConnectMachine: vi.fn().mockResolvedValue(info),
    SetAttention: vi.fn().mockResolvedValue(undefined),
    SetAppearance: vi.fn().mockResolvedValue(undefined),
    Call: vi.fn(async (machine: string, method: string, args: unknown[]) => {
      calls.push({ machine, method, args });
      const answers = machine === LOCAL ? local : remote;
      if (!(method in answers))
        throw new Error(`${method} is not available on ${machine}`);
      const answer = answers[method];
      return typeof answer === "function" ? answer(...args) : answer;
    }),
  };
  window.go = { main: { App: app as unknown as DesktopApp } };
  window.runtime = {
    EventsOn: (name, callback) => {
      events[name] = callback;
      return () => {};
    },
  };
});
afterEach(() => {
  window.runtime = undefined;
  showMachine(LOCAL, "This Mac", null);
});

describe("other machines", () => {
  it("shows This Mac with no switcher until there is another machine", async () => {
    app.Machines.mockResolvedValue([]);
    render(<Root />);
    await screen.findByRole("heading", { name: "On the Mac" });
    expect(screen.queryByRole("combobox", { name: "Machine" })).toBeNull();
    expect(screen.getByRole("button", { name: /New task/ })).toBeVisible();
    expect(calls.every((c) => c.machine === LOCAL)).toBe(true);
  });

  it("switches to a machine that can only be browsed, and back", async () => {
    render(<Root />);
    await screen.findByRole("heading", { name: "On the Mac" });
    const switcher = await screen.findByRole("combobox", { name: "Machine" });
    await userEvent.selectOptions(switcher, "m-home");
    expect(app.ConnectMachine).toHaveBeenCalledWith("m-home");
    // Its sessions, from both agents, and a preview.
    await screen.findByRole("heading", { name: "On the server" });
    expect(screen.getByText("Codex on the server")).toBeVisible();
    await waitFor(() =>
      expect(calls).toContainEqual({
        machine: "m-home",
        method: "Transcript",
        args: ["claude/srv"],
      }),
    );
    expect(screen.getByText(/· on Home/)).toBeVisible();
    // Only what the machine offers is shown.
    expect(screen.queryByRole("button", { name: /New task/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Board" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Issues & PRs" })).toBeNull();
    expect(
      screen.queryByRole("button", { name: /Continue in app/ }),
    ).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Rename conversation" }),
    ).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Add project folder" }),
    ).toBeNull();
    expect(screen.queryByRole("button", { name: "Usage" })).toBeNull();
    expect(screen.queryByRole("button", { name: /Saved work/ })).toBeNull();
    const remote = calls.filter((c) => c.machine === "m-home");
    expect(remote.length).toBeGreaterThan(0);
    expect(remote.every((c) => browse.includes(c.method))).toBe(true);
    // Search runs there.
    await userEvent.type(
      screen.getByRole("textbox", { name: "Search sessions" }),
      "deploy",
    );
    await waitFor(() =>
      expect(calls).toContainEqual({
        machine: "m-home",
        method: "Search",
        args: ["deploy"],
      }),
    );
    // The choice is remembered, and switching back shows This Mac again.
    expect(window.localStorage.getItem("ais:machine:v1")).toBe("m-home");
    await userEvent.selectOptions(
      screen.getByRole("combobox", { name: "Machine" }),
      LOCAL,
    );
    await screen.findByRole("heading", { name: "On the Mac" });
    expect(screen.getByRole("button", { name: /New task/ })).toBeVisible();
    expect(window.localStorage.getItem("ais:machine:v1")).toBeNull();
  });

  it("opens on the machine shown last", async () => {
    let connected: (value: MachineInfo) => void = () => {};
    app.ConnectMachine.mockReturnValueOnce(
      new Promise<MachineInfo>((resolve) => (connected = resolve)),
    );
    window.localStorage.setItem("ais:machine:v1", "m-home");
    render(<Root />);
    await waitFor(() =>
      expect(screen.getByRole("status")).toHaveTextContent(
        "Connecting to Home…Over SSH, as ssh homeserver does in Terminal.",
      ),
    );
    connected(info);
    await screen.findByRole("heading", { name: "On the server" });
  });

  it("says why a machine can't be shown, and offers a way back", async () => {
    app.ConnectMachine.mockRejectedValueOnce(
      new Error(
        "Home refused the SSH login.\n\nssh said: me@homeserver: Permission denied (publickey).",
      ),
    );
    window.localStorage.setItem("ais:machine:v1", "m-home");
    render(<Root />);
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Home refused the SSH login.");
    expect(alert).toHaveTextContent("Permission denied (publickey)");
    await userEvent.click(screen.getByRole("button", { name: /Try again/ }));
    await screen.findByRole("heading", { name: "On the server" });
    // The connection drops and comes back: the app stays, read-only, meanwhile.
    act(() =>
      events["machine:state"]({
        machine: "m-home",
        state: "reconnecting",
        attempt: 2,
        retryIn: 4000,
        error: "lost the connection to Home",
      }),
    );
    const banner = await screen.findByText(/Reconnecting to Home…/);
    expect(banner.closest("[role=status]")).toHaveTextContent(
      "Attempt 2 failed; trying again in 4 s.",
    );
    expect(
      screen.getByRole("heading", { name: "On the server" }),
    ).toBeVisible();
    expect(
      screen.getByRole("heading", { name: "On the server" }).closest("[inert]"),
    ).not.toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Try now" }));
    expect(app.ReconnectMachines).toHaveBeenCalled();
    act(() =>
      events["machine:state"]({ machine: "m-home", state: "connected" }),
    );
    await waitFor(() =>
      expect(screen.queryByText(/Reconnecting to Home…/)).toBeNull(),
    );
    expect(
      screen.getByRole("heading", { name: "On the server" }).closest("[inert]"),
    ).toBeNull();
    // A problem that needs the user ends it.
    act(() =>
      events["machine:state"]({
        machine: "m-home",
        state: "problem",
        kind: "auth",
        error: "Home refused the SSH login.",
      }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Home refused the SSH login.",
    );
    await userEvent.click(
      screen.getByRole("button", { name: "Back to This Mac" }),
    );
    await screen.findByRole("heading", { name: "On the Mac" });
  });

  it("keeps drafts and layout apart per machine", async () => {
    const { machineKey } = await import("./machine");
    expect(machineKey("ais:sidebar-rail:v1")).toBe("ais:sidebar-rail:v1");
    showMachine("m-home", "Home", browse);
    expect(machineKey("ais:sidebar-rail:v1")).toBe(
      "ais:sidebar-rail:v1@m-home",
    );
    render(<Root />);
    await screen.findByRole("heading", { name: "On the Mac" });
    await userEvent.click(
      screen.getByRole("button", { name: "Narrow sidebar" }),
    );
    expect(window.localStorage.getItem("ais:sidebar-rail:v1")).toBe("true");
    // The narrow sidebar names the machine and widens to choose another.
    const compact = screen.getByRole("button", { name: /^Machine: This Mac/ });
    await userEvent.click(compact);
    await userEvent.selectOptions(
      screen.getByRole("combobox", { name: "Machine" }),
      "m-home",
    );
    await screen.findByRole("heading", { name: "On the server" });
    // Home has its own layout: the sidebar is wide there.
    expect(screen.getByRole("combobox", { name: "Machine" })).toBeVisible();
    expect(
      window.localStorage.getItem("ais:sidebar-rail:v1@m-home"),
    ).toBeNull();
  });

  it("keeps This Mac's sections out of Settings on another machine", async () => {
    window.localStorage.setItem("ais:machine:v1", "m-home");
    render(<Root />);
    await screen.findByRole("heading", { name: "On the server" });
    await userEvent.click(screen.getByRole("button", { name: "Settings" }));
    const nav = screen.getByRole("navigation", { name: "Settings sections" });
    expect(
      within(nav)
        .getAllByRole("button")
        .map((b) => b.textContent),
    ).toEqual(["General", "Agents", "Machines", "Keyboard shortcuts"]);
    await userEvent.click(within(nav).getByRole("button", { name: "Agents" }));
    expect(
      screen.queryByRole("heading", { name: "Spending limits" }),
    ).toBeNull();
    expect(screen.getByText(/agents installed on Home/)).toBeVisible();
  });

  it("starts conversations on a machine that offers them", async () => {
    app.ConnectMachine.mockResolvedValue({ ...info, methods: conversations });
    window.localStorage.setItem("ais:machine:v1", "m-home");
    render(<Root />);
    await screen.findByRole("heading", { name: "On the server" });
    expect(screen.getByRole("button", { name: /New task/ })).toBeVisible();
    // What needs Git or GitHub there comes later; the board lists its
    // conversations without runs.
    expect(screen.queryByRole("button", { name: "Issues & PRs" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Board" }));
    expect(
      screen.queryByRole("button", { name: /New parallel run/ }),
    ).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: /History/ }));
    // A project is chosen from the machine's own folders.
    await userEvent.click(
      screen.getByRole("button", { name: "Add project folder" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Choose a project folder on Home",
    });
    await within(dialog).findByRole("button", { name: /app/ });
    expect(within(dialog).getByText("Git")).toBeVisible();
    await userEvent.click(within(dialog).getByRole("button", { name: /app/ }));
    expect(calls).toContainEqual({
      machine: "m-home",
      method: "ListFolders",
      args: ["/home/me/app"],
    });
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Use ~/app" }),
    );
    await waitFor(() =>
      expect(calls).toContainEqual({
        machine: "m-home",
        method: "AddProjectFolder",
        args: ["/home/me/app"],
      }),
    );
    expect(app.PickProject).not.toHaveBeenCalled();
    expect(
      calls.every((c) => c.machine === "m-home" || c.machine === LOCAL),
    ).toBe(true);
    expect(
      calls
        .filter((c) => c.machine === "m-home")
        .every((c) => conversations.includes(c.method)),
    ).toBe(true);
  });

  it("offers runs and GitHub on a machine with the whole workspace", async () => {
    app.ConnectMachine.mockResolvedValue({
      ...info,
      methods: [...conversations, "ListRuns", "RunStatus", "GitHubOverview"],
    });
    window.localStorage.setItem("ais:machine:v1", "m-home");
    render(<Root />);
    await screen.findByRole("heading", { name: "On the server" });
    expect(screen.getByRole("button", { name: "Issues & PRs" })).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Board" }));
    expect(
      await screen.findByRole("button", { name: /New parallel run/ }),
    ).toBeVisible();
    await waitFor(() =>
      expect(calls).toContainEqual({
        machine: "m-home",
        method: "ListRuns",
        args: [],
      }),
    );
  });

  it("opens a notified conversation on its machine", async () => {
    app.ConnectMachine.mockResolvedValue({ ...info, methods: conversations });
    render(<Root />);
    await screen.findByRole("heading", { name: "On the Mac" });
    events["notification:open"]("m-home/chat-1");
    await waitFor(() =>
      expect(calls).toContainEqual({
        machine: "m-home",
        method: "ReopenChat",
        args: ["chat-1"],
      }),
    );
    expect(app.ConnectMachine).toHaveBeenCalledWith("m-home");
  });

  it("lists a scheduled task's conversation only on its machine", async () => {
    const { onScheduleStarted } = await import("./api");
    const started: string[] = [];
    const off = onScheduleStarted((chat) => started.push(chat.id));
    const chat = { id: "c-1" };
    events["schedule:started"](chat);
    events["machine:event"]({
      machine: "m-home",
      name: "schedule:started",
      data: { id: "c-2" },
    });
    showMachine("m-home", "Home", conversations);
    events["schedule:started"](chat);
    events["machine:event"]({
      machine: "m-home",
      name: "schedule:started",
      data: { id: "c-3" },
    });
    events["machine:event"]({
      machine: "m-other",
      name: "schedule:started",
      data: { id: "c-4" },
    });
    off();
    expect(started).toEqual(["c-1", "c-3"]);
  });

  it("installs ais on a machine that has none", async () => {
    app.ConnectMachine.mockRejectedValueOnce(
      new Error("ais was not found on Home."),
    );
    app.MachineStatus.mockResolvedValue({
      machine: "m-home",
      state: "problem",
      kind: "not-found",
      canInstall: true,
    });
    window.localStorage.setItem("ais:machine:v1", "m-home");
    render(<Root />);
    await userEvent.click(
      await screen.findByRole("button", { name: "Install ais on Home" }),
    );
    expect(app.InstallAIS).toHaveBeenCalledWith("m-home");
    await screen.findByRole("heading", { name: "On the server" });
  });

  it("asks ssh's questions in the window and keeps no answer", async () => {
    render(<Root />);
    await screen.findByRole("heading", { name: "On the Mac" });
    act(() =>
      events["machine:prompt"]({
        id: "p1",
        machine: "m-home",
        label: "Home",
        text: "ED25519 key fingerprint is SHA256:abc. Are you sure you want to continue connecting (yes/no/[fingerprint])?",
        confirm: true,
      }),
    );
    const trust = await screen.findByRole("dialog", { name: "Trust Home?" });
    expect(trust).toHaveTextContent("SHA256:abc");
    // The safe choice has the focus.
    expect(within(trust).getByRole("button", { name: "Cancel" })).toHaveFocus();
    await userEvent.click(
      within(trust).getByRole("button", { name: "Trust and connect" }),
    );
    expect(app.AnswerPrompt).toHaveBeenCalledWith("p1", "yes", true);
    act(() =>
      events["machine:prompt"]({
        id: "p2",
        machine: "m-home",
        label: "Home",
        text: "Enter passphrase for key '/home/me/.ssh/id_ed25519':",
      }),
    );
    const unlock = await screen.findByRole("dialog", {
      name: "Unlock your SSH key for Home",
    });
    await userEvent.type(within(unlock).getByLabelText("Passphrase"), "secret");
    await userEvent.click(
      within(unlock).getByRole("button", { name: "Unlock" }),
    );
    expect(app.AnswerPrompt).toHaveBeenCalledWith("p2", "secret", true);
    // A question that went away closes.
    act(() =>
      events["machine:prompt"]({
        id: "p3",
        machine: "m-home",
        label: "Home",
        text: "Again?",
        confirm: true,
      }),
    );
    await screen.findByRole("dialog", { name: "Trust Home?" });
    act(() =>
      events["machine:prompt"]({
        id: "p3",
        machine: "m-home",
        label: "Home",
        done: true,
      }),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("alerts for another machine's conversations and counts them on the Dock", async () => {
    render(<Root />);
    await screen.findByRole("heading", { name: "On the Mac" });
    await waitFor(() => expect(app.ShowingMachine).toHaveBeenCalledWith(LOCAL));
    const chat = (status: string) => ({
      id: "c1",
      title: "Deploy the site",
      tool: "claude",
      status,
    });
    act(() =>
      events["machine:chats"]({ machine: "m-home", chats: [chat("running")] }),
    );
    act(() =>
      events["machine:chats"]({ machine: "m-home", chats: [chat("waiting")] }),
    );
    await waitFor(() =>
      expect(app.SetAttention).toHaveBeenLastCalledWith(1, expect.any(Boolean)),
    );
    expect(app.Notify).toHaveBeenCalledWith(
      "Deploy the site",
      expect.stringContaining("· on Home"),
      "m-home/c1",
    );
    // This Mac's own list is the window's to read while it is shown.
    act(() =>
      events["machine:chats"]({ machine: LOCAL, chats: [chat("waiting")] }),
    );
    expect(app.SetAttention).toHaveBeenLastCalledWith(1, expect.any(Boolean));
  });
});
