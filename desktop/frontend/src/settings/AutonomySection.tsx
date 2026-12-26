import { useEffect, useState } from "react";
import Icon from "../Icon";
import ConfirmDialog from "../ui/ConfirmDialog";
import { basename } from "../ui/format";
import { api, errorText, type Project, type ProjectAutonomy } from "../api";

const TRIES = [1, 2, 3, 4, 5];

type Draft = {
  project: string;
  commands: string;
  check: string;
  tries: number;
  /** Set while editing a project that has a setting. */
  saved: boolean;
};

const lines = (text: string) =>
  text
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);

const count = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;

/** What a project allows, in one line. */
export function autonomyText(setting: ProjectAutonomy) {
  const parts = [];
  if (setting.commands.length)
    parts.push(`${count(setting.commands.length, "command")} without asking`);
  if (setting.check && setting.tries)
    parts.push(
      `keeps going until ${setting.check} passes, at most ${count(setting.tries, "time")}`,
    );
  return parts.join(" · ");
}

/**
 * What agents, and ais itself, may do without asking in a project: run exact
 * commands approved here, and get a failed check back as the next message.
 * Everything is off until it is turned on for a project.
 */
export default function AutonomySection({ projects }: { projects: Project[] }) {
  const [list, setList] = useState<ProjectAutonomy[]>();
  const [draft, setDraft] = useState<Draft>();
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const load = () =>
    api
      .Autonomy()
      .then((items) => setList(items || []))
      .catch((e) => {
        setList((current) => current || []);
        setError(errorText(e));
      });
  useEffect(() => {
    void load();
  }, []);
  async function save(setting: ProjectAutonomy) {
    setBusy(true);
    setError("");
    try {
      await api.SetAutonomy(setting);
      await load();
      setDraft(undefined);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
      setConfirming(false);
    }
  }
  const choices = projects.filter(
    (item) =>
      item.available && !list?.some((other) => other.project === item.path),
  );
  const setting = draft && {
    project: draft.project,
    commands: lines(draft.commands),
    check: draft.check.trim(),
    tries: draft.check.trim() ? draft.tries : 0,
  };
  const form = draft && setting && (
    <form
      className="prompt-form schedule-form"
      onSubmit={(e) => {
        e.preventDefault();
        setConfirming(true);
      }}
    >
      {draft.saved ? (
        <strong title={draft.project}>{basename(draft.project)}</strong>
      ) : (
        <label>
          <span>Project</span>
          <select
            value={draft.project}
            onChange={(e) => setDraft({ ...draft, project: e.target.value })}
          >
            {choices.map((item) => (
              <option key={item.path} value={item.path}>
                {item.name}
              </option>
            ))}
          </select>
        </label>
      )}
      <label>
        <span>Commands to run without asking, one per line</span>
        <textarea
          value={draft.commands}
          rows={4}
          spellCheck={false}
          placeholder={"npm test\nnpm run lint"}
          onChange={(e) => setDraft({ ...draft, commands: e.target.value })}
        />
      </label>
      <p className="setting-note">
        Only these exact commands, never one that merely starts the same way. An
        agent can change what a command does by editing the project&apos;s
        files, such as a test. Codex runs an approved command outside its
        sandbox. In Plan mode every request still asks.
      </p>
      <div className="schedule-fields">
        <label>
          <span>Check to keep going until it passes</span>
          <input
            value={draft.check}
            spellCheck={false}
            placeholder="npm test"
            onChange={(e) => setDraft({ ...draft, check: e.target.value })}
          />
        </label>
        <label>
          <span>Send a failure back</span>
          <select
            value={draft.tries}
            disabled={!draft.check.trim()}
            onChange={(e) =>
              setDraft({ ...draft, tries: Number(e.target.value) })
            }
          >
            {TRIES.map((n) => (
              <option key={n} value={n}>
                At most {count(n, "time")}
              </option>
            ))}
          </select>
        </label>
      </div>
      <p className="setting-note">
        After a turn that changed files, ais runs the check and sends a failure
        to the agent as its next message. Each one is a turn on your plan. The
        count starts again with your next message.
      </p>
      <div className="prompt-form-actions">
        <button
          type="button"
          className="button secondary"
          disabled={busy}
          onClick={() => {
            setDraft(undefined);
            setError("");
          }}
        >
          Cancel
        </button>
        <button
          className="button primary"
          disabled={
            busy ||
            !draft.project ||
            (!setting.commands.length && !setting.check)
          }
        >
          Save…
        </button>
      </div>
    </form>
  );
  return (
    <section aria-labelledby="settings-autonomy">
      <div className="settings-heading">
        <h2 id="settings-autonomy">Without asking</h2>
        <button
          className="button secondary"
          disabled={!list || !!draft || !choices.length}
          onClick={() =>
            setDraft({
              project: choices[0].path,
              commands: "",
              check: "",
              tries: 3,
              saved: false,
            })
          }
        >
          <Icon name="plus" size={14} /> Add project
        </button>
      </div>
      <p className="setting-note">
        What agents may do in a project without asking you first. Nothing is
        allowed until you add it here, a project can&apos;t allow it by itself,
        and every use is noted in the conversation. Commits, pushes and merges
        always stay yours.
      </p>
      <div className="setting-group">
        {!list && <p className="setting-note">Reading…</p>}
        {list && !list.length && !draft && (
          <p className="setting-note">Agents ask in every project.</p>
        )}
        {!!list?.length && (
          <ul className="prompt-list">
            {list.map((item) =>
              draft?.saved && draft.project === item.project ? (
                <li key={item.project}>{form}</li>
              ) : (
                <li key={item.project}>
                  <div>
                    <strong title={item.project}>
                      {basename(item.project)}
                    </strong>
                    <span>{autonomyText(item)}</span>
                  </div>
                  <button
                    className="text-button"
                    aria-label={`Edit ${basename(item.project)}`}
                    disabled={busy || !!draft}
                    onClick={() =>
                      setDraft({
                        project: item.project,
                        commands: item.commands.join("\n"),
                        check: item.check || "",
                        tries: item.tries || 3,
                        saved: true,
                      })
                    }
                  >
                    Edit
                  </button>
                  <button
                    className="text-button"
                    aria-label={`Ask again in ${basename(item.project)}`}
                    title="Remove this project, so its agents ask about everything again"
                    disabled={busy || !!draft}
                    onClick={() =>
                      void save({ project: item.project, commands: [] })
                    }
                  >
                    Remove
                  </button>
                </li>
              ),
            )}
          </ul>
        )}
        {draft && !draft.saved && form}
        {error && (
          <p className="setting-note" role="alert">
            {error}
          </p>
        )}
      </div>
      {confirming && setting && (
        <ConfirmDialog
          title={`Allow this in ${basename(setting.project)}?`}
          confirmLabel="Allow"
          cancelLabel="Cancel"
          busy={busy}
          onCancel={() => setConfirming(false)}
          onConfirm={() => void save(setting)}
        >
          {!!setting.commands.length && (
            <>
              <p>Agents will run these without asking you:</p>
              <ul className="autonomy-commands">
                {setting.commands.map((command) => (
                  <li key={command}>
                    <code>{command}</code>
                  </li>
                ))}
              </ul>
            </>
          )}
          {!!setting.tries && (
            <p>
              After a turn that changes files, ais will run{" "}
              <code>{setting.check}</code> and send a failure back to the agent,
              at most {count(setting.tries, "time")} in a row. This uses your
              plan like any message.
            </p>
          )}
        </ConfirmDialog>
      )}
    </section>
  );
}
