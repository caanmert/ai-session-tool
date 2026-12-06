import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  api,
  errorText,
  toolLabel,
  type Project,
  type Run,
  type RunStatus,
  type RunPatch,
} from "./api";
import DiffViewer from "./DiffViewer";
import "./runs.css";
import { when } from "./ui/format";
import { runTaskState } from "./board/runTasks";

type Props = {
  project: string;
  projects: Project[];
  /** A run task to show first, when arriving from the board. */
  focus?: { run: string; task: string };
};
export default function RunDashboard({ project, projects, focus }: Props) {
  const [runs, setRuns] = useState<Run[]>([]);
  // A focused run may belong to another project, so show all projects for it.
  const [scope, setScope] = useState(focus ? "" : project);
  const [runId, setRunId] = useState(focus?.run || "");
  const [task, setTask] = useState(focus?.task || "");
  const [file, setFile] = useState("");
  const [status, setStatus] = useState<RunStatus>();
  const [patch, setPatch] = useState<RunPatch & { context: string }>();
  const [error, setError] = useState("");
  const [statusError, setStatusError] = useState("");
  const [patchError, setPatchError] = useState("");
  const [loading, setLoading] = useState(true);
  const [patchLoading, setPatchLoading] = useState(false);
  const [revision, setRevision] = useState(0);
  const [stopTarget, setStopTarget] = useState<Run>();
  const [stopping, setStopping] = useState(false);
  const [copyNote, setCopyNote] = useState("");
  const stopOperation = useRef(false);
  const visible = runs.filter((run) => !scope || run.repository === scope);
  const selected = visible.find((run) => run.id === runId) || visible[0];
  const selectedTask =
    status && selected && status.id === selected.id
      ? status.tasks.find((item) => item.task.window === task) ||
        status.tasks[0]
      : undefined;
  const selectedFile = selectedTask?.files.some((item) => item.path === file)
    ? file
    : "";
  const patchContext = JSON.stringify([
    selected?.id,
    selectedTask?.task.window,
    selectedFile,
  ]);
  const displayedPatch = patch?.context === patchContext ? patch : undefined;

  useEffect(() => {
    let active = true;
    setLoading(true);
    api
      .ListRuns()
      .then((items) => {
        if (active) {
          setRuns(items);
          setError("");
        }
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [revision]);
  useEffect(() => {
    let active = true,
      timer: ReturnType<typeof setTimeout>;
    setStatus((current) =>
      current?.id === selected?.id ? current : undefined,
    );
    if (!selected) return;
    async function poll() {
      try {
        const next = await api.RunStatus(selected!.id);
        if (active) {
          setStatus(next);
          setStatusError("");
        }
      } catch (e) {
        if (active) setStatusError(errorText(e));
      }
      if (active) timer = setTimeout(() => void poll(), 5000);
    }
    void poll();
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [selected?.id, revision]);
  useEffect(() => {
    let active = true;
    setPatchError("");
    if (!selected || !selectedTask || selectedTask.error) {
      setPatch(undefined);
      setPatchLoading(false);
      return;
    }
    setPatchLoading(true);
    api
      .RunDiff(selected.id, selectedTask.task.window, selectedFile)
      .then((next) => {
        if (active) setPatch({ ...next, context: patchContext });
      })
      .catch((e) => {
        if (active) {
          setPatchError(errorText(e));
          setPatch(undefined);
        }
      })
      .finally(() => {
        if (active) setPatchLoading(false);
      });
    return () => {
      active = false;
    };
  }, [selected?.id, selectedTask, selectedFile, status]);
  function chooseRun(id: string) {
    setRunId(id);
    setTask("");
    setFile("");
    setPatch(undefined);
  }
  async function stop() {
    if (!stopTarget || stopOperation.current) return;
    stopOperation.current = true;
    setStopping(true);
    try {
      await api.StopRun(stopTarget.id);
      setStopTarget(undefined);
      setRevision((n) => n + 1);
    } catch (e) {
      setError(errorText(e));
    } finally {
      stopOperation.current = false;
      setStopping(false);
    }
  }
  return (
    <section className="runs-workspace" aria-label="Terminal runs">
      <div className="runs-toolbar">
        <label>
          Project{" "}
          <select
            aria-label="Run project filter"
            value={scope}
            onChange={(e) => setScope(e.target.value)}
          >
            <option value="">All projects</option>
            {[
              ...new Set([
                ...projects.map((p) => p.path),
                ...runs.map((run) => run.repository),
                ...(scope ? [scope] : []),
              ]),
            ]
              .sort()
              .map((path) => (
                <option key={path} value={path}>
                  {path}
                </option>
              ))}
          </select>
        </label>
        <span className="runs-refresh-note">
          Started with <code>ais run</code> in the terminal · updates every 5
          seconds
        </span>
        <button
          className="button subtle"
          disabled={loading}
          onClick={() => setRevision((n) => n + 1)}
        >
          Refresh now
        </button>
      </div>
      {(error || statusError) && (
        <div className="notice error" role="alert">
          {error || statusError}
        </div>
      )}
      <div className="runs-grid">
        <aside className="runs-list" aria-label="Saved runs">
          <div className="runs-heading">
            Saved runs <b>{visible.length}</b>
          </div>
          {loading && (
            <p role="status" className="runs-empty">
              Loading runs…
            </p>
          )}
          {!loading && !visible.length && (
            <div className="runs-empty">
              <h3>No runs yet</h3>
              <p>
                Runs you start with <code>ais run</code> in the terminal appear
                here. To run tasks in parallel in the app, use New parallel run
                on the Agents board.
              </p>
            </div>
          )}
          {visible.map((run) => (
            <button
              key={run.id}
              className={run.id === selected?.id ? "selected" : ""}
              aria-current={run.id === selected?.id ? "true" : undefined}
              onClick={() => chooseRun(run.id)}
            >
              <strong>
                {run.repository.split("/").filter(Boolean).at(-1)}
              </strong>
              <span>
                {toolLabel(run.tool)} · {run.tasks.length}{" "}
                {run.tasks.length === 1 ? "task" : "tasks"}
              </span>
              <time>{when(run.createdAt)}</time>
              <small>{run.id}</small>
            </button>
          ))}
        </aside>
        <div className="runs-detail">
          {selected ? (
            <>
              <header className="run-heading">
                <div>
                  <h2>{selected.id}</h2>
                  <p title={selected.repository}>{selected.repository}</p>
                </div>
                <button
                  className="button subtle"
                  onClick={() => setStopTarget(selected)}
                >
                  Stop run…
                </button>
              </header>
              <p className="run-scope">
                Changes since {selected.base.slice(0, 12)} · stopping preserves
                branches, worktrees and saved runs.
              </p>
              {status?.id === selected.id && status.warning && (
                <p className="runs-warning" role="status">
                  Pane inspection: {status.warning}. Git changes remain
                  available.
                </p>
              )}
              <div className="run-tasks" aria-label="Run tasks">
                {(status?.id === selected.id ? status.tasks : []).map(
                  (item) => (
                    <button
                      key={item.task.window}
                      className={
                        item.task.window === selectedTask?.task.window
                          ? "selected"
                          : ""
                      }
                      aria-pressed={
                        item.task.window === selectedTask?.task.window
                      }
                      onClick={() => {
                        setTask(item.task.window);
                        setFile("");
                        setPatch(undefined);
                      }}
                    >
                      <span className={`run-state ${item.state}`}>
                        {runTaskState(item)}
                        {item.signal ? ` · ${item.signal}` : ""}
                      </span>
                      <strong>{item.task.window}</strong>
                      <span className="task-prompt" title={item.task.prompt}>
                        {item.task.prompt}
                      </span>
                      <small>
                        {item.error
                          ? "Files unavailable"
                          : `${item.files.length} changed files`}
                      </small>
                      {item.attention && <em>Agent alert</em>}
                      {item.quiet && <em>No output for a while</em>}
                    </button>
                  ),
                )}
                {!status && (
                  <p className="runs-empty" role="status">
                    Reading task status…
                  </p>
                )}
              </div>
              {selectedTask && (
                <>
                  <div className="run-task-meta">
                    <div className="run-task-path">
                      <span title={selectedTask.task.path}>
                        {selectedTask.currentBranch || selectedTask.task.branch}{" "}
                        · {selectedTask.task.path}
                      </span>
                      <button
                        className="button subtle"
                        disabled={!selectedTask.pane}
                        title={
                          selectedTask.pane
                            ? "Copy a command to open this task in a new terminal"
                            : "No terminal pane is available"
                        }
                        onClick={() =>
                          void (async () => {
                            try {
                              const command = await api.RunAttachCommand(
                                selected.id,
                                selectedTask.task.window,
                              );
                              await navigator.clipboard.writeText(command);
                              setCopyNote(
                                `Terminal command copied for ${selectedTask.task.window}`,
                              );
                            } catch (e) {
                              setError(
                                `Could not copy the terminal command: ${errorText(e)}`,
                              );
                            }
                          })()
                        }
                      >
                        Copy terminal command
                      </button>
                    </div>
                    {copyNote && (
                      <small role="status">
                        {copyNote}. Paste it into a new terminal to answer the
                        agent.
                      </small>
                    )}
                    <small>
                      The state is the agent&apos;s process. An alert means the
                      agent signalled something; it may no longer be waiting.
                    </small>
                  </div>
                  {selectedTask.error ? (
                    <p className="runs-warning" role="alert">
                      {selectedTask.error}
                    </p>
                  ) : (
                    <div className="run-review-grid">
                      <aside
                        className="run-files"
                        aria-label="Task changed files"
                      >
                        <button
                          className={!selectedFile ? "selected" : ""}
                          onClick={() => setFile("")}
                        >
                          All changes
                        </button>
                        {selectedTask.files.map((change) => (
                          <button
                            key={change.path}
                            className={
                              selectedFile === change.path ? "selected" : ""
                            }
                            onClick={() => setFile(change.path)}
                          >
                            <span>{change.status}</span>
                            {change.path}
                          </button>
                        ))}
                      </aside>
                      <div className="run-patch" aria-busy={patchLoading}>
                        {patchError && (
                          <p className="runs-warning" role="alert">
                            {patchError}
                          </p>
                        )}
                        {displayedPatch?.truncated && (
                          <p className="runs-warning">
                            Preview shortened at 512 KiB. Select a file or use
                            ais run diff for the complete patch.
                          </p>
                        )}
                        {displayedPatch?.patch ? (
                          <DiffViewer
                            hideFiles
                            snapshot={{
                              files: [
                                {
                                  path: selectedFile || "All changes",
                                  patch: displayedPatch.patch,
                                },
                              ],
                            }}
                            selectedFile={selectedFile || "All changes"}
                            selectedLine={0}
                            onFile={() => {}}
                          />
                        ) : (
                          <p className="runs-empty" role="status">
                            {patchLoading
                              ? "Loading changes…"
                              : "No changes in this task."}
                          </p>
                        )}
                      </div>
                    </div>
                  )}
                </>
              )}
            </>
          ) : (
            !loading && (
              <div className="runs-empty">
                <h2>Independent tasks, one view</h2>
                <p>
                  Review saved runs here, including work from stopped agents.
                  Nothing is committed or merged automatically.
                </p>
              </div>
            )
          )}
        </div>
      </div>
      {stopTarget && (
        <RunDialog
          title="Stop this terminal run?"
          pending={stopping}
          onClose={() => setStopTarget(undefined)}
        >
          <p>
            This terminates the local agents in {stopTarget.id}. Branches,
            worktrees and saved changes remain. A daemon-backed agent may
            continue after its terminal exits.
          </p>
          {error && (
            <p className="runs-warning" role="alert">
              {error}
            </p>
          )}
          <footer>
            <button
              className="button subtle"
              disabled={stopping}
              onClick={() => setStopTarget(undefined)}
            >
              Keep running
            </button>
            <button
              className="button danger"
              disabled={stopping}
              onClick={() => void stop()}
            >
              {stopping ? "Stopping…" : "Stop agents"}
            </button>
          </footer>
        </RunDialog>
      )}
    </section>
  );
}

function RunDialog({
  title,
  pending,
  onClose,
  children,
}: {
  title: string;
  pending: boolean;
  onClose: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    const dialog = ref.current;
    dialog?.showModal();
    return () => {
      dialog?.close();
      previous?.focus();
    };
  }, []);
  return (
    <dialog
      ref={ref}
      className="run-dialog"
      aria-label={title}
      onCancel={(e) => {
        if (pending) e.preventDefault();
        else onClose();
      }}
    >
      <header>
        <h2>{title}</h2>
        <button
          className="icon-button"
          aria-label="Close run dialog"
          disabled={pending}
          onClick={onClose}
        >
          ×
        </button>
      </header>
      {children}
    </dialog>
  );
}
