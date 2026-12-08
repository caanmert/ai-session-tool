import { useState } from "react";
import AgentMark from "../AgentMark";
import Icon, { type IconName } from "../Icon";
import { conversationStatus, requestSummary } from "../chat/conversation";
import {
  runTaskColumn,
  runTaskState,
  useRunTasks,
  type BoardRunTask,
} from "./runTasks";
import {
  api,
  errorText,
  toolLabel,
  type AgentUsage,
  type ChatApproval,
  type ChatState,
  type Tool,
} from "../api";
import { resetClock, tightest } from "../usage/limits";
import RunSummary from "./RunSummary";
import { since } from "./since";

const projectName = (path: string) =>
  path.split("/").filter(Boolean).at(-1) || path;

/**
 * The agent's limit closest to running out, as a bar with its reset time. It
 * opens the Usage limits page. Nothing is shown when no limits were read, so
 * a missing figure never looks like 0%.
 */
function CapacityLimit({
  agent,
  onOpen,
}: {
  agent: AgentUsage;
  onOpen: () => void;
}) {
  const worst = tightest(agent);
  if (!worst) return null;
  const limit = agent.blocked
    ? agent.limits.find((item) => item.level === "reached") || worst
    : worst;
  const level = agent.blocked ? "reached" : limit.level;
  const percent = Math.round(limit.percent);
  const at = limit.resetsAt ? new Date(limit.resetsAt) : undefined;
  const resets = at ? ` · resets ${resetClock(at, new Date())}` : "";
  const what =
    limit.window === "session"
      ? "5-hour session"
      : limit.window === "weekly"
        ? "week"
        : limit.label;
  const text = agent.blocked
    ? `limit reached${resets}`
    : `${what} ${percent}%${resets}`;
  return (
    <button
      className={`capacity-limit ${level}`}
      aria-label={`${toolLabel(agent.tool)}: ${text}. Open usage limits`}
      title={`${limit.label}: ${percent}% used`}
      onClick={onOpen}
    >
      <span className={`usage-meter ${level}`} aria-hidden="true">
        <i style={{ width: `${Math.min(100, Math.max(0, limit.percent))}%` }} />
      </span>
      <span className="capacity-limit-text">{text}</span>
    </button>
  );
}

type Column = {
  id: string;
  title: string;
  icon: IconName;
  empty: string;
  chats: ChatState[];
  runs: BoardRunTask[];
};

/** A task of a parallel run. Its process state and whether it wants attention
 * are shown as two separate chips, never merged into one label. */
function RunTaskCard({
  task,
  onOpen,
}: {
  task: BoardRunTask;
  onOpen: (run: string, window: string) => void;
}) {
  const { run, status } = task;
  const files = status.files.length;
  return (
    <article
      className={`task-card run ${status.error ? "error" : ""}`}
      aria-label={`${status.task.prompt}, terminal run task`}
    >
      <header>
        <span className={`task-agent ${run.tool}`}>
          <AgentMark tool={run.tool} dot />
          {toolLabel(run.tool)} · terminal
        </span>
        <span title={run.repository}>{projectName(run.repository)}</span>
      </header>
      <h3>
        <button onClick={() => onOpen(run.id, status.task.window)}>
          {status.task.prompt}
        </button>
      </h3>
      <p className="task-chips">
        <span className="chip outline">{runTaskState(status)}</span>
        {status.attention && (
          <span className="chip status waiting">
            <Icon name="alert" size={12} /> Agent alert
          </span>
        )}
        {status.quiet && (
          <span className="chip status waiting">
            <Icon name="alert" size={12} /> Gone quiet
          </span>
        )}
      </p>
      {status.error ? (
        <p className="task-problem">
          <Icon name="alert" size={13} />
          {status.error}
        </p>
      ) : (
        <p className="task-note">
          {files
            ? `${files} changed ${files === 1 ? "file" : "files"} to review`
            : "No changed files yet"}
        </p>
      )}
    </article>
  );
}

/** Approve or deny in place. Requests with questions are answered in the
 * conversation, where the full context is visible. */
function InlineApproval({
  chat,
  approval,
  onOpen,
}: {
  chat: ChatState;
  approval: ChatApproval;
  onOpen: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function answer(allow: boolean) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await api.AnswerChat(chat.id, approval.id, allow, {});
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  }
  return (
    <div className="board-approval">
      <p className="board-approval-title">{approval.title}</p>
      {approval.plan && <p className="task-note">A plan is ready to review.</p>}
      {approval.detail && !approval.questions.length && !approval.plan && (
        <code title={requestSummary(approval.detail).text}>
          {requestSummary(approval.detail).text}
        </code>
      )}
      {error && <p role="alert">{error}</p>}
      {approval.questions.length || approval.plan ? (
        <button className="button secondary" onClick={onOpen}>
          {approval.plan ? "Review in conversation" : "Reply in conversation"}
        </button>
      ) : (
        <div className="board-actions">
          <button
            className="button primary"
            disabled={busy}
            onClick={() => void answer(true)}
          >
            Allow once
          </button>
          <button
            className="button secondary"
            disabled={busy}
            onClick={() => void answer(false)}
          >
            Deny
          </button>
        </div>
      )}
    </div>
  );
}

function TaskCard({
  chat,
  onOpen,
}: {
  chat: ChatState;
  onOpen: (id: string) => void;
}) {
  const title = chat.title || "New conversation";
  const open = () => onOpen(chat.id);
  return (
    <article
      className={`task-card ${chat.status}`}
      aria-label={`${title}, ${toolLabel(chat.tool)}`}
    >
      <header>
        <span className={`task-agent ${chat.tool}`}>
          <AgentMark tool={chat.tool} dot />
          {toolLabel(chat.tool)}
          <span className="task-project" title={chat.project}>
            · {projectName(chat.project)}
          </span>
        </span>
        <time dateTime={chat.updatedAt} title={chat.updatedAt}>
          {since(chat.updatedAt)}
        </time>
      </header>
      <h3>
        <button onClick={open}>{title}</button>
      </h3>
      <p className="task-chips">
        <span className={`chip status ${chat.status}`}>
          {conversationStatus(chat)}
        </span>
        {chat.copy?.run && (
          <span className="chip outline" title="A part of this parallel run">
            {chat.copy.run}
            {chat.limits?.part ? ` · ${chat.limits.part}` : ""}
          </span>
        )}
      </p>
      {chat.review && <p className="task-note">Independent review</p>}
      {chat.status === "waiting" &&
        (chat.approvals[0] ? (
          <InlineApproval
            // A new request replaces the card's state, including its error.
            key={chat.approvals[0].id}
            chat={chat}
            approval={chat.approvals[0]}
            onOpen={open}
          />
        ) : (
          <button className="button secondary" onClick={open}>
            Reply in conversation
          </button>
        ))}
      {(chat.status === "running" || chat.status === "stopping") &&
        chat.activeModel && (
          <p className="task-note">
            <code>{chat.activeModel}</code>
          </p>
        )}
      {chat.limits?.waiting && (
        <p className="task-note">
          {chat.limits.held || "Starts when another part of the run finishes."}
        </p>
      )}
      {chat.status === "error" && (
        <p className="task-problem">
          <Icon name="alert" size={13} />
          {chat.error || "The last response failed."}
        </p>
      )}
      {chat.status === "stopped" && (
        <p className="task-note">
          Stopped by you. Edits and the conversation are kept.
        </p>
      )}
      {chat.status === "idle" && !chat.limits?.waiting && (
        <p className="task-note">Ready for your next message.</p>
      )}
    </article>
  );
}

/**
 * Every open conversation across agents, grouped by what it needs. "Needs you"
 * comes first on purpose. Opening a card only shows the conversation.
 */
export default function Board({
  chats,
  tools,
  onOpen,
  onOpenRun,
  usage,
  onUsage = () => {},
  runTasks,
}: {
  chats: ChatState[];
  tools: Tool[];
  onOpen: (id: string) => void;
  /** Open a task of a terminal run on the Terminal runs page. */
  onOpenRun: (run: string, window: string) => void;
  /** Each agent's plan limits, once read. */
  usage?: AgentUsage[];
  onUsage?: () => void;
  /** Terminal run tasks, when the page reads them itself to count them. */
  runTasks?: ReturnType<typeof useRunTasks>;
}) {
  const own = useRunTasks(!runTasks);
  const runs = runTasks || own;
  // Parallel runs started in the app group their conversations by name.
  const runNames = [
    ...new Set(
      chats.flatMap((chat) => (chat.copy?.run ? [chat.copy.run] : [])),
    ),
  ].sort();
  // What the board shows: everything, one agent's work, or one run.
  const [filter, setFilter] = useState("");
  const [kind, value] = filter.split(":");
  const showRun = kind === "run" && runNames.includes(value) ? value : "";
  const showAgent =
    kind === "agent" && tools.some((tool) => tool.name === value) ? value : "";
  const shown = showRun
    ? chats.filter((chat) => chat.copy?.run === showRun)
    : showAgent
      ? chats.filter((chat) => chat.tool === showAgent)
      : chats;
  const inColumn = (column: string) =>
    showRun
      ? []
      : runs.tasks.filter(
          (task) =>
            runTaskColumn(task.status) === column &&
            (!showAgent || task.run.tool === showAgent),
        );
  const queued = (chat: ChatState) => !!chat.limits?.waiting;
  const columns: Column[] = [
    {
      id: "needs",
      title: "Needs you",
      icon: "alert",
      empty: "Nothing is waiting for you.",
      chats: shown.filter((c) => c.status === "waiting"),
      runs: inColumn("needs"),
    },
    {
      id: "working",
      title: "Running",
      icon: "refresh",
      empty: "Nothing is running.",
      chats: shown.filter(
        (c) => c.status === "running" || c.status === "stopping",
      ),
      runs: inColumn("working"),
    },
    {
      id: "queued",
      title: "Queued",
      icon: "clock",
      empty: "Parts of a run wait here for a free agent.",
      chats: shown.filter(queued),
      runs: [],
    },
    {
      id: "ready",
      title: "Done",
      icon: "check",
      empty: "Finished and stopped conversations appear here.",
      chats: shown.filter(
        (c) => ["idle", "stopped", "error"].includes(c.status) && !queued(c),
      ),
      runs: inColumn("ready"),
    },
  ];
  const tabs: [string, string][] = [
    ["", "All"],
    ...tools
      .filter((tool) => tool.available)
      .map((tool): [string, string] => [
        `agent:${tool.name}`,
        toolLabel(tool.name),
      ]),
    ...runNames.map((name): [string, string] => [
      `run:${name}`,
      `Run: ${name}`,
    ]),
  ];
  return (
    <div className="board" role="region" aria-label="Board">
      <div className="board-bar">
        <div className="capacity-row">
          {tools.map((tool) => {
            const mine = chats.filter((chat) => chat.tool === tool.name);
            const working =
              mine.filter(
                (c) => c.status === "running" || c.status === "stopping",
              ).length +
              runs.tasks.filter(
                (task) =>
                  task.run.tool === tool.name &&
                  runTaskColumn(task.status) === "working",
              ).length;
            const limits = tool.available
              ? usage?.find((agent) => agent.tool === tool.name)
              : undefined;
            return (
              <div className="capacity-card" key={tool.name}>
                <AgentMark tool={tool.name} dot />
                <strong>{toolLabel(tool.name)}</strong>
                {tool.available ? (
                  <small>{working} running</small>
                ) : (
                  <span className="capacity-state missing">
                    <Icon name="alert" size={12} /> Not installed
                  </span>
                )}
                {limits && <CapacityLimit agent={limits} onOpen={onUsage} />}
              </div>
            );
          })}
        </div>
        {tabs.length > 2 && (
          <div className="board-tabs" role="group" aria-label="Show">
            {tabs.map(([id, label]) => (
              <button
                key={id || "all"}
                type="button"
                aria-pressed={
                  (showRun
                    ? `run:${showRun}`
                    : showAgent
                      ? `agent:${showAgent}`
                      : "") === id
                }
                onClick={() => setFilter(id)}
              >
                {label}
              </button>
            ))}
          </div>
        )}
      </div>
      {showRun && (
        <RunSummary
          run={showRun}
          chats={shown}
          reviews={chats.filter(
            (chat) =>
              !!chat.review &&
              shown.some((part) => part.id === chat.review?.sourceId),
          )}
          onOpen={onOpen}
        />
      )}
      {runs.error && (
        <p className="board-note" role="status">
          Some terminal runs could not be read: {runs.error}
        </p>
      )}
      {/* Columns keep their width and scroll sideways in a narrow window, so
          the region must be focusable to scroll it from the keyboard. */}
      <div
        className="board-columns"
        // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
        tabIndex={0}
        aria-label="Conversations by state"
        role="group"
      >
        {columns.map((column) => (
          <section key={column.id} aria-labelledby={`board-${column.id}`}>
            <h2 id={`board-${column.id}`} className={column.id}>
              <Icon name={column.icon} size={15} />
              {column.title}
              <span>{column.chats.length + column.runs.length}</span>
            </h2>
            {column.chats.map((chat) => (
              <TaskCard key={chat.id} chat={chat} onOpen={onOpen} />
            ))}
            {column.runs.map((task) => (
              <RunTaskCard
                key={`${task.run.id}/${task.status.task.window}`}
                task={task}
                onOpen={onOpenRun}
              />
            ))}
            {!column.chats.length && !column.runs.length && (
              <p className="board-empty">{column.empty}</p>
            )}
          </section>
        ))}
      </div>
    </div>
  );
}
