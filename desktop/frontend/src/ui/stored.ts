import { useCallback, useState } from "react";
import { machineKey } from "../machine";

export const isBoolean = (value: unknown): value is boolean =>
  typeof value === "boolean";
export const isStringList = (value: unknown): value is string[] =>
  Array.isArray(value) && value.every((item) => typeof item === "string");

/**
 * A layout choice kept on this Mac, such as a folded sidebar, for each
 * machine the window shows. A convenience only: when storage is unavailable
 * or holds something unexpected, the fallback is used and the choice lasts
 * until the app quits.
 */
export function useStored<T>(
  name: string,
  fallback: T,
  valid: (value: unknown) => value is T,
) {
  // The app is drawn anew for another machine, so the key is fixed here.
  const [key] = useState(() => machineKey(name));
  const [value, setValue] = useState<T>(() => {
    try {
      const saved = window.localStorage.getItem(key);
      if (saved !== null) {
        const parsed: unknown = JSON.parse(saved);
        if (valid(parsed)) return parsed;
      }
    } catch {
      // Use the fallback.
    }
    return fallback;
  });
  const update = useCallback(
    (next: T | ((current: T) => T)) =>
      setValue((current) => {
        const resolved =
          typeof next === "function"
            ? (next as (current: T) => T)(current)
            : next;
        try {
          window.localStorage.setItem(key, JSON.stringify(resolved));
        } catch {
          // Kept for this session only.
        }
        return resolved;
      }),
    [key],
  );
  return [value, update] as const;
}
