import { useEffect, useId, useState } from "react";
import Icon from "../Icon";
import StartAtBoot from "./StartAtBoot";
import ConfirmDialog from "../ui/ConfirmDialog";
import {
  api,
  errorText,
  machineLabel,
  type Machine,
  type MachineInfo,
} from "../api";

type Test =
  | { state: "testing" }
  | { state: "ok"; info: MachineInfo }
  | { state: "failed"; error: string; kind?: string; canInstall?: boolean };

const blank: Machine = { id: "", alias: "", name: "", ais: "" };

/**
 * Other computers to work with, reached with ssh, such as a home server
 * over Tailscale. Only these settings are kept on this Mac.
 */
export default function MachinesSection({
  onChanged,
}: {
  /** The list changed: the machine switcher reads it again. */
  onChanged?: () => void;
}) {
  const [machines, setMachines] = useState<Machine[]>();
  const [editing, setEditing] = useState<Machine>();
  const [test, setTest] = useState<Test>();
  const [removing, setRemoving] = useState<Machine>();
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  // Installing ais on a machine, and how that went.
  const [installing, setInstalling] = useState("");
  const [installed, setInstalled] = useState<{
    machine: string;
    text: string;
    failed: boolean;
  }>();
  const hint = useId();
  useEffect(() => {
    api
      .Machines()
      .then((list) => setMachines(list || []))
      .catch((e) => {
        setMachines([]);
        setError(errorText(e));
      });
  }, []);
  function edit(machine?: Machine) {
    setEditing(machine ? { ...blank, ...machine } : { ...blank });
    setTest(undefined);
    setError("");
  }
  async function install(machine: Machine | undefined) {
    if (!machine) return;
    setInstalling(machine.id);
    setInstalled(undefined);
    try {
      const info = await api.InstallAIS(machine.id);
      setInstalled({
        machine: machine.id,
        text: `ais ${info.version} is installed on ${machineLabel(machine)} (${info.os}/${info.arch}).`,
        failed: false,
      });
    } catch (e) {
      setInstalled({ machine: machine.id, text: errorText(e), failed: true });
    } finally {
      setInstalling("");
    }
  }
  async function runTest(machine: Machine) {
    setTest({ state: "testing" });
    try {
      const { info, problem } = await api.TestMachine(trimmed(machine));
      if (info) setTest({ state: "ok", info });
      else
        setTest({
          state: "failed",
          error: problem?.error || "Could not connect.",
          kind: problem?.kind,
          canInstall: problem?.canInstall,
        });
    } catch (e) {
      setTest({ state: "failed", error: errorText(e) });
    }
  }
  /** Saves the machine being edited; returns it saved, or nothing. */
  async function save(): Promise<Machine | undefined> {
    if (!editing || !machines) return;
    setSaving(true);
    setError("");
    try {
      const saved = await api.SaveMachine(trimmed(editing));
      setMachines(
        machines.some((m) => m.id === saved.id)
          ? machines.map((m) => (m.id === saved.id ? saved : m))
          : [...machines, saved],
      );
      setEditing(undefined);
      setTest(undefined);
      onChanged?.();
      return saved;
    } catch (e) {
      setError(errorText(e));
    } finally {
      setSaving(false);
    }
  }
  async function remove(machine: Machine) {
    setSaving(true);
    setError("");
    try {
      await api.RemoveMachine(machine.id);
      setMachines((list) => list?.filter((m) => m.id !== machine.id));
      setRemoving(undefined);
      onChanged?.();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setSaving(false);
    }
  }
  const form = editing && (
    <div className="prompt-form machine-form">
      <label>
        <span>SSH host</span>
        <input
          value={editing.alias}
          placeholder="homeserver"
          aria-describedby={`${hint}-host`}
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          // The form opens on the user's request.
          // eslint-disable-next-line jsx-a11y/no-autofocus
          autoFocus
          onChange={(e) => {
            setEditing({ ...editing, alias: e.target.value });
            setTest(undefined);
          }}
        />
      </label>
      <small id={`${hint}-host`}>
        What you type after <code>ssh</code> in Terminal: a Host from{" "}
        <code>~/.ssh/config</code>, a host name, or user@host.
      </small>
      <label>
        <span>Name (optional)</span>
        <input
          value={editing.name || ""}
          placeholder="Home server"
          maxLength={100}
          onChange={(e) => setEditing({ ...editing, name: e.target.value })}
        />
      </label>
      <label>
        <span>Path of ais there (optional)</span>
        <input
          value={editing.ais || ""}
          placeholder="~/.local/bin/ais"
          aria-describedby={`${hint}-ais`}
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          onChange={(e) => {
            setEditing({ ...editing, ais: e.target.value });
            setTest(undefined);
          }}
        />
      </label>
      <small id={`${hint}-ais`}>
        Leave empty to look on its PATH and in the usual folders, such as
        ~/.local/bin and Homebrew’s.
      </small>
      {test && (
        <p
          className={`machine-test ${test.state}`}
          role={test.state === "failed" ? "alert" : "status"}
        >
          {test.state === "testing" ? (
            "Connecting…"
          ) : test.state === "ok" ? (
            <>
              <Icon name="check" size={14} /> Connected: ais {test.info.version}{" "}
              on {test.info.os}/{test.info.arch}.
            </>
          ) : (
            test.error
          )}
        </p>
      )}
      <div className="prompt-form-actions">
        <button
          className="button secondary"
          disabled={saving}
          onClick={() => {
            setEditing(undefined);
            setTest(undefined);
          }}
        >
          Cancel
        </button>
        <button
          className="button secondary"
          disabled={!editing.alias.trim() || test?.state === "testing"}
          onClick={() => void runTest(editing)}
        >
          Test connection
        </button>
        {test?.state === "failed" && test.canInstall ? (
          <button
            className="button primary"
            disabled={saving || !!installing || !editing.alias.trim()}
            onClick={() => void save().then(install)}
          >
            {test.kind === "not-found"
              ? "Save and install ais"
              : "Save and update ais"}
          </button>
        ) : (
          <button
            className="button primary"
            disabled={saving || !editing.alias.trim()}
            onClick={() => void save()}
          >
            {saving ? "Saving…" : "Save machine"}
          </button>
        )}
      </div>
    </div>
  );
  return (
    <section aria-labelledby="settings-machines">
      <div className="settings-heading">
        <h2 id="settings-machines">Machines</h2>
        <button
          className="button secondary"
          disabled={!machines || !!editing}
          onClick={() => edit()}
        >
          <Icon name="plus" size={14} /> Add machine
        </button>
      </div>
      <p className="setting-note">
        Browse the conversations on another computer, such as a home server, as
        if they were on this Mac. ais connects with your own ssh, so your
        ~/.ssh/config, SSH agent, ProxyJump and Tailscale work as they do in
        Terminal. Choose the machine at the top of the sidebar.
      </p>
      <div className="setting-group">
        {!machines && <p className="setting-note">Reading…</p>}
        {machines && !machines.length && !editing && (
          <p className="setting-note">No other machines yet.</p>
        )}
        {machines && machines.length > 0 && (
          <ul className="prompt-list machine-list">
            {machines.map((m) =>
              editing?.id === m.id ? (
                <li key={m.id}>{form}</li>
              ) : (
                <li key={m.id}>
                  <div>
                    <strong>{machineLabel(m)}</strong>
                    <span>
                      ssh {m.alias}
                      {m.ais ? ` · ${m.ais}` : ""}
                    </span>
                  </div>
                  {installed?.machine === m.id && (
                    <p
                      className={`machine-test ${installed.failed ? "failed" : "ok"}`}
                      role={installed.failed ? "alert" : "status"}
                    >
                      {installed.text}
                    </p>
                  )}
                  <button
                    className="text-button"
                    aria-label={`Install or update ais on ${machineLabel(m)}`}
                    title="Send this app’s ais to the machine over SSH and use it there. Agents still running on an older ais there keep running."
                    disabled={!!editing || !!installing}
                    onClick={() => void install(m)}
                  >
                    {installing === m.id ? "Installing…" : "Install ais"}
                  </button>
                  <button
                    className="text-button"
                    aria-label={`Edit ${machineLabel(m)}`}
                    disabled={!!editing}
                    onClick={() => edit(m)}
                  >
                    Edit
                  </button>
                  <button
                    className="text-button"
                    aria-label={`Remove ${machineLabel(m)}`}
                    disabled={!!editing || saving}
                    onClick={() => setRemoving(m)}
                  >
                    Remove
                  </button>
                  {/* Read again once ais was installed or the machine's
                      settings changed. */}
                  <StartAtBoot
                    key={`${m.alias} ${m.ais} ${installed?.machine === m.id && installed.text}`}
                    machine={m}
                  />
                </li>
              ),
            )}
          </ul>
        )}
        {editing && !editing.id && form}
        {error && (
          <p className="setting-note" role="alert">
            {error}
          </p>
        )}
      </div>
      <h3 className="setting-subheading">Setting up a machine</h3>
      <ol className="setting-note machine-steps">
        <li>
          Check that <code>ssh &lt;host&gt;</code> reaches the machine from
          Terminal. ais asks here for a new host key or a key&apos;s passphrase,
          and keeps neither.
        </li>
        <li>
          Install the agents you use there, signed in. Add the machine here,
          then <strong>Install ais</strong> sends this app&apos;s ais to it; or
          install ais there yourself, for example in <code>~/.local/bin</code>.
        </li>
        <li>
          On Linux, run <code>loginctl enable-linger</code> there once, so its
          agents keep working after you log out. For scheduled tasks to run
          after a restart too, turn on{" "}
          <strong>Start ais when this machine starts</strong>.
        </li>
      </ol>
      {removing && (
        <ConfirmDialog
          title={`Remove “${machineLabel(removing)}”?`}
          confirmLabel="Remove"
          cancelLabel="Cancel"
          busy={saving}
          onCancel={() => setRemoving(undefined)}
          onConfirm={() => void remove(removing)}
        >
          <p>
            Only this Mac forgets it. Nothing on the machine changes, and agents
            working there keep working.
          </p>
        </ConfirmDialog>
      )}
    </section>
  );
}

function trimmed(machine: Machine): Machine {
  return {
    id: machine.id,
    alias: machine.alias.trim(),
    name: machine.name?.trim() || "",
    ais: machine.ais?.trim() || "",
  };
}
