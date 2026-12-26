import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Backend, ProjectAutonomy } from "../api";
import { fakeDesktop } from "../fakeDesktop";
import AutonomySection, { autonomyText } from "./AutonomySection";

const projects = ["shop", "blog"].map((name) => ({
  path: `/work/${name}`,
  name,
  sessions: 1,
  available: true,
  recent: true,
}));
let backend: Record<string, ReturnType<typeof vi.fn>>;
let list: ProjectAutonomy[];
beforeEach(() => {
  list = [];
  backend = {
    Autonomy: vi.fn(async () => structuredClone(list)),
    SetAutonomy: vi.fn(async (next: ProjectAutonomy) => {
      list = list.filter((item) => item.project !== next.project);
      if (next.commands.length || next.check) list.push(next);
    }),
  };
  window.go = fakeDesktop({ main: { App: backend as unknown as Backend } });
});

test("says what a project allows in one line", () => {
  expect(
    autonomyText({ project: "/a", commands: ["x"], check: "y", tries: 1 }),
  ).toBe(
    "1 command without asking · keeps going until y passes, at most 1 time",
  );
  expect(autonomyText({ project: "/a", commands: ["x", "z"] })).toBe(
    "2 commands without asking",
  );
});

test("allows commands and a check only after a confirmation", async () => {
  render(<AutonomySection projects={projects} />);
  await screen.findByText("Agents ask in every project.");
  await userEvent.click(screen.getByRole("button", { name: "Add project" }));
  const save = screen.getByRole("button", { name: "Save…" });
  expect(save).toBeDisabled();
  await userEvent.type(
    screen.getByRole("textbox", { name: /^Commands to run/ }),
    " npm test \n\nnpm run lint",
  );
  await userEvent.type(
    screen.getByRole("textbox", { name: /^Check to keep going/ }),
    "npm test",
  );
  await userEvent.selectOptions(
    screen.getByRole("combobox", { name: "Send a failure back" }),
    "2",
  );
  await userEvent.click(save);
  const dialog = screen.getByRole("dialog", { name: "Allow this in shop?" });
  expect(
    within(dialog)
      .getAllByRole("listitem")
      .map((i) => i.textContent),
  ) //
    .toEqual(["npm test", "npm run lint"]);
  expect(dialog).toHaveTextContent("at most 2 times in a row");
  // The safe choice has the focus, and nothing is saved yet.
  expect(within(dialog).getByRole("button", { name: "Cancel" })).toHaveFocus();
  expect(backend.SetAutonomy).not.toHaveBeenCalled();
  await userEvent.click(within(dialog).getByRole("button", { name: "Allow" }));
  await waitFor(() =>
    expect(backend.SetAutonomy).toHaveBeenCalledWith({
      project: "/work/shop",
      commands: ["npm test", "npm run lint"],
      check: "npm test",
      tries: 2,
    }),
  );
  expect(await screen.findByText(/^2 commands without asking/)).toBeVisible();
  // The project isn't offered a second time.
  await userEvent.click(screen.getByRole("button", { name: "Add project" }));
  expect(
    within(screen.getByRole("combobox", { name: "Project" }))
      .getAllByRole("option")
      .map((option) => option.textContent),
  ).toEqual(["blog"]);
});

test("taking the permission away needs no confirmation", async () => {
  list = [{ project: "/work/shop", commands: ["npm test"] }];
  render(<AutonomySection projects={projects} />);
  await userEvent.click(
    await screen.findByRole("button", { name: "Ask again in shop" }),
  );
  expect(backend.SetAutonomy).toHaveBeenCalledWith({
    project: "/work/shop",
    commands: [],
  });
  expect(await screen.findByText("Agents ask in every project.")).toBeVisible();
});

test("a refused command stays in the form with the reason", async () => {
  backend.SetAutonomy.mockRejectedValue(
    new Error("commits, pushes and merges stay yours"),
  );
  render(<AutonomySection projects={projects} />);
  await userEvent.click(
    await screen.findByRole("button", { name: "Add project" }),
  );
  const box = screen.getByRole("textbox", { name: /^Commands to run/ });
  await userEvent.type(box, "git push");
  await userEvent.click(screen.getByRole("button", { name: "Save…" }));
  await userEvent.click(screen.getByRole("button", { name: "Allow" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("stay yours");
  expect(box).toHaveValue("git push");
});
