import { render, screen, waitFor, within } from "@testing-library/react";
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
let lost: (event: unknown) => void;

beforeEach(() => {
  calls = [];
  lost = () => {};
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
  };
  app = {
    Machines: vi.fn().mockResolvedValue([home]),
    ConnectMachine: vi.fn().mockResolvedValue(info),
    SetAttention: vi.fn().mockResolvedValue(undefined),
    SetAppearance: vi.fn().mockResolvedValue(undefined),
    Call: vi.fn(async (machine: string, method: string, args: unknown[]) => {
      calls.push({ machine, method, args });
      const answers = machine === LOCAL ? local : remote;
      if (!(method in answers))
        throw new Error(`${method} is not available on ${machine}`);
      return answers[method];
    }),
  };
  window.go = { main: { App: app as unknown as DesktopApp } };
  window.runtime = {
    EventsOn: (name, callback) => {
      if (name === "machine:lost") lost = callback;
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

  it("switches to another machine, browse-only, and back", async () => {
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
    expect(screen.getByText(/on Home, read-only/)).toBeVisible();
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
    // The connection drops.
    lost({ machine: "m-home", error: "lost the connection to Home" });
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "lost the connection to Home",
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
});
