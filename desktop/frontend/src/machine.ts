/** This Mac, which needs no setup and runs the workspace in the app. */
export const LOCAL = "local";

type Current = {
  id: string;
  label: string;
  /** The workspace methods the window may call there; null means all. */
  methods: ReadonlySet<string> | null;
};

let current: Current = { id: LOCAL, label: "This Mac", methods: null };

/**
 * The machine the window shows. It is set before the app is drawn for that
 * machine, and the app is drawn anew when it changes, so a value read while
 * drawing stays right for that drawing.
 */
export function currentMachine(): Readonly<Current> {
  return current;
}

export function showMachine(
  id: string,
  label: string,
  methods: string[] | null,
) {
  current = { id, label, methods: methods ? new Set(methods) : null };
}

export const onThisMac = () => current.id === LOCAL;

/** Whether the shown machine offers a workspace method. */
export function can(method: string) {
  return !current.methods || current.methods.has(method);
}

/**
 * A storage key for something kept per machine, such as a draft or the
 * sidebar's layout. This Mac keeps the keys it always had.
 */
export function machineKey(key: string) {
  return current.id === LOCAL ? key : `${key}@${current.id}`;
}
