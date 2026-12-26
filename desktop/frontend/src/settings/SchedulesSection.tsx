import { useEffect, useState } from "react";
import Icon from "../Icon";
import ConfirmDialog from "../ui/ConfirmDialog";
import FolderBrowser from "../shell/FolderBrowser";
import { DEFAULT_LIMITS, LimitFields, TaskFields } from "../board/RunFields";
import { can } from "../machine";
import { basename, when } from "../ui/format";
import {
  api,
  errorText,
  toolLabel,
  type Project,
  type Schedule,
  type Tool,
  type ToolName,
} from "../api";

export const DAYS: [string, string][] = [
  ["daily", "Every day"],
  ["weekdays", "Weekdays"],
  ["mon", "Mondays"],
  ["tue", "Tuesdays"],
  ["wed", "Wednesdays"],
  ["thu", "Thursdays"],
  ["fri", "Fridays"],
  ["sat", "Saturdays"],
  ["sun", "Sundays"],
];

/** "Weekdays at 18:00". */
export function whenText(task: Pick<Schedule, "days" | "time">) {
  const days = DAYS.find(([id]) => id === task.days)?.[1] || task.days;
  return `${days} at ${task.time}`;
}

const KINDS: [NonNullable<Schedule["kind"]>, string][] = [
  ["", "Send a message"],
  ["split", "Split a task into parts, for you to approve"],
  ["parts", "Run parts in parallel, each in its own copy"],
];

const partCount = (task: Schedule | Draft) =>
  (task.tasks || []).filter((item) => item.trim()).length;

const partsText = (task: Schedule) =>
  partCount(task) === 1 ? "1 part" : `${partCount(task)} parts`;

/** What the task does, when it is more than sending a message. */
function kindText(task: Schedule) {
  if (task.kind === "split") return "splits a task · ";
  if (task.kind === "parts") return `${partsText(task)} in parallel · `;
  return "";
}

/** What turning the task on will do, after "it will". */
function willDo(task: Schedule) {
  const agent = toolLabel(task.tool);
  const place = basename(task.project);
  if (task.kind === "split")
    return `ask ${agent} on its own to split the task in ${place} into parts, in Plan mode. The parts wait for you to edit and start them`;
  if (task.kind === "parts")
    return `start ${agent} on its own on ${partsText(task)}, each in its own copy of ${place}, in ${modeLabel(task)} mode, for at most ${task.limits?.minutes} minutes and ${task.limits?.turns} turns each. You review and bring back each part yourself`;
  return `start ${agent} on its own in ${place} and send the task's message, in ${modeLabel(task)} mode`;
}

function modeLabel(task: Pick<Schedule, "mode" | "tool">) {
  if (task.mode === "plan") return "Plan";
  if (task.mode === "acceptEdits") return "Auto-edit";
  return task.tool === "claude" ? "Ask" : "Default";
}

function stamp(value: string) {
  return when(value, { inline: true });
}

/** What came of the latest scheduled time, in words. */
export function lastText(task: Schedule) {
  if (!task.lastAt || !task.lastResult) return "";
  const at = stamp(task.lastAt);
  if (task.lastResult === "started")
    return task.lastNote ? `Ran ${at}: ${task.lastNote}` : `Ran ${at}`;
  if (task.lastResult === "missed")
    return `Missed ${at}: ${task.lastNote || ""}`.trim();
  return `Skipped ${at}: ${task.lastNote || ""}`.trim();
}

type Draft = Omit<Schedule, "enabled"> & { enabled?: boolean };

const blank = (tool: ToolName, project: string): Draft => ({
  id: "",
  name: "",
  project,
  tool,
  prompt: "",
  mode: "plan",
  days: "weekdays",
  time: "18:00",
});

/**
 * Saved prompts an agent is sent at a set time, while ais is open. Each task
 * starts off; turning it on asks first. A time that passes while ais is
 * closed is missed, never made up later.
 */
export default function SchedulesSection({
  tools,
  projects,
  onOpenChat,
}: {
  tools: Tool[];
  projects: Project[];
  onOpenChat?: (chatId: string) => void;
}) {
  const [tasks, setTasks] = useState<Schedule[]>();
  const [draft, setDraft] = useState<Draft>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");
  const [enabling, setEnabling] = useState<Schedule>();
  const [removing, setRemoving] = useState<Schedule>();
  const [browsing, setBrowsing] = useState(false);
  const installed = tools.filter((t) => t.available).map((t) => t.name);
  const choices = projects.filter((p) => p.available);
  function load() {
    return api
      .Schedules()
      .then((list) => setTasks(list || []))
      .catch((e) => {
        setTasks((current) => current || []);
        setError(errorText(e));
      });
  }
  useEffect(() => {
    void load();
    // Keep "next" and "last" fresh while the page is open.
    const timer = window.setInterval(() => void load(), 30_000);
    return () => window.clearInterval(timer);
  }, []);
  async function act(id: string, action: () => Promise<unknown>) {
    setBusy(id);
    setError("");
    try {
      await action();
      await load();
      return true;
    } catch (e) {
      setError(errorText(e));
      return false;
    } finally {
      setBusy("");
    }
  }
  async function save() {
    if (!draft) return;
    const ok = await act(draft.id || "new", () =>
      api.SaveSchedule({ ...draft, enabled: false }),
    );
    if (ok) setDraft(undefined);
  }
  /** Changes what the task does, with a mode that kind may use. */
  function setKind(kind: Schedule["kind"]) {
    if (!draft) return;
    setDraft({
      ...draft,
      kind,
      mode: kind === "parts" ? "" : "plan",
      tasks: kind === "parts" ? draft.tasks || ["", ""] : undefined,
      limits: kind === "parts" ? draft.limits || DEFAULT_LIMITS : undefined,
    });
  }
  async function choose() {
    if (!draft) return;
    // Another machine's folders are listed in the window.
    if (!can("PickProject")) {
      setBrowsing(true);
      return;
    }
    try {
      const path = await api.PickProject();
      if (path) setDraft({ ...draft, project: path });
    } catch (e) {
      setError(errorText(e));
    }
  }
  const form = draft && (
    <div className="prompt-form schedule-form">
      <label>
        <span>Name</span>
        <input
          value={draft.name}
          maxLength={80}
          placeholder="Evening review"
          // The form opens on the user's request.
          // eslint-disable-next-line jsx-a11y/no-autofocus
          autoFocus
          onChange={(e) => setDraft({ ...draft, name: e.target.value })}
        />
      </label>
      <label>
        <span>What it does</span>
        <select
          value={draft.kind || ""}
          onChange={(e) => setKind(e.target.value as Schedule["kind"])}
        >
          {KINDS.map(([id, label]) => (
            <option key={id} value={id}>
              {label}
            </option>
          ))}
        </select>
      </label>
      <div className="schedule-fields">
        <label>
          <span>Project</span>
          <span className="schedule-project">
            <select
              value={draft.project}
              onChange={(e) => setDraft({ ...draft, project: e.target.value })}
            >
              {!draft.project && <option value="">Choose a project</option>}
              {draft.project &&
                !choices.some((p) => p.path === draft.project) && (
                  <option value={draft.project}>
                    {basename(draft.project)}
                  </option>
                )}
              {choices.map((p) => (
                <option key={p.path} value={p.path}>
                  {p.name}
                </option>
              ))}
            </select>
            <button
              type="button"
              className="button secondary"
              onClick={() => void choose()}
            >
              Choose…
            </button>
          </span>
        </label>
        <label>
          <span>Agent</span>
          <select
            value={draft.tool}
            onChange={(e) =>
              setDraft({
                ...draft,
                tool: e.target.value as ToolName,
                // Only Claude Code has Auto-edit.
                mode: draft.mode === "acceptEdits" ? "" : draft.mode,
              })
            }
          >
            {(["codex", "claude"] as ToolName[]).map((tool) => (
              <option
                key={tool}
                value={tool}
                disabled={!installed.includes(tool)}
              >
                {toolLabel(tool)}
              </option>
            ))}
          </select>
        </label>
        <label>
          <span>Mode</span>
          <select
            value={draft.mode}
            onChange={(e) => setDraft({ ...draft, mode: e.target.value })}
          >
            {draft.kind !== "parts" && (
              <option value="plan">
                Plan: reads and proposes, changes nothing
              </option>
            )}
            {draft.kind !== "split" && (
              <option value="">
                {draft.tool === "claude"
                  ? "Ask: asks before edits and commands"
                  : "Default: edits the project, asks before more"}
              </option>
            )}
            {draft.kind === "parts" && draft.tool === "claude" && (
              <option value="acceptEdits">
                Auto-edit: edits its copy, asks before commands
              </option>
            )}
          </select>
        </label>
        <label>
          <span>Days</span>
          <select
            value={draft.days}
            onChange={(e) => setDraft({ ...draft, days: e.target.value })}
          >
            {DAYS.map(([id, label]) => (
              <option key={id} value={id}>
                {label}
              </option>
            ))}
          </select>
        </label>
        <label>
          <span>Time</span>
          <input
            type="time"
            value={draft.time}
            required
            onChange={(e) => setDraft({ ...draft, time: e.target.value })}
          />
        </label>
      </div>
      {draft.kind === "parts" ? (
        <>
          <TaskFields
            tasks={draft.tasks || [""]}
            onChange={(tasks) => setDraft({ ...draft, tasks })}
          />
          <LimitFields
            bounded
            limits={draft.limits || DEFAULT_LIMITS}
            onChange={(limits) => setDraft({ ...draft, limits })}
          />
        </>
      ) : (
        <label>
          <span>{draft.kind === "split" ? "Task to split" : "Message"}</span>
          <textarea
            value={draft.prompt}
            placeholder={
              draft.kind === "split"
                ? "Move the settings forms to the new form component."
                : "Review today's uncommitted changes for bugs. List what you find; change nothing."
            }
            onChange={(e) => setDraft({ ...draft, prompt: e.target.value })}
          />
        </label>
      )}
      <div className="prompt-form-actions">
        <button
          className="button secondary"
          disabled={!!busy}
          onClick={() => setDraft(undefined)}
        >
          Cancel
        </button>
        <button
          className="button primary"
          disabled={
            !!busy ||
            !draft.name.trim() ||
            (draft.kind === "parts"
              ? !partCount(draft)
              : !draft.prompt.trim()) ||
            !draft.project ||
            !draft.time
          }
          onClick={() => void save()}
        >
          {busy ? "Saving…" : "Save task"}
        </button>
      </div>
    </div>
  );
  return (
    <section aria-labelledby="settings-schedules">
      <div className="settings-heading">
        <h2 id="settings-schedules">Scheduled tasks</h2>
        <button
          className="button secondary"
          disabled={!tasks || !!draft || !installed.length}
          title={installed.length ? undefined : "Install an agent first"}
          onClick={() =>
            setDraft(
              blank(
                (installed[0] as ToolName) || "codex",
                choices[0]?.path || "",
              ),
            )
          }
        >
          <Icon name="plus" size={14} /> New task
        </button>
      </div>
      <p className="setting-note">
        Sends a message to an agent at a set time, in a new conversation named
        after the task, or starts parallel work. Tasks run only while ais is
        open; a time that passes while it is closed is missed, not made up
        later. A task starts off, and the agent still asks you before anything
        its mode doesn&apos;t allow.
      </p>
      <div className="setting-group">
        {!tasks && <p className="setting-note">Reading…</p>}
        {tasks && !tasks.length && !draft && (
          <p className="setting-note">No scheduled tasks yet.</p>
        )}
        {!!tasks?.length && (
          <ul className="prompt-list schedule-list">
            {tasks.map((task) =>
              draft?.id === task.id ? (
                <li key={task.id}>{form}</li>
              ) : (
                <li key={task.id}>
                  <label
                    className="schedule-switch"
                    title={task.enabled ? "Turn off" : "Turn on"}
                  >
                    <input
                      type="checkbox"
                      role="switch"
                      aria-label={`Run ${task.name} on schedule`}
                      checked={task.enabled}
                      disabled={!!busy || !!draft}
                      onChange={() =>
                        task.enabled
                          ? void act(task.id, () =>
                              api.SetScheduleEnabled(task.id, false),
                            )
                          : setEnabling(task)
                      }
                    />
                  </label>
                  <div>
                    <strong>{task.name}</strong>
                    <span>
                      {whenText(task)} · {kindText(task)}
                      {toolLabel(task.tool)} · {basename(task.project)} ·{" "}
                      {modeLabel(task)}
                    </span>
                    {task.enabled && task.next && (
                      <span>Next: {when(task.next)}</span>
                    )}
                    {lastText(task) && (
                      <span
                        className={
                          task.lastResult === "started" ? "" : "schedule-miss"
                        }
                      >
                        {lastText(task)}
                        {task.lastResult === "started" &&
                          task.lastChat &&
                          onOpenChat && (
                            <>
                              {" · "}
                              <button
                                className="text-button"
                                onClick={() => onOpenChat(task.lastChat!)}
                              >
                                Open conversation
                              </button>
                            </>
                          )}
                      </span>
                    )}
                  </div>
                  <button
                    className="text-button"
                    aria-label={`Run ${task.name} now`}
                    disabled={!!busy || !!draft}
                    title="Open its conversation and send the message now"
                    onClick={() =>
                      void act(task.id, async () => {
                        const chat = await api.RunSchedule(task.id);
                        onOpenChat?.(chat.id);
                      })
                    }
                  >
                    {busy === task.id ? "Starting…" : "Run now"}
                  </button>
                  <button
                    className="text-button"
                    aria-label={`Edit ${task.name}`}
                    disabled={!!busy || !!draft}
                    onClick={() => setDraft({ ...task })}
                  >
                    Edit
                  </button>
                  <button
                    className="text-button"
                    aria-label={`Remove ${task.name}`}
                    disabled={!!busy || !!draft}
                    onClick={() => setRemoving(task)}
                  >
                    Remove
                  </button>
                </li>
              ),
            )}
          </ul>
        )}
        {draft && !draft.id && form}
        {error && (
          <p className="setting-note" role="alert">
            {error}
          </p>
        )}
      </div>
      {enabling && (
        <ConfirmDialog
          title={`Turn on “${enabling.name}”?`}
          confirmLabel="Turn on"
          cancelLabel="Cancel"
          busy={busy === enabling.id}
          onCancel={() => setEnabling(undefined)}
          onConfirm={() =>
            void act(enabling.id, () =>
              api.SetScheduleEnabled(enabling.id, true),
            ).then(() => setEnabling(undefined))
          }
        >
          <p>
            {whenText(enabling)}, while ais is open, it will {willDo(enabling)}.
            This uses your {toolLabel(enabling.tool)} plan like any message.
          </p>
        </ConfirmDialog>
      )}
      {removing && (
        <ConfirmDialog
          title={`Remove “${removing.name}”?`}
          confirmLabel="Remove"
          cancelLabel="Keep"
          busy={busy === removing.id}
          onCancel={() => setRemoving(undefined)}
          onConfirm={() =>
            void act(removing.id, () => api.DeleteSchedule(removing.id)).then(
              () => setRemoving(undefined),
            )
          }
        >
          <p>Conversations it already opened stay.</p>
        </ConfirmDialog>
      )}
      {browsing && (
        <FolderBrowser
          onCancel={() => setBrowsing(false)}
          onChosen={(path) => {
            setBrowsing(false);
            setDraft((d) => d && { ...d, project: path });
          }}
        />
      )}
    </section>
  );
}
