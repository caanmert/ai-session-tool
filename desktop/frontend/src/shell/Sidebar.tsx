import type { ReactNode, Ref } from "react";
import AgentMark from "../AgentMark";
import Icon, { type IconName } from "../Icon";
import {
  toolLabel,
  type AgentUsage,
  type ChatState,
  type Snapshot,
} from "../api";
import { resetClock, tightest } from "../usage/limits";
import OpenSessions, { busyChat } from "./OpenSessions";
import SectionToggle from "./SectionToggle";
import MachineSwitcher from "./MachineSwitcher";

/** The key a folded "Agents" section is remembered under. */
export const AGENTS_SECTION = "agents";

function NavItem({
  icon,
  label,
  current,
  count,
  attention,
  compact,
  onClick,
}: {
  icon: IconName;
  label: string;
  current?: boolean;
  count?: ReactNode;
  /** The count is something waiting for the user. */
  attention?: boolean;
  /** Icon only, for the narrow sidebar. Only counts that need you show. */
  compact?: boolean;
  onClick: () => void;
}) {
  if (compact)
    return (
      <button
        className="nav-item compact"
        aria-current={current ? "page" : undefined}
        aria-label={attention ? `${label}, ${count} need you` : label}
        title={label}
        onClick={onClick}
      >
        <Icon name={icon} size={18} />
        {attention && <b className="rail-badge">{count}</b>}
      </button>
    );
  return (
    <button
      className="nav-item"
      aria-current={current ? "page" : undefined}
      onClick={onClick}
    >
      <Icon name={icon} size={17} />
      <span>{label}</span>
      {count !== undefined && (
        <b className={attention ? "needs" : undefined}>{count}</b>
      )}
    </button>
  );
}

/** An agent's session and weekly use in a few words. */
function limitParts(agent: AgentUsage) {
  const worst = tightest(agent);
  if (!worst) return [];
  const parts: { text: string; level: string }[] = [];
  if (agent.blocked) {
    const reached =
      agent.limits.find((limit) => limit.level === "reached") || worst;
    const at = reached.resetsAt ? new Date(reached.resetsAt) : undefined;
    parts.push({
      text: at
        ? `Limit reached · resets ${resetClock(at, new Date())}`
        : "Limit reached",
      level: "reached",
    });
    return parts;
  }
  for (const [window, word] of [
    ["session", "Session"],
    ["weekly", "Week"],
  ]) {
    const limits = agent.limits.filter((limit) => limit.window === window);
    if (!limits.length) continue;
    const top = limits.reduce((a, b) => (b.percent > a.percent ? b : a));
    parts.push({
      text: `${word} ${Math.round(top.percent)}%`,
      level: top.level,
    });
  }
  if (!parts.length)
    parts.push({
      text: `${worst.label} ${Math.round(worst.percent)}%`,
      level: worst.level,
    });
  return parts;
}

export default function Sidebar({
  view,
  runNeeds = 0,
  snapshot,
  chats,
  activeChat,
  closingChat,
  newButton,
  canStart,
  rail = false,
  folded = [],
  onFold = () => {},
  switcher,
  onExpand,
  onNew,
  onHistory,
  onBoard,
  onIssues,
  usage,
  onUsage,
  onSelectChat,
  onCloseChat,
  onBesideChat,
  besideChat,
}: {
  view: "history" | "runs" | "settings" | "board" | "github" | "usage" | "chat";
  /** Terminal run tasks that want attention, counted on the Board item. */
  runNeeds?: number;
  snapshot?: Snapshot;
  chats: ChatState[];
  activeChat: string;
  closingChat: string;
  newButton: Ref<HTMLButtonElement>;
  canStart: boolean;
  /** The narrow sidebar: icons only, with names in tooltips. */
  rail?: boolean;
  /** Sections folded away, by key. */
  folded?: string[];
  onFold?: (key: string) => void;
  /** Which machine the window shows, once there is more than This Mac. */
  switcher?: Omit<Parameters<typeof MachineSwitcher>[0], "compact">;
  /** Widens the narrow sidebar. */
  onExpand?: () => void;
  // Destinations a machine may not offer are left out when absent.
  onNew?: () => void;
  onHistory: () => void;
  onBoard?: () => void;
  onIssues?: () => void;
  /** Each agent's plan limits, once read. */
  usage?: AgentUsage[];
  onUsage?: () => void;
  onSelectChat: (id: string) => void;
  onCloseChat: (id: string) => void;
  /** Opens a conversation beside the current one, on wide windows. */
  onBesideChat?: (id: string) => void;
  /** The conversation in the other pane. */
  besideChat?: string;
}) {
  const needsYou =
    chats.filter((chat) => chat.status === "waiting").length + runNeeds;
  // Three destinations. Usage and Settings sit in the top bar, Terminal runs
  // on the Board and Saved work on History, so the rest of the
  // sidebar is left to your open conversations.
  const nav: Parameters<typeof NavItem>[0][] = [
    ...(onBoard
      ? [
          {
            icon: "grid" as const,
            label: "Board",
            current: view === "board",
            count: needsYou || undefined,
            attention: needsYou > 0,
            onClick: onBoard,
          },
        ]
      : []),
    {
      icon: "message",
      label: "History",
      current: view === "history",
      count: rail ? undefined : (snapshot?.sessions.length ?? "—"),
      onClick: onHistory,
    },
    ...(onIssues
      ? [
          {
            icon: "issue" as const,
            label: "Issues & PRs",
            current: view === "github",
            onClick: onIssues,
          },
        ]
      : []),
  ];
  const tools = snapshot?.tools || [];
  if (rail)
    return (
      <aside className="sidebar rail" id="app-sidebar" aria-label="Workspace">
        {switcher && (
          <MachineSwitcher {...switcher} onExpand={onExpand} compact />
        )}
        {onNew && (
          <button
            ref={newButton}
            className="button primary new-task compact"
            aria-label="New task"
            title="New task (⌘N)"
            onClick={onNew}
            disabled={!canStart}
          >
            <Icon name="plus" size={18} />
          </button>
        )}
        <div className="sidebar-nav">
          {nav.map((item) => (
            <NavItem key={item.label} {...item} compact />
          ))}
        </div>
        <div className="sidebar-scroll">
          <div className="rail-agents" role="group" aria-label="Agents">
            {tools.map((tool) => {
              const limits = tool.available
                ? usage?.find((agent) => agent.tool === tool.name)
                : undefined;
              const parts = limits ? limitParts(limits) : [];
              const level = parts.some((part) => part.level === "reached")
                ? "reached"
                : parts.some((part) => part.level === "warning")
                  ? "warning"
                  : "";
              const state = tool.available
                ? parts.map((part) => part.text).join(", ") || "Installed"
                : "Not installed";
              if (!onUsage)
                return (
                  <span
                    key={tool.name}
                    className={`rail-agent ${level} ${tool.available ? "" : "missing"}`}
                    role="img"
                    aria-label={`${toolLabel(tool.name)}: ${state}`}
                    title={`${toolLabel(tool.name)} · ${state}`}
                  >
                    <AgentMark tool={tool.name} small />
                  </span>
                );
              return (
                <button
                  key={tool.name}
                  className={`rail-agent ${level} ${tool.available ? "" : "missing"}`}
                  aria-label={`${toolLabel(tool.name)}: ${state}. Open usage limits`}
                  title={`${toolLabel(tool.name)} · ${state}`}
                  onClick={onUsage}
                >
                  <AgentMark tool={tool.name} small />
                </button>
              );
            })}
          </div>
          {chats.length > 0 && (
            <OpenSessions
              chats={chats}
              active={activeChat}
              onSelect={onSelectChat}
              onClose={onCloseChat}
              closing={closingChat}
              compact
            />
          )}
        </div>
      </aside>
    );
  const agentsFolded = folded.includes(AGENTS_SECTION);
  return (
    <aside className="sidebar" id="app-sidebar" aria-label="Workspace">
      {switcher && <MachineSwitcher {...switcher} />}
      {onNew && (
        <button
          ref={newButton}
          className="button primary new-task"
          onClick={onNew}
          disabled={!canStart}
        >
          <Icon name="plus" size={16} />
          <span>New task</span>
          <kbd>⌘N</kbd>
        </button>
      )}
      <div className="sidebar-nav">
        {nav.map((item) => (
          <NavItem key={item.label} {...item} />
        ))}
      </div>
      <div className="sidebar-scroll">
        {chats.length > 0 && (
          <OpenSessions
            chats={chats}
            active={activeChat}
            onSelect={onSelectChat}
            onClose={onCloseChat}
            onBeside={onBesideChat}
            beside={besideChat}
            closing={closingChat}
            folded={folded}
            onFold={onFold}
          />
        )}
      </div>
      {/* The agents, at the foot: whether each is there, what it is doing
          and how much of its plan limits it has used. */}
      <div className="sidebar-agents">
        <SectionToggle
          label="Agents"
          folded={agentsFolded}
          count={tools.length}
          onToggle={() => onFold(AGENTS_SECTION)}
        />
        {!agentsFolded &&
          tools.map((tool) => {
            const mine = chats.filter((chat) => chat.tool === tool.name);
            const waiting = mine.filter((c) => c.status === "waiting").length;
            const running =
              mine.filter((c) => busyChat(c.status)).length - waiting;
            const limits = tool.available
              ? usage?.find((agent) => agent.tool === tool.name)
              : undefined;
            const parts = limits ? limitParts(limits) : [];
            const alert =
              parts.find((part) => part.level === "reached") ||
              parts.find((part) => part.level === "warning");
            return (
              <div
                className="agent-row"
                key={tool.name}
                title={tool.available ? tool.path : undefined}
              >
                <AgentMark tool={tool.name} dot />
                <span>{toolLabel(tool.name)}</span>
                {!tool.available ? (
                  <small className="missing">
                    <Icon name="alert" size={12} /> Not installed
                  </small>
                ) : alert && onUsage ? (
                  // Near or at a plan limit: that matters more than idle.
                  <button
                    className={`agent-limit ${alert.level}`}
                    aria-label={`${toolLabel(tool.name)}: ${alert.text}. Open usage limits`}
                    title="Usage"
                    onClick={onUsage}
                  >
                    {alert.text}
                  </button>
                ) : (
                  <small>
                    {running
                      ? `${running} running`
                      : waiting
                        ? `${waiting} waiting`
                        : "Available"}
                  </small>
                )}
              </div>
            );
          })}
      </div>
    </aside>
  );
}
