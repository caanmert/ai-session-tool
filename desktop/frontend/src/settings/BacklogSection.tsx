import { useEffect, useState } from "react";
import AgentMark from "../AgentMark";
import Icon from "../Icon";
import ConfirmDialog from "../ui/ConfirmDialog";
import { basename, plural, when } from "../ui/format";
import {
  api,
  errorText,
  toolLabel,
  type Backlog,
  type BacklogJob,
  type BacklogRule,
  type BacklogRun,
  type Project,
  type Tool,
  type ToolName,
} from "../api";

/** Low-risk jobs to start from. "edit" jobs change files in their copy. */
export const STARTERS: { name: string; edit: boolean; prompt: string }[] = [
  {
    name: "Review recent changes",
    edit: false,
    prompt:
      "Review the commits of the last seven days for bugs, security problems and missing error handling. List what you find with file and line, most serious first. Change nothing.",
  },
  {
    name: "Add missing tests",
    edit: true,
    prompt:
      "Find the most important code without tests and add tests for it in the project's existing style. Don't change the code itself. If a test shows a bug, leave the test out and describe the bug.",
  },
  {
    name: "Fix lint warnings",
    edit: true,
    prompt:
      "Run the project's linter and fix its warnings without changing behaviour. Leave out any warning that needs a decision, and list it.",
  },
  {
    name: "Update the docs",
    edit: true,
    prompt:
      "Compare the README and docs with the code and correct what is no longer true. Change only documentation.",
  },
];

/** The mode a job that edits, or only reads, starts with. */
const modeFor = (tool: ToolName, edit: boolean) =>
  !edit ? "plan" : tool === "claude" ? "acceptEdits" : "";

const MODES: Record<ToolName, [string, string][]> = {
  claude: [
    ["plan", "Plan: reads and proposes, changes nothing"],
    ["acceptEdits", "Auto-edit: edits its copy, commands are declined"],
    ["", "Ask: edits and commands are declined"],
  ],
  codex: [
    ["plan", "Plan: reads and proposes, changes nothing"],
    ["", "Default: edits and runs commands in its copy"],
  ],
};

const modeName = (job: BacklogJob) =>
  (MODES[job.tool].find(([id]) => id === job.mode)?.[1] || "Plan:").split(
    ":",
  )[0];

type Choice = {
  key: keyof BacklogRule;
  label: string;
  words: [number, string][];
};
const percent = (n: number): [number, string] => [n, `${n}%`];
const CHOICES: Choice[] = [
  {
    key: "hours",
    label: "Start before the weekly reset",
    words: [6, 12, 24, 48, 72].map((n) => [n, `${n} hours`]),
  },
  {
    key: "below",
    label: "If the week is used below",
    words: [30, 40, 50, 60, 70, 80].map(percent),
  },
  {
    key: "stopAt",
    label: "Stop when any limit reaches",
    words: [50, 60, 70, 80, 90, 95].map(percent),
  },
  {
    key: "atOnce",
    label: "Jobs at once",
    words: [1, 2, 3].map((n) => [n, String(n)]),
  },
  {
    key: "perWeek",
    label: "Jobs per agent and week",
    words: [1, 2, 3, 5, 10, 20].map((n) => [n, String(n)]),
  },
  {
    key: "minutes",
    label: "Time per job",
    words: [
      [10, "10 min"],
      [20, "20 min"],
      [30, "30 min"],
      [60, "1 h"],
      [120, "2 h"],
    ],
  },
];

/** What came of a run, in words. */
export function runWords(run: BacklogRun) {
  if (run.result === "running") return "Working…";
  const result = { finished: "Finished", stopped: "Stopped", failed: "Failed" }[
    run.result
  ];
  return [
    result,
    run.files ? `${plural(run.files, "file")} changed` : "no files changed",
    run.declined ? `${plural(run.declined, "request")} declined` : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

const blank = (tool: ToolName, project: string): BacklogJob => ({
  id: "",
  name: "",
  project,
  tool,
  prompt: "",
  mode: "plan",
  weekly: false,
});

/**
 * Jobs that run on weekly usage that would be lost at the reset: the rule for
 * when they start, the list in order, and what ran. Off until turned on.
 */
export default function BacklogSection({
  tools,
  projects,
  onOpenChat,
}: {
  tools: Tool[];
  projects: Project[];
  onOpenChat?: (chatId: string) => void;
}) {
  const [backlog, setBacklog] = useState<Backlog>();
  const [draft, setDraft] = useState<BacklogJob>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");
  const [enabling, setEnabling] = useState(false);
  const [removing, setRemoving] = useState<BacklogJob>();
  const installed = tools.filter((t) => t.available).map((t) => t.name);
  const choices = projects.filter((p) => p.available);
  function load() {
    return api
      .Backlog()
      .then(setBacklog)
      .catch((e) => setError(errorText(e)));
  }
  useEffect(() => {
    void load();
    // Keep the reasons and results fresh while the page is open.
    const timer = window.setInterval(() => void load(), 15_000);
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
  const rule = backlog?.rule;
  const setRule = (change: Partial<BacklogRule>) =>
    rule && act("rule", () => api.SetBacklogRule({ ...rule, ...change }));
  const jobs = backlog?.jobs || [];
  const waiting = jobs.filter((job) => !job.done).length;

  const form = draft && (
    <form
      className="prompt-form schedule-form"
      onSubmit={(e) => {
        e.preventDefault();
        void act(draft.id || "new", () => api.SaveBacklogJob(draft)).then(
          (ok) => ok && setDraft(undefined),
        );
      }}
    >
      {!draft.id && (
        <label>
          <span>Start from</span>
          <select
            value={STARTERS.find((s) => s.prompt === draft.prompt)?.name || ""}
            onChange={(e) => {
              const starter = STARTERS.find((s) => s.name === e.target.value);
              if (starter)
                setDraft({
                  ...draft,
                  name: starter.name,
                  prompt: starter.prompt,
                  mode: modeFor(draft.tool, starter.edit),
                });
            }}
          >
            <option value="">Your own text</option>
            {STARTERS.map((starter) => (
              <option key={starter.name}>{starter.name}</option>
            ))}
          </select>
        </label>
      )}
      <label>
        <span>Name</span>
        <input
          value={draft.name}
          maxLength={80}
          onChange={(e) => setDraft({ ...draft, name: e.target.value })}
        />
      </label>
      <div className="schedule-fields">
        <label>
          <span>Project</span>
          <select
            value={draft.project}
            onChange={(e) => setDraft({ ...draft, project: e.target.value })}
          >
            {!choices.some((p) => p.path === draft.project) && (
              <option value={draft.project}>
                {basename(draft.project) || "Choose a project"}
              </option>
            )}
            {choices.map((p) => (
              <option key={p.path} value={p.path}>
                {p.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          <span>Agent</span>
          <select
            value={draft.tool}
            onChange={(e) => {
              const tool = e.target.value as ToolName;
              setDraft({
                ...draft,
                tool,
                mode: modeFor(tool, draft.mode !== "plan"),
              });
            }}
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
            {MODES[draft.tool].map(([id, label]) => (
              <option key={id} value={id}>
                {label}
              </option>
            ))}
          </select>
        </label>
        <label>
          <span>Runs</span>
          <select
            value={draft.weekly ? "weekly" : "once"}
            onChange={(e) =>
              setDraft({ ...draft, weekly: e.target.value === "weekly" })
            }
          >
            <option value="once">Once</option>
            <option value="weekly">Before every weekly reset</option>
          </select>
        </label>
      </div>
      <label>
        <span>What to do</span>
        <textarea
          value={draft.prompt}
          onChange={(e) => setDraft({ ...draft, prompt: e.target.value })}
        />
      </label>
      <div className="prompt-form-actions">
        <button
          type="button"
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
            !draft.prompt.trim() ||
            !draft.project
          }
        >
          {busy ? "Saving…" : "Save job"}
        </button>
      </div>
    </form>
  );

  return (
    <section aria-labelledby="settings-backlog">
      <h2 id="settings-backlog">Leftover usage</h2>
      <p className="setting-note">
        Weekly usage you don&apos;t spend is lost at the reset. ais can spend
        some of it on jobs you add here, each in its own copy of the project,
        for you to review. Nobody is there to answer, so what an agent asks for
        is declined and noted. Nothing is committed, pushed or merged.
      </p>
      <div className="setting-group">
        {!backlog && !error && <p className="setting-note">Reading…</p>}
        {rule && (
          <>
            <label className="setting-check">
              <input
                type="checkbox"
                role="switch"
                checked={rule.enabled}
                disabled={!!busy}
                onChange={() =>
                  rule.enabled
                    ? void setRule({ enabled: false })
                    : setEnabling(true)
                }
              />
              <span>Run jobs on leftover usage</span>
            </label>
            <div className="schedule-form backlog-rule">
              <div className="schedule-fields">
                {CHOICES.map(({ key, label, words }) => (
                  <label key={key}>
                    <span>{label}</span>
                    <select
                      value={Number(rule[key])}
                      disabled={!!busy}
                      onChange={(e) =>
                        void setRule({ [key]: Number(e.target.value) })
                      }
                    >
                      {words.map(([n, text]) => (
                        <option
                          key={n}
                          value={n}
                          disabled={
                            (key === "below" && n >= rule.stopAt) ||
                            (key === "stopAt" && n <= rule.below)
                          }
                        >
                          {text}
                        </option>
                      ))}
                    </select>
                  </label>
                ))}
              </div>
            </div>
            {rule.enabled &&
              backlog.holds.map((hold) => (
                <p key={hold.tool} className="setting-note backlog-hold">
                  <AgentMark tool={hold.tool} dot />
                  <span>
                    Not now: {hold.note} Checked{" "}
                    {when(hold.at, { inline: true })}.
                  </span>
                </p>
              ))}
          </>
        )}
        {error && (
          <p className="setting-note" role="alert">
            {error}
          </p>
        )}
      </div>

      {backlog && (
        <>
          <div className="settings-heading">
            <h3 id="backlog-jobs">Jobs, in this order</h3>
            <button
              className="button secondary"
              disabled={!!draft || !installed.length || !choices.length}
              onClick={() =>
                setDraft(
                  blank((installed[0] as ToolName) || "codex", choices[0].path),
                )
              }
            >
              <Icon name="plus" size={14} /> New job
            </button>
          </div>
          <div className="setting-group">
            {!jobs.length && !draft && (
              <p className="setting-note">No jobs yet.</p>
            )}
            {!!jobs.length && (
              <ol
                className="prompt-list backlog-list"
                aria-labelledby="backlog-jobs"
              >
                {jobs.map((job, index) =>
                  draft?.id === job.id ? (
                    <li key={job.id}>{form}</li>
                  ) : (
                    <li key={job.id}>
                      <div>
                        <strong>{job.name}</strong>
                        <span>
                          {basename(job.project)} · {toolLabel(job.tool)} ·{" "}
                          {modeName(job)} ·{" "}
                          {job.weekly
                            ? "every week"
                            : job.done
                              ? "done"
                              : "once"}
                        </span>
                        {job.note && (
                          <span className="schedule-miss">{job.note}</span>
                        )}
                      </div>
                      <div className="backlog-actions">
                        <button
                          className="text-button"
                          aria-label={`Move ${job.name} up`}
                          disabled={!!busy || !!draft || index === 0}
                          onClick={() =>
                            void act(job.id, () =>
                              api.MoveBacklogJob(job.id, index - 1),
                            )
                          }
                        >
                          Up
                        </button>
                        <button
                          className="text-button"
                          aria-label={`Move ${job.name} down`}
                          disabled={
                            !!busy || !!draft || index === jobs.length - 1
                          }
                          onClick={() =>
                            void act(job.id, () =>
                              api.MoveBacklogJob(job.id, index + 1),
                            )
                          }
                        >
                          Down
                        </button>
                        <button
                          className="text-button"
                          aria-label={`Run ${job.name} now`}
                          title="Run it now, as it would run on its own"
                          disabled={!!busy || !!draft}
                          onClick={() =>
                            void act(job.id, async () => {
                              const chat = await api.RunBacklogJob(job.id);
                              onOpenChat?.(chat.id);
                            })
                          }
                        >
                          {busy === job.id ? "Working…" : "Run now"}
                        </button>
                        <button
                          className="text-button"
                          aria-label={`Edit ${job.name}`}
                          title={
                            job.done
                              ? "Saving it puts it back in the queue"
                              : undefined
                          }
                          disabled={!!busy || !!draft}
                          onClick={() => setDraft({ ...job })}
                        >
                          {job.done ? "Queue again…" : "Edit"}
                        </button>
                        <button
                          className="text-button"
                          aria-label={`Remove ${job.name}`}
                          disabled={!!busy || !!draft}
                          onClick={() => setRemoving(job)}
                        >
                          Remove
                        </button>
                      </div>
                    </li>
                  ),
                )}
              </ol>
            )}
            {draft && !draft.id && form}
          </div>

          <div className="settings-heading">
            <h3 id="backlog-runs">What ran</h3>
          </div>
          <div className="setting-group">
            {!backlog.runs.length && (
              <p className="setting-note">Nothing yet.</p>
            )}
            {!!backlog.runs.length && (
              <ul className="prompt-list" aria-labelledby="backlog-runs">
                {backlog.runs.map((run) => (
                  <li key={run.chat}>
                    <div className="backlog-run">
                      <strong>{run.name}</strong>
                      <span>
                        {basename(run.project)} · {toolLabel(run.tool)} ·{" "}
                        {when(run.startedAt)}
                      </span>
                      <span
                        className={
                          run.result === "failed" || run.result === "stopped"
                            ? "schedule-miss"
                            : ""
                        }
                      >
                        {runWords(run)}
                      </span>
                      {run.note && <span>{run.note}</span>}
                      {run.reply && (
                        <span className="backlog-reply">{run.reply}</span>
                      )}
                    </div>
                    {onOpenChat && (
                      <button
                        className="text-button"
                        aria-label={`Open ${run.name}`}
                        onClick={() => onOpenChat(run.chat)}
                      >
                        Open
                      </button>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </div>
        </>
      )}
      {enabling && rule && (
        <ConfirmDialog
          title="Run jobs on leftover usage?"
          confirmLabel="Turn on"
          cancelLabel="Cancel"
          busy={!!busy}
          onCancel={() => setEnabling(false)}
          onConfirm={() =>
            void setRule({ enabled: true })?.then(() => setEnabling(false))
          }
        >
          <p>
            In the last {rule.hours} hours before an agent&apos;s weekly reset,
            if less than {rule.below}% of the week is used, ais will start that
            agent on its own: at most {plural(rule.perWeek, "job")} per week,{" "}
            {rule.minutes} minutes each, until any limit reaches {rule.stopAt}%.{" "}
            {waiting
              ? `${plural(waiting, "job")} ${waiting === 1 ? "is" : "are"} waiting.`
              : "No job is waiting yet."}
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
            void act(removing.id, () => api.DeleteBacklogJob(removing.id)).then(
              () => setRemoving(undefined),
            )
          }
        >
          <p>Conversations it already opened stay.</p>
        </ConfirmDialog>
      )}
    </section>
  );
}
