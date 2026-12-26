import { useEffect, useRef, useState } from "react";
import {
  api,
  errorText,
  toolLabel,
  type ChatState,
  type Project,
  type RunLimits,
  type Tool,
  type ToolName,
} from "../api";
import { Dialog } from "../chat/GitDialogs";
import {
  DEFAULT_LIMITS,
  LimitFields,
  MAX_TASKS,
  TaskFields,
} from "./RunFields";

/**
 * Starts a parallel run: one conversation per task, each in its own copy of
 * the project from the last commit, grouped by the run's name, within limits
 * ais keeps: how many work at once, and each part's time and turns. Each task
 * is then reviewed and brought back on its own; nothing is merged.
 */
export default function NewRunDialog({
  projects,
  tools,
  project: initialProject = "",
  name: initialName = "",
  tasks: initialTasks,
  tool: initialTool,
  onStarted,
  onClose,
}: {
  projects: Project[];
  tools: Tool[];
  project?: string;
  /** Filled in from a split task's plan, to edit before starting. */
  name?: string;
  tasks?: string[];
  tool?: ToolName;
  /** The conversations that started; `problem` says what did not. */
  onStarted: (run: string, chats: ChatState[], problem: string) => void;
  onClose: () => void;
}) {
  const usable = projects.filter((item) => item.available);
  const agents = tools.filter((tool) => tool.available);
  const [name, setName] = useState(initialName);
  const [project, setProject] = useState(
    initialProject || usable[0]?.path || "",
  );
  const [tool, setTool] = useState<ToolName | "">(
    agents.find((agent) => agent.name === initialTool)?.name ||
      agents[0]?.name ||
      "",
  );
  const [tasks, setTasks] = useState(
    initialTasks?.length ? initialTasks.slice(0, MAX_TASKS) : ["", ""],
  );
  const [limits, setLimits] = useState<RunLimits>(DEFAULT_LIMITS);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const nameBox = useRef<HTMLInputElement>(null);
  useEffect(() => nameBox.current?.focus(), []);
  const written = tasks.map((task) => task.trim()).filter(Boolean);
  const ready =
    !busy && !!name.trim() && !!project && !!tool && !!written.length;

  async function start() {
    if (!ready || !tool) return;
    setBusy(true);
    setError("");
    try {
      const result = await api.StartParallelRun(
        project,
        tool,
        name,
        written,
        limits,
      );
      setBusy(false);
      onStarted(name.trim(), result.chats, result.problem || "");
    } catch (e) {
      setBusy(false);
      setError(errorText(e));
    }
  }

  return (
    <Dialog
      title="New parallel run"
      className="run-dialog"
      busy={busy}
      onClose={onClose}
    >
      {() => (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void start();
          }}
        >
          <p className="confirm-body">
            Each task gets its own conversation in its own copy of the project,
            from the last commit. Review and bring back each one when it’s done;
            nothing is merged for you.
          </p>
          <label className="git-field">
            <span>Run name</span>
            <input
              ref={nameBox}
              className="field"
              value={name}
              maxLength={60}
              disabled={busy}
              placeholder="checkout-retries"
              onChange={(e) => setName(e.target.value.replace(/\r?\n/g, " "))}
            />
          </label>
          <div className="run-dialog-row">
            <label className="git-field">
              <span>Project</span>
              <select
                className="field"
                value={project}
                disabled={busy}
                onChange={(e) => setProject(e.target.value)}
              >
                {usable.map((item) => (
                  <option key={item.path} value={item.path}>
                    {item.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="git-field">
              <span>Agent</span>
              <select
                className="field"
                value={tool}
                disabled={busy}
                onChange={(e) => setTool(e.target.value as ToolName)}
              >
                {agents.map((agent) => (
                  <option key={agent.name} value={agent.name}>
                    {toolLabel(agent.name)}
                  </option>
                ))}
              </select>
            </label>
          </div>
          <TaskFields tasks={tasks} onChange={setTasks} disabled={busy} />
          <LimitFields limits={limits} onChange={setLimits} disabled={busy} />
          {!agents.length && <p className="git-note">No agent is installed.</p>}
          {error && <p role="alert">{error}</p>}
          <div className="confirm-actions">
            <button
              type="button"
              className="button secondary"
              disabled={busy}
              onClick={onClose}
            >
              Cancel
            </button>
            <button type="submit" className="button primary" disabled={!ready}>
              {busy
                ? "Starting…"
                : !written.length
                  ? "Start tasks"
                  : `Start ${written.length} ${written.length === 1 ? "task" : "tasks"}`}
            </button>
          </div>
        </form>
      )}
    </Dialog>
  );
}
