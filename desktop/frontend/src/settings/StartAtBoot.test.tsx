import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import type { Backend } from "../api";
import StartAtBoot from "./StartAtBoot";
import { fakeDesktop } from "../fakeDesktop";

const home = { id: "m-home", alias: "homeserver", name: "Home" };
let backend: Record<string, ReturnType<typeof vi.fn>>;
beforeEach(() => {
  backend = { MachineBoot: vi.fn(), SetMachineBoot: vi.fn() };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});
const toggle = () =>
  screen.getByRole("switch", { name: "Start ais when Home starts" });

it("shows the current state and turns it on and off", async () => {
  backend.MachineBoot.mockResolvedValue({
    supported: true,
    on: false,
    linger: true,
  });
  backend.SetMachineBoot.mockResolvedValueOnce({
    supported: true,
    on: true,
    linger: true,
    envFile: "/home/me/.local/share/ais/daemon/daemon.env",
    notSaved: ["GH_TOKEN"],
  }).mockResolvedValueOnce({ supported: true, on: false, linger: true });
  render(<StartAtBoot machine={home} />);
  expect(screen.getByText("Checking…")).toBeVisible();
  expect(toggle()).toBeDisabled();
  expect(await screen.findByText(/^Off: after a restart/)).toBeVisible();
  expect(backend.MachineBoot).toHaveBeenCalledWith("m-home");

  await userEvent.click(toggle());
  expect(backend.SetMachineBoot).toHaveBeenLastCalledWith("m-home", true);
  expect(await screen.findByText(/^On: scheduled tasks run/)).toBeVisible();
  expect(toggle()).toBeChecked();
  expect(screen.getByText(/can hold secrets: GH_TOKEN/)).toHaveTextContent(
    "daemon.env",
  );
  expect(screen.queryByText(/lingering/)).toBeNull();

  await userEvent.click(toggle());
  expect(backend.SetMachineBoot).toHaveBeenLastCalledWith("m-home", false);
  await waitFor(() => expect(toggle()).not.toBeChecked());
  expect(screen.queryByText(/GH_TOKEN/)).toBeNull();
});

it("says when lingering is off, and checks again", async () => {
  backend.MachineBoot.mockResolvedValueOnce({
    supported: true,
    on: true,
    linger: false,
  }).mockResolvedValueOnce({ supported: true, on: true, linger: true });
  render(<StartAtBoot machine={home} />);
  expect(await screen.findByText(/turn lingering on/)).toHaveTextContent(
    "sudo loginctl enable-linger $USER",
  );
  // It does not claim that tasks run after a restart.
  expect(screen.getByText(/only once you log in there/)).toBeVisible();
  expect(screen.queryByText(/^On: scheduled tasks run/)).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: /Check again/ }));
  expect(await screen.findByText(/^On: scheduled tasks run/)).toBeVisible();
  expect(screen.queryByText(/lingering/)).toBeNull();
  expect(screen.queryByRole("button", { name: /Check again/ })).toBeNull();
});

it("is not offered where it cannot work", async () => {
  backend.MachineBoot.mockResolvedValue({
    supported: false,
    on: false,
    reason: "starting at boot needs Linux with systemd",
  });
  render(<StartAtBoot machine={home} />);
  expect(
    await screen.findByText(
      "Not available: starting at boot needs Linux with systemd.",
    ),
  ).toBeVisible();
  expect(toggle()).toBeDisabled();
});

it("keeps the state when a change fails, and says why", async () => {
  backend.MachineBoot.mockRejectedValueOnce(
    new Error("Home could not be reached.\n\nssh said: Connection refused"),
  ).mockResolvedValueOnce({ supported: true, on: false, linger: true });
  backend.SetMachineBoot.mockRejectedValue(
    new Error("turning on start at boot on Home failed"),
  );
  render(<StartAtBoot machine={home} />);
  // A machine that is off is not an alarm, and ssh's output is left out.
  const status = await screen.findByRole("status");
  expect(status).toHaveTextContent(/^Home could not be reached\.$/);
  expect(toggle()).toBeDisabled();
  await userEvent.click(screen.getByRole("button", { name: /Check again/ }));
  await screen.findByText(/^Off: after a restart/);
  await userEvent.click(toggle());
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "turning on start at boot on Home failed",
  );
  expect(toggle()).not.toBeChecked();
  expect(toggle()).toBeEnabled();
});
