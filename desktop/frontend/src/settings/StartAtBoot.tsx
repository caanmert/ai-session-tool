import { useCallback, useEffect, useState } from "react";
import {
  api,
  errorText,
  machineLabel,
  type Machine,
  type MachineBoot,
} from "../api";

/**
 * Whether ais starts when a machine does, so scheduled tasks there run after
 * a restart without this app connecting. Read over SSH when shown.
 */
export default function StartAtBoot({ machine }: { machine: Machine }) {
  const [boot, setBoot] = useState<MachineBoot>();
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState<{ text: string; setting: boolean }>();
  const run = useCallback(
    async (setting: boolean, call: () => Promise<MachineBoot>) => {
      try {
        setBoot(await call());
        setError(undefined);
      } catch (e) {
        setError({ text: errorText(e), setting });
      } finally {
        setBusy(false);
      }
    },
    [],
  );
  const id = machine.id;
  useEffect(() => {
    void run(false, () => api.MachineBoot(id));
  }, [id, run]);
  function start(setting: boolean, call: () => Promise<MachineBoot>) {
    setBusy(true);
    void run(setting, call);
  }
  const name = machineLabel(machine);
  const lingerOff = !!boot?.on && boot.supported && boot.linger === false;
  return (
    <div className="machine-boot">
      <label className="setting-check">
        <input
          type="checkbox"
          role="switch"
          aria-label={`Start ais when ${name} starts`}
          checked={!!boot?.on}
          disabled={busy || !boot || (!boot.supported && !boot.on)}
          onChange={(e) => {
            const on = e.target.checked;
            start(true, () => api.SetMachineBoot(id, on));
          }}
        />
        <span>
          Start ais when this machine starts
          <small>{note(boot, busy, !!error)}</small>
        </span>
      </label>
      {lingerOff && (
        <p className="setting-note">
          To start it without a login, turn lingering on: run{" "}
          <code>loginctl enable-linger</code> on the machine once, or{" "}
          <code>sudo loginctl enable-linger $USER</code> if that is refused.
        </p>
      )}
      {!!boot?.notSaved?.length && (
        <p className="setting-note">
          Not saved there, because they can hold secrets:{" "}
          {boot.notSaved.join(", ")}. If agents need them, add them to{" "}
          <code>{boot.envFile}</code> on the machine.
        </p>
      )}
      {error && (
        <p
          className="setting-note machine-boot-error"
          role={error.setting ? "alert" : "status"}
        >
          {/* Reading fails whenever a machine is off: the reason is enough. */}
          {error.setting ? error.text : error.text.split("\n")[0]}
        </p>
      )}
      {!busy && (lingerOff || error) && (
        <button
          className="text-button"
          aria-label={`Check again whether ais starts with ${name}`}
          onClick={() => start(false, () => api.MachineBoot(id))}
        >
          Check again
        </button>
      )}
    </div>
  );
}

function note(boot: MachineBoot | undefined, busy: boolean, failed: boolean) {
  if (busy) return boot ? "Changing…" : "Checking…";
  if (!boot) return failed ? "Could not check." : "";
  if (!boot.supported)
    return boot.on
      ? `On, but ${boot.reason}.`
      : `Not available: ${boot.reason}.`;
  if (boot.on && boot.linger === false)
    return "On, but only once you log in there: lingering is off.";
  return boot.on
    ? "On: scheduled tasks run after a restart without this app connecting."
    : "Off: after a restart, scheduled tasks wait until this app connects.";
}
