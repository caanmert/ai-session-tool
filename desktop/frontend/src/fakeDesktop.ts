import type { Backend, DesktopApp } from "./api";

/**
 * The window's bindings for tests, built from methods named as in `Backend`.
 * `Call` runs the method it names, as the Go dispatcher does, so a test can
 * replace any method, a window method or a workspace one, the same way.
 */
export function fakeDesktop(go: { main: { App: Partial<Backend> } }): {
  main: { App: DesktopApp };
} {
  const app = Object.create(go.main.App) as DesktopApp &
    Record<string, unknown>;
  app.Call = async (_machine, method, args) => {
    const run = app[method];
    if (typeof run !== "function")
      throw new TypeError(`${method} is not a function`);
    return run(...args);
  };
  return { main: { App: app } };
}
