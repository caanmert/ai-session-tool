import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import type { Backend } from "../api";
import MachinesSection from "./MachinesSection";
import { fakeDesktop } from "../fakeDesktop";

let backend: Record<string, ReturnType<typeof vi.fn>>;
beforeEach(() => {
  backend = {
    Machines: vi.fn().mockResolvedValue([]),
    SaveMachine: vi.fn(async (m) => ({ ...m, id: m.id || "m-new" })),
    RemoveMachine: vi.fn().mockResolvedValue(undefined),
    TestMachine: vi.fn(),
    MachineBoot: vi
      .fn()
      .mockResolvedValue({ supported: true, on: false, linger: true }),
  };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});

it("adds a machine after testing it, edits it and removes it", async () => {
  const changed = vi.fn();
  render(<MachinesSection onChanged={changed} />);
  expect(await screen.findByText("No other machines yet.")).toBeVisible();
  await userEvent.click(screen.getByRole("button", { name: /Add machine/ }));
  await userEvent.type(screen.getByLabelText("SSH host"), "homeserver");
  await userEvent.type(screen.getByLabelText("Name (optional)"), "Home");
  // A failed test says why.
  backend.TestMachine.mockResolvedValueOnce({
    problem: {
      machine: "",
      state: "problem",
      kind: "host-key",
      error:
        "homeserver's host key is not known yet. Connect once from Terminal with ssh homeserver and accept it, then try again.",
    },
  });
  await userEvent.click(
    screen.getByRole("button", { name: "Test connection" }),
  );
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "host key is not known yet",
  );
  // Installing would not fix that, so it is not offered.
  expect(screen.queryByRole("button", { name: /install ais/i })).toBeNull();
  backend.TestMachine.mockResolvedValueOnce({
    info: {
      machine: { id: "", alias: "homeserver" },
      version: "0.1.0",
      protocolVersion: 1,
      os: "linux",
      arch: "amd64",
      methods: [],
    },
  });
  await userEvent.click(
    screen.getByRole("button", { name: "Test connection" }),
  );
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Connected: ais 0.1.0 on linux/amd64.",
  );
  expect(backend.TestMachine).toHaveBeenLastCalledWith({
    id: "",
    alias: "homeserver",
    name: "Home",
    ais: "",
  });
  await userEvent.click(screen.getByRole("button", { name: "Save machine" }));
  expect(await screen.findByText("ssh homeserver")).toBeVisible();
  expect(changed).toHaveBeenCalledTimes(1);

  await userEvent.click(screen.getByRole("button", { name: "Edit Home" }));
  await userEvent.type(
    screen.getByLabelText("Path of ais there (optional)"),
    "~/bin/ais",
  );
  await userEvent.click(screen.getByRole("button", { name: "Save machine" }));
  expect(backend.SaveMachine).toHaveBeenLastCalledWith({
    id: "m-new",
    alias: "homeserver",
    name: "Home",
    ais: "~/bin/ais",
  });
  expect(await screen.findByText("ssh homeserver · ~/bin/ais")).toBeVisible();

  await userEvent.click(screen.getByRole("button", { name: "Remove Home" }));
  expect(
    screen.getByText(
      /Only this Mac forgets it. Nothing on the machine changes/,
    ),
  ).toBeVisible();
  await userEvent.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() =>
    expect(backend.RemoveMachine).toHaveBeenCalledWith("m-new"),
  );
  expect(await screen.findByText("No other machines yet.")).toBeVisible();
  expect(changed).toHaveBeenCalledTimes(3);
});

it("shows a refused save", async () => {
  backend.SaveMachine.mockRejectedValueOnce(
    new Error("the SSH host cannot start with -"),
  );
  render(<MachinesSection />);
  await screen.findByText("No other machines yet.");
  await userEvent.click(screen.getByRole("button", { name: /Add machine/ }));
  await userEvent.type(screen.getByLabelText("SSH host"), "-oProxyCommand=x");
  await userEvent.click(screen.getByRole("button", { name: "Save machine" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "cannot start with -",
  );
});

it("installs this app's ais on a machine", async () => {
  backend.Machines.mockResolvedValue([
    { id: "m-home", alias: "homeserver", name: "Home" },
  ]);
  backend.InstallAIS = vi
    .fn()
    .mockRejectedValueOnce(
      new Error("this app carries no ais for linux/riscv64"),
    )
    .mockResolvedValueOnce({
      machine: { id: "m-home", alias: "homeserver", name: "Home" },
      version: "0.1.0",
      protocolVersion: 1,
      os: "linux",
      arch: "arm64",
      methods: [],
    });
  render(<MachinesSection />);
  const install = await screen.findByRole("button", {
    name: "Install or update ais on Home",
  });
  await userEvent.click(install);
  expect(await screen.findByRole("alert")).toHaveTextContent("linux/riscv64");
  await userEvent.click(install);
  await waitFor(() =>
    expect(screen.getByRole("status")).toHaveTextContent(
      "ais 0.1.0 is installed on Home (linux/arm64).",
    ),
  );
  expect(backend.InstallAIS).toHaveBeenCalledWith("m-home");
  // Start at boot is read again with the ais just installed.
  const reads = backend.MachineBoot.mock.calls.length;
  expect(reads).toBeGreaterThan(1);
  expect(
    screen.getByRole("switch", { name: "Start ais when Home starts" }),
  ).not.toBeChecked();
});

it("installs ais from Test connection on a new machine", async () => {
  backend.TestMachine.mockResolvedValueOnce({
    problem: {
      machine: "",
      state: "problem",
      kind: "not-found",
      canInstall: true,
      error: "ais was not found on Home.",
    },
  });
  backend.InstallAIS = vi.fn().mockResolvedValue({
    machine: { id: "m-new", alias: "homeserver", name: "Home" },
    version: "0.1.0",
    protocolVersion: 1,
    os: "linux",
    arch: "amd64",
    methods: [],
  });
  render(<MachinesSection />);
  await screen.findByText("No other machines yet.");
  await userEvent.click(screen.getByRole("button", { name: /Add machine/ }));
  await userEvent.type(screen.getByLabelText("SSH host"), "homeserver");
  await userEvent.type(screen.getByLabelText("Name (optional)"), "Home");
  await userEvent.click(
    screen.getByRole("button", { name: "Test connection" }),
  );
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "ais was not found on Home.",
  );
  await userEvent.click(
    screen.getByRole("button", { name: "Save and install ais" }),
  );
  expect(backend.SaveMachine).toHaveBeenCalled();
  expect(backend.InstallAIS).toHaveBeenCalledWith("m-new");
  await waitFor(() =>
    expect(screen.getByRole("status")).toHaveTextContent(
      "ais 0.1.0 is installed on Home (linux/amd64).",
    ),
  );
  expect(screen.getByText("ssh homeserver")).toBeVisible();
});
