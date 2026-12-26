import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import RunDashboard from "./RunDashboard";
import ChatWorkspace, { chatBusy } from "./ChatWorkspace";
import { useNarrow } from "./ui/useNarrow";
import SavedWorkspace from "./SavedWorkspace";
import SinceYouLeft, { useSinceYouLeft } from "./shell/SinceYouLeft";
import NewRunDialog from "./board/NewRunDialog";
import { useAppearance } from "./Appearance";
import { storeDraft } from "./useChatDraft";
import { lastAgent, rememberAgent } from "./shell/lastAgent";
import Settings, { settingsSections } from "./settings/Settings";
import Board from "./board/Board";
import {
  runTaskColumn,
  useRunTasks,
  type BoardRunTask,
} from "./board/runTasks";
import IssuesPage from "./github/IssuesPage";
import UsagePage from "./usage/UsagePage";
import { useUsageLimits } from "./usage/limits";
import { isBoolean, isStringList, useStored } from "./ui/stored";
import { basename, plural } from "./ui/format";
import {
  HistoryBrowser,
  HistoryFilters,
  type HistoryProps,
} from "./history/HistoryView";
import { sidebarOrder } from "./chat/conversation";
import TopBar from "./shell/TopBar";
import Sidebar from "./shell/Sidebar";
import CommandPalette, { type Command } from "./shell/CommandPalette";
import {
  attentionChange,
  attentionNotices,
  wantedNotices,
} from "./shell/attention";
import Icon from "./Icon";
import FolderBrowser from "./shell/FolderBrowser";
import AgentMark from "./AgentMark";
import {
  api,
  errorText,
  toolLabel,
  type Preview,
  type Snapshot,
  type ToolName,
  type ChatState,
  type AnnotationChange,
  type AgentHealth,
  onNotificationOpen,
  onScheduleStarted,
  machineLabel,
  type Machine,
} from "./api";
import { LOCAL, can, currentMachine, onThisMac } from "./machine";

function boardSummary(chats: ChatState[], tasks: BoardRunTask[]) {
  if (!chats.length && !tasks.length)
    return "Open conversations appear here, grouped by state.";
  const count = (...statuses: string[]) =>
    chats.filter((chat) => statuses.includes(chat.status)).length;
  const runs = (column: string) =>
    tasks.filter((task) => runTaskColumn(task.status) === column).length;
  const queued = chats.filter((chat) => chat.limits?.waiting).length;
  return [
    `${count("waiting") + runs("needs")} need you`,
    `${count("running", "stopping") + runs("working")} running`,
    ...(queued ? [`${queued} queued`] : []),
    `${chats.length + tasks.length} open`,
  ].join(" · ");
}

/** "128 conversations from Claude Code and Codex, across 9 projects". */
function historySummary(snapshot?: Snapshot) {
  if (!snapshot) return "Every conversation, from every agent and project.";
  const sessions = snapshot.sessions;
  const agents = [...new Set(sessions.map((s) => s.tool))]
    .sort()
    .map((tool) => toolLabel(tool));
  const projects = new Set(sessions.map((s) => s.project || s.cwd)).size;
  if (!sessions.length) return "Conversations from your agents appear here.";
  return `${plural(sessions.length, "conversation")}${
    agents.length ? ` from ${agents.join(" and ")}` : ""
  }, across ${plural(projects, "project")}`;
}

type AgentChoice = ToolName | "both" | "pipeline";

/**
 * The agent for a new task, as a radio group: one row per choice, arrow keys
 * move the choice, and an agent that isn't installed can't be chosen.
 */
function AgentChoices({
  tools,
  chosen,
  both,
  disabled,
  onChoose,
}: {
  tools: Snapshot["tools"];
  chosen: AgentChoice;
  both: boolean;
  disabled: boolean;
  onChoose: (choice: AgentChoice) => void;
}) {
  const choices: { id: AgentChoice; enabled: boolean }[] = [
    ...(["codex", "claude"] as ToolName[]).map((name) => ({
      id: name as AgentChoice,
      enabled: tools.some((t) => t.name === name && t.available),
    })),
    ...(both
      ? [
          { id: "both" as AgentChoice, enabled: true },
          { id: "pipeline" as AgentChoice, enabled: true },
        ]
      : []),
  ];
  const group = useRef<HTMLDivElement>(null);
  function move(by: number) {
    const usable = choices.filter((choice) => choice.enabled);
    if (!usable.length) return;
    const at = usable.findIndex((choice) => choice.id === chosen);
    const next = usable[(at + by + usable.length) % usable.length];
    onChoose(next.id);
    group.current
      ?.querySelector<HTMLButtonElement>(`[data-choice="${next.id}"]`)
      ?.focus();
  }
  return (
    <div
      ref={group}
      className="agent-options"
      role="radiogroup"
      aria-labelledby="new-task-agent"
    >
      {choices.map(({ id, enabled }) => {
        const checked = chosen === id;
        return (
          <button
            key={id}
            type="button"
            role="radio"
            data-choice={id}
            aria-checked={checked}
            tabIndex={checked ? 0 : -1}
            className={`agent-option ${id === "both" || id === "pipeline" ? "compare" : ""} ${checked ? "selected" : ""}`}
            disabled={!enabled || disabled}
            onClick={() => onChoose(id)}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown" || e.key === "ArrowRight") move(1);
              else if (e.key === "ArrowUp" || e.key === "ArrowLeft") move(-1);
              else return;
              e.preventDefault();
            }}
          >
            {id === "both" || id === "pipeline" ? (
              <span className="compare-marks" aria-hidden="true">
                <AgentMark tool="claude" dot />
                <AgentMark tool="codex" dot />
              </span>
            ) : (
              <AgentMark tool={id} small />
            )}
            <span className="agent-option-text">
              <strong>
                {id === "both"
                  ? "Both, compared"
                  : id === "pipeline"
                    ? "Plan, build, review"
                    : toolLabel(id)}
              </strong>
              <small>
                {id === "both"
                  ? "Each in its own worktree"
                  : id === "pipeline"
                    ? "One plans, the other builds, then a review"
                    : enabled
                      ? "Installed"
                      : "Not installed"}
              </small>
            </span>
            <span className="radio-dot" aria-hidden="true" />
          </button>
        );
      })}
    </div>
  );
}

type SplitPair = { first: string; second: string };
const isSplitPair = (value: unknown): value is SplitPair | null =>
  value === null ||
  (typeof value === "object" &&
    typeof (value as SplitPair).first === "string" &&
    typeof (value as SplitPair).second === "string");

export default function App({
  machines = [],
  machine = LOCAL,
  onMachine,
  onMachinesChanged,
  openSettings,
  openChat: chatToOpen = "",
  onChatOpened,
  onChatElsewhere,
  onAttention,
}: {
  /** The other machines, for the switcher. */
  machines?: Machine[];
  /** The machine this app shows. */
  machine?: string;
  onMachine?: (id: string) => void;
  onMachinesChanged?: () => void;
  /** A Settings section to show, such as "machines", with a changing key. */
  openSettings?: { id: string; at: number };
  /** A conversation to open, from a clicked notification. */
  openChat?: string;
  onChatOpened?: () => void;
  /** Opens a conversation of another machine's, from a notification. */
  onChatElsewhere?: (machine: string, chatId: string) => void;
  /**
   * Hears how many conversations here wait for the user, for a Dock badge
   * that counts every machine; without it the app sets the badge itself.
   */
  onAttention?: (waiting: number, alert: boolean) => void;
} = {}) {
  // Another machine offers only some of the workspace; what it does not
  // offer is left out of the window.
  const local = onThisMac();
  // Read when the open conversations change, not a reason to recount.
  const attentionTo = useRef(onAttention);
  attentionTo.current = onAttention;
  const [snapshot, setSnapshot] = useState<Snapshot>();
  const [chats, setChats] = useState<ChatState[]>([]);
  // What changed in the open conversations while the window was away.
  const away = useSinceYouLeft(chats);
  const [showNewRun, setShowNewRun] = useState(false);
  const [activeChat, setActiveChat] = useState("");
  // The folder browser, for adding a project on another machine.
  const [browsing, setBrowsing] = useState(false);
  // Two conversations side by side. activeChat stays the focused one; split
  // names both panes, in order. Shown on wide windows while one of them is
  // the focused conversation.
  const [split, setSplit] = useStored<SplitPair | null>(
    "ais:split:v1",
    null,
    isSplitPair,
  );
  const wide = !useNarrow();
  const [project, setProject] = useState("");
  // The page behind any open conversation: History, Terminal runs or Settings.
  const [page, setPage] = useState<
    "history" | "runs" | "settings" | "board" | "github" | "usage"
  >(openSettings ? "settings" : "history");
  // Terminal run tasks on the board, read while it is open, so the page's
  // counts match its columns.
  // The board lists conversations on any machine, and runs where offered.
  const boardRuns = useRunTasks(page === "board" && can("ListRuns"));
  // Terminal runs are read only while the board is open.
  const runNeeds =
    page === "board"
      ? boardRuns.tasks.filter((task) => runTaskColumn(task.status) === "needs")
          .length
      : 0;
  // Layout choices, remembered on this Mac.
  const [rail, setRail] = useStored("ais:sidebar-rail:v1", false, isBoolean);
  const [folded, setFolded] = useStored<string[]>(
    "ais:sidebar-folded:v1",
    [],
    isStringList,
  );
  const fold = useCallback(
    (key: string) =>
      setFolded((keys) =>
        keys.includes(key) ? keys.filter((k) => k !== key) : [...keys, key],
      ),
    [setFolded],
  );
  const [detailsHidden, setDetailsHidden] = useStored(
    "ais:details-hidden:v1",
    false,
    isBoolean,
  );
  const usage = useUsageLimits(
    !!snapshot?.tools.some((tool) => tool.available) && can("UsageLimits"),
  );
  const showRuns = page === "runs";
  const otherPage = page !== "history";
  // Choosing another conversation while split replaces the focused pane.
  const lastActive = useRef(activeChat);
  useEffect(() => {
    const previous = lastActive.current;
    lastActive.current = activeChat;
    if (!split || !activeChat) return;
    if (activeChat === split.first || activeChat === split.second) return;
    if (previous === split.first) setSplit({ ...split, first: activeChat });
    else if (previous === split.second)
      setSplit({ ...split, second: activeChat });
    // Only when the focused conversation changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeChat]);
  const pair =
    split &&
    chats.some((chat) => chat.id === split.first) &&
    chats.some((chat) => chat.id === split.second)
      ? split
      : null;
  const splitShown =
    !!pair &&
    wide &&
    !otherPage &&
    (activeChat === pair.first || activeChat === pair.second);
  const besideChat = splitShown
    ? activeChat === pair!.first
      ? pair!.second
      : pair!.first
    : "";
  const setShowRuns = useCallback(
    (on: boolean) => setPage(on ? "runs" : "history"),
    [],
  );
  // The run task to show when the Terminal runs page is opened from the board.
  const [runFocus, setRunFocus] = useState<{
    run: string;
    task: string;
    at: number;
  }>();
  const appearance = useAppearance();
  // Whether each installed agent still accepts what ais sends it. Checked at
  // startup and on request; it never contacts a model.
  const [health, setHealth] = useState<AgentHealth[]>([]);
  const checkHealth = useCallback(() => {
    api
      .AgentHealth()
      .then(setHealth)
      .catch(() => setHealth([]));
  }, []);
  useEffect(() => {
    checkHealth();
  }, [checkHealth]);
  const incompatible = health.filter((item) => item.problem);
  const [tool, setTool] = useState("all");
  const [historyView, setHistoryView] = useState("all");
  const [historySort, setHistorySort] = useState("recent");
  const [query, setQuery] = useState("");
  const [searchKeys, setSearchKeys] = useState<Set<string> | null>(null);
  const [searching, setSearching] = useState(false);
  const [selectedKey, setSelectedKey] = useState("");
  const [preview, setPreview] = useState<Preview>();
  const [previewError, setPreviewError] = useState("");
  const [error, setError] = useState("");
  const [toast, setToast] = useState("");
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [showNew, setShowNew] = useState(false);
  const [showLibrary, setShowLibrary] = useState(false);
  // A Settings section chosen from ⌘K, scrolled to when Settings shows.
  const [settingsSection, setSettingsSection] = useState<
    { id: string; at: number } | undefined
  >(openSettings);
  const [closingChat, setClosingChat] = useState("");
  const closingOperation = useRef(false);
  const [newProject, setNewProject] = useState("");
  const [newTool, setNewTool] = useState<ToolName>("codex");
  const [newMessage, setNewMessage] = useState("");
  // Give the task to both agents, each in its own worktree, and compare.
  const [newCompare, setNewCompare] = useState(false);
  // Start the conversation in its own copy (Git worktree) of the project.
  const [newCopy, setNewCopy] = useState(false);
  // A guided task: one agent plans, the other builds, then a review.
  const [newPipeline, setNewPipeline] = useState(false);
  const [newPlanner, setNewPlanner] = useState<ToolName>("claude");
  // After the plan: one build by the other agent, or parallel parts.
  const [newSplit, setNewSplit] = useState(false);
  const searchInput = useRef<HTMLInputElement>(null);
  const [showPalette, setShowPalette] = useState(false);
  const sessionRows = useRef<HTMLDivElement>(null);
  const modal = useRef<HTMLDivElement>(null);
  const newButton = useRef<HTMLButtonElement>(null);
  const refreshSeq = useRef(0);
  const searchSeq = useRef(0);
  const operation = useRef(false);

  const refresh = useCallback(async () => {
    const seq = ++refreshSeq.current;
    setLoading(true);
    setError("");
    try {
      const next = await api.Refresh();
      if (seq === refreshSeq.current) setSnapshot(next);
    } catch (e) {
      if (seq === refreshSeq.current) setError(errorText(e));
    } finally {
      if (seq === refreshSeq.current) setLoading(false);
    }
  }, []);
  useEffect(() => {
    void refresh();
    return () => {
      refreshSeq.current++;
    };
  }, [refresh]);
  useEffect(() => {
    if (!can("ListChats")) return;
    let active = true;
    api
      .ListChats()
      .then((items) => {
        if (active)
          setChats((current) => [
            ...current,
            ...items.filter((item) => !current.some((s) => s.id === item.id)),
          ]);
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, []);
  const chatChanged = useCallback(
    (next: ChatState) => {
      setChats((items) =>
        items.map((item) => (item.id === next.id ? next : item)),
      );
      if (!chatBusy(next.status)) void refresh();
    },
    [refresh],
  );
  // Tell the Dock how many conversations are waiting for the user, and bounce
  // its icon when one starts waiting or a response ends in the background.
  const attention = useRef({ waiting: 0, busy: 0 });
  const seenStatuses = useRef(new Map<string, string>());
  useEffect(() => {
    const { now, update } = attentionChange(attention.current, chats);
    attention.current = now;
    // The Dock is a convenience; the sidebar shows the same state.
    if (update && attentionTo.current)
      attentionTo.current(update.count, update.alert);
    else if (update)
      api
        .SetAttention(update.count, update.alert && !document.hasFocus())
        .catch(() => {});
    // Banners only when nobody is looking at the app, and only if wanted.
    const { now: statuses, notices } = attentionNotices(
      seenStatuses.current,
      chats,
    );
    seenStatuses.current = statuses;
    if (!document.hasFocus())
      for (const notice of wantedNotices(notices).slice(0, 3))
        api.Notify(notice.title, notice.body, notice.chatId).catch(() => {});
  }, [chats]);
  // A clicked notification opens its conversation, reopening it if needed.
  const openFromBanner = useRef<(machine: string, chatId: string) => void>(
    () => {},
  );
  openFromBanner.current = (machine, chatId) => {
    // A conversation on a machine the window is not showing: show it first.
    if (machine !== currentMachine().id) {
      onChatElsewhere?.(machine, chatId);
      return;
    }
    setShowRuns(false);
    setPage("history");
    if (chats.some((chat) => chat.id === chatId)) setActiveChat(chatId);
    else
      api
        .ReopenChat(chatId)
        .then(openChat)
        .catch((e) => setError(errorText(e)));
  };
  useEffect(
    () =>
      onNotificationOpen((machine, chatId) =>
        openFromBanner.current(machine, chatId),
      ),
    [],
  );
  // A notification clicked while another machine was shown.
  useEffect(() => {
    if (!chatToOpen) return;
    openFromBanner.current(currentMachine().id, chatToOpen);
    onChatOpened?.();
    // Once, when the app is drawn for the machine.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  // A scheduled task opened a conversation: list it without switching to it,
  // and say so if nobody is looking.
  useEffect(
    () =>
      // Only the shown machine's tasks arrive here.
      onScheduleStarted((chat) => {
        setChats((items) =>
          items.some((item) => item.id === chat.id) ? items : [...items, chat],
        );
        // A scheduled run opens a conversation per part; one banner is enough.
        const first = !chat.limits || !!chat.backlog || chat.limits.part === 1;
        if (!document.hasFocus() && first)
          for (const notice of wantedNotices([
            {
              title: chat.limits ? chat.schedule || chat.title : chat.title,
              body: chat.backlog
                ? `Started on leftover usage with ${toolLabel(chat.tool)}`
                : `Scheduled task started with ${toolLabel(chat.tool)}`,
              chatId: chat.id,
              needsYou: false,
            },
          ]))
            api
              .Notify(notice.title, notice.body, notice.chatId)
              .catch(() => {});
      }),
    [],
  );
  function chatClosed(id: string) {
    setChats((items) => items.filter((item) => item.id !== id));
    // Closing one side of a split leaves the other.
    const other =
      split?.first === id
        ? split.second
        : split?.second === id
          ? split.first
          : "";
    if (other) setSplit(null);
    setActiveChat((current) => (current === id ? other : current));
  }
  function openBeside(id: string) {
    setShowRuns(false);
    if (!activeChat || activeChat === id) {
      setActiveChat(id);
      return;
    }
    setSplit({ first: activeChat, second: id });
    setActiveChat(id);
  }
  function closePane(id: string) {
    if (!split) return;
    const other = split.first === id ? split.second : split.first;
    setSplit(null);
    setActiveChat(other);
  }
  async function closeChat(id: string) {
    if (closingOperation.current) return;
    closingOperation.current = true;
    setClosingChat(id);
    try {
      await api.CloseChat(id);
      chatClosed(id);
    } catch (e) {
      setError(errorText(e));
    } finally {
      closingOperation.current = false;
      setClosingChat("");
    }
  }
  function openChat(chat: ChatState) {
    setShowRuns(false);
    setChats((items) =>
      items.some((item) => item.id === chat.id)
        ? items.map((item) => (item.id === chat.id ? chat : item))
        : [...items, chat],
    );
    setActiveChat(chat.id);
  }
  useEffect(() => {
    const seq = ++searchSeq.current;
    setSearchKeys(null);
    if (!query.trim() || !snapshot) {
      setSearching(false);
      return;
    }
    setSearching(true);
    const timer = setTimeout(() => {
      api
        .Search(query)
        .then((keys) => {
          if (seq === searchSeq.current) setSearchKeys(new Set(keys));
        })
        .catch((e) => {
          if (seq === searchSeq.current) {
            setError(errorText(e));
            setSearchKeys(new Set());
          }
        })
        .finally(() => {
          if (seq === searchSeq.current) setSearching(false);
        });
    }, 180);
    return () => {
      clearTimeout(timer);
      searchSeq.current++;
    };
  }, [query, snapshot]);

  const scopedSessions = useMemo(
    () =>
      (snapshot?.sessions || []).filter(
        (s) =>
          (!project || s.project === project) &&
          (tool === "all" || s.tool === tool) &&
          (!searchKeys || searchKeys.has(s.key)),
      ),
    [snapshot, project, tool, searchKeys],
  );
  const sessions = useMemo(() => {
    const items = scopedSessions.filter(
      (s) =>
        historyView === "all" || (historyView === "pinned" ? s.pinned : s.live),
    );
    return items.sort((a, b) => {
      if (historySort === "title")
        return a.title.localeCompare(b.title) || a.key.localeCompare(b.key);
      if (historySort === "recent" && !!a.pinned !== !!b.pinned)
        return a.pinned ? -1 : 1;
      const order = Date.parse(b.updatedAt) - Date.parse(a.updatedAt);
      return (
        (historySort === "oldest" ? -order : order) ||
        a.key.localeCompare(b.key)
      );
    });
  }, [scopedSessions, historyView, historySort]);
  const selected = sessions.find((s) => s.key === selectedKey) || sessions[0];
  const hasFilters = !!query || tool !== "all" || historyView !== "all";
  function clearFilters() {
    setQuery("");
    setTool("all");
    setHistoryView("all");
  }
  useEffect(() => {
    let active = true;
    setPreview(undefined);
    setPreviewError("");
    if (selected)
      api
        .Transcript(selected.key)
        .then((value) => {
          if (active) setPreview(value);
        })
        .catch((e) => {
          if (active) setPreviewError(errorText(e));
        });
    return () => {
      active = false;
    };
  }, [selected?.key, selected?.updatedAt]);
  const currentProject = snapshot?.projects.find((p) => p.path === project);
  const showHistory = useCallback(() => {
    setActiveChat("");
    setPage("history");
  }, []);

  // The agent to preselect for a project: the one last started there, if it is
  // still installed.
  const rememberedAgent = useCallback(
    (path: string) => {
      const tool = lastAgent(path);
      return snapshot?.tools.find((t) => t.available && t.name === tool)?.name;
    },
    [snapshot],
  );
  const openNew = useCallback(() => {
    const target =
      project ||
      selected?.project ||
      snapshot?.projects.find((p) => p.available)?.path ||
      "";
    setNewProject(target);
    setNewTool(
      rememberedAgent(target) ||
        snapshot?.tools.find((t) => t.available && t.name === selected?.tool)
          ?.name ||
        snapshot?.tools.find((t) => t.available)?.name ||
        "codex",
    );
    setError("");
    setShowNew(true);
  }, [project, selected, snapshot, rememberedAgent]);
  // Start a task from outside the dialog, such as from a GitHub issue: New
  // task opens with the text filled in, and nothing is sent until started.
  const startTaskFrom = useCallback(
    (target: string, text: string) => {
      setNewProject(target);
      setNewTool(
        rememberedAgent(target) ||
          snapshot?.tools.find((t) => t.available)?.name ||
          "codex",
      );
      setNewMessage(text);
      setError("");
      setShowNew(true);
    },
    [snapshot, rememberedAgent],
  );
  // Everything the command palette can jump to. Choosing a saved conversation
  // only shows it in History; it never starts or resumes an agent.
  const commands = useMemo<Command[]>(() => {
    const folder = (path: string) => basename(path);
    // Actions that need a method the machine may not offer.
    const needs: Record<string, string> = {
      new: "NewChat",
      runs: "ListRuns",
      board: "ListChats",
      github: "GitHubOverview",
      usage: "UsageLimits",
      saved: "ListSavedChats",
    };
    const all: Command[] = [
      {
        id: "new",
        group: "Actions",
        label: "New task",
        icon: "plus",
        shortcut: "⌘N",
        run: openNew,
      },
      {
        id: "history",
        group: "Actions",
        label: "History",
        icon: "message",
        run: showHistory,
      },
      {
        id: "runs",
        group: "Actions",
        label: "Terminal runs",
        icon: "branch",
        run: () => {
          setActiveChat("");
          setShowRuns(true);
        },
      },
      {
        id: "board",
        group: "Actions",
        label: "Agents board",
        icon: "grid",
        run: () => {
          setActiveChat("");
          setPage("board");
        },
      },
      {
        id: "github",
        group: "Actions",
        label: "Issues and pull requests",
        icon: "issue",
        run: () => {
          setActiveChat("");
          setPage("github");
        },
      },
      {
        id: "sidebar",
        group: "Actions",
        label: rail ? "Expand the sidebar" : "Narrow the sidebar",
        icon: "sidebar",
        run: () => setRail((on) => !on),
      },
      {
        id: "usage",
        group: "Actions",
        label: "Usage",
        icon: "gauge",
        run: () => {
          setActiveChat("");
          setPage("usage");
        },
      },
      {
        id: "settings",
        group: "Actions",
        label: "Settings",
        icon: "settings",
        run: () => {
          setActiveChat("");
          setPage("settings");
        },
      },
      ...settingsSections().map(([section, name]) => ({
        id: `settings-${section}`,
        group: "Actions",
        label: `Settings: ${name}`,
        icon: "settings" as const,
        run: () => {
          setActiveChat("");
          setPage("settings");
          setSettingsSection({ id: section, at: Date.now() });
        },
      })),
      {
        id: "saved",
        group: "Actions",
        label: "Saved work",
        icon: "folder",
        run: () => setShowLibrary(true),
      },
      ...(machines.length && onMachine
        ? [{ id: LOCAL, alias: "This Mac" }, ...machines]
            .filter((m) => m.id !== machine)
            .map((m): Command => ({
              id: `machine-${m.id}`,
              group: "Machines",
              label: `Show ${m.id === LOCAL ? "This Mac" : machineLabel(m)}`,
              icon: "globe",
              run: () => onMachine(m.id),
            }))
        : []),
      ...(wide && activeChat && !otherPage
        ? chats
            .filter((chat) => chat.id !== activeChat && chat.id !== besideChat)
            .map((chat): Command => ({
              id: `beside-${chat.id}`,
              group: "Side by side",
              label: `Open beside: ${chat.title || "New conversation"}`,
              hint: `${toolLabel(chat.tool)} · ${folder(chat.project)}`,
              icon: "columns",
              run: () => openBeside(chat.id),
            }))
        : []),
      ...(splitShown
        ? [
            {
              id: "split-focus-other",
              group: "Side by side",
              label: "Focus the other pane",
              icon: "columns",
              run: () => setActiveChat(besideChat),
            } as Command,
            {
              id: "split-close",
              group: "Side by side",
              label: "Close this pane",
              icon: "close",
              run: () => closePane(activeChat),
            } as Command,
          ]
        : []),
      ...chats.map((chat): Command => ({
        id: `open-${chat.id}`,
        group: "Open conversations",
        label: chat.title || "New conversation",
        hint: `${toolLabel(chat.tool)} · ${folder(chat.project)}`,
        icon: "message",
        run: () => {
          setShowRuns(false);
          setActiveChat(chat.id);
        },
      })),
      ...(snapshot?.projects || []).map((p): Command => ({
        id: `project-${p.path}`,
        group: "Projects",
        label: p.name || p.path,
        hint: p.path,
        icon: "folder",
        run: () => {
          showHistory();
          setProject(p.path);
          setQuery("");
        },
      })),
      ...(snapshot?.sessions || []).map((s): Command => ({
        id: `session-${s.key}`,
        group: "Conversations",
        label: s.title || "Untitled conversation",
        hint: `${toolLabel(s.tool)} · ${folder(s.project)}`,
        icon: "file",
        run: () => {
          showHistory();
          setProject("");
          setQuery("");
          setTool("all");
          setHistoryView("all");
          setSelectedKey(s.key);
        },
      })),
    ];
    return all.filter(
      (command) => !needs[command.id] || can(needs[command.id]),
    );
    // openBeside and closePane are new each render; they read split and
    // activeChat, which are listed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    machines,
    machine,
    onMachine,
    chats,
    snapshot,
    openNew,
    showHistory,
    setShowRuns,
    rail,
    setRail,
    wide,
    activeChat,
    besideChat,
    splitShown,
    otherPage,
    split,
  ]);
  // Search inside conversations: the app's own conversations open at the
  // matching message; saved sessions open in History.
  const [focus, setFocus] = useState<{
    chatId: string;
    id: string;
    at: number;
  }>();
  const searchConversations = useCallback(
    async (q: string): Promise<Command[]> => {
      const hits = await api.SearchMessages(q);
      return hits.map((hit): Command => {
        if (hit.kind === "chat")
          return {
            id: `found-chat-${hit.chatId}`,
            group: "Inside conversations",
            label: hit.title || "Conversation",
            hint: hit.tool ? toolLabel(hit.tool as ToolName) : "",
            snippet: hit.snippet,
            icon: "message",
            run: () => {
              const chatId = hit.chatId!;
              const show = () => {
                setShowRuns(false);
                setPage("history");
                setActiveChat(chatId);
                setFocus({ chatId, id: hit.messageId || "", at: Date.now() });
              };
              if (chats.some((chat) => chat.id === chatId)) show();
              else
                api
                  .ReopenChat(chatId)
                  .then((chat) => {
                    openChat(chat);
                    show();
                  })
                  .catch((e) => setError(errorText(e)));
            },
          };
        const session = snapshot?.sessions.find((s) => s.key === hit.key);
        return {
          id: `found-session-${hit.key}`,
          group: "Inside saved conversations",
          label: session?.title || hit.key || "Conversation",
          hint: session
            ? `${toolLabel(session.tool)} · ${basename(session.project)}`
            : "",
          snippet: hit.snippet,
          icon: "file",
          run: () => {
            showHistory();
            setProject("");
            setQuery("");
            setTool("all");
            setHistoryView("all");
            setSelectedKey(hit.key || "");
          },
        };
      });
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [chats, snapshot],
  );
  // App shortcuts. The listener is added once and reads the latest state, so
  // a key pressed right after the state changes, such as Cmd+N as soon as
  // projects load, is never handled with the state from before the change.
  const shortcuts = useRef<(event: KeyboardEvent) => void>(() => {});
  shortcuts.current = (event: KeyboardEvent) => {
    if (showLibrary || document.querySelector("dialog[open]")) return;
    if (
      (event.metaKey || event.ctrlKey) &&
      event.key.toLowerCase() === "k" &&
      !showNew
    ) {
      event.preventDefault();
      setShowPalette(true);
    }
    // Cmd+1..9 switches to the open conversation in that sidebar position.
    if (
      (event.metaKey || event.ctrlKey) &&
      !event.shiftKey &&
      !event.altKey &&
      /^[1-9]$/.test(event.key) &&
      !showNew
    ) {
      const target = sidebarOrder(chats).ordered[Number(event.key) - 1];
      if (target) {
        event.preventDefault();
        setPage("history");
        setActiveChat(target.id);
      }
    }
    if (
      (event.metaKey || event.ctrlKey) &&
      event.key.toLowerCase() === "b" &&
      !event.shiftKey &&
      !event.altKey &&
      !showNew
    ) {
      event.preventDefault();
      setRail((on) => !on);
    }
    if ((event.metaKey || event.ctrlKey) && event.key === "," && !showNew) {
      event.preventDefault();
      setActiveChat("");
      setPage("settings");
    }
    if (
      (event.metaKey || event.ctrlKey) &&
      event.key.toLowerCase() === "n" &&
      !showNew &&
      snapshot &&
      can("NewChat")
    ) {
      event.preventDefault();
      openNew();
    }
    if (event.key === "Escape" && showNew && !busy) {
      setShowNew(false);
      newButton.current?.focus();
    }
    if (event.key === "Tab" && showNew) {
      const items = modal.current?.querySelectorAll<HTMLElement>(
        'button:not(:disabled), select, textarea:not(:disabled), input:not(:disabled), [tabindex="0"]',
      );
      if (!items?.length) return;
      const first = items[0],
        last = items[items.length - 1];
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      }
      if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    }
  };
  useEffect(() => {
    const key = (event: KeyboardEvent) => shortcuts.current(event);
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, []);
  useEffect(() => {
    if (showNew)
      (
        modal.current?.querySelector<HTMLElement>("textarea") ??
        modal.current?.querySelector<HTMLElement>("button")
      )?.focus();
  }, [showNew]);

  // Rename, pin or tag the selected conversation. These notes belong to ais;
  // the agent's transcript is not touched and no agent is started.
  async function annotate(change: AnnotationChange) {
    if (!selected) return;
    setError("");
    try {
      setSnapshot(await api.AnnotateSession(selected.key, change));
    } catch (e) {
      setError(errorText(e));
    }
  }
  async function projectAdded(path: string) {
    setProject(path);
    setNewProject(path);
    setQuery("");
    await refresh();
  }
  async function pickProject() {
    if (operation.current) return;
    // Another machine's folders are listed in the window: the Mac's folder
    // dialog cannot look there.
    if (!can("PickProject")) {
      setBrowsing(true);
      return;
    }
    operation.current = true;
    setBusy(true);
    setError("");
    try {
      const path = await api.PickProject();
      if (path) await projectAdded(path);
    } catch (e) {
      setError(errorText(e));
    } finally {
      operation.current = false;
      setBusy(false);
    }
  }
  async function launch(fresh: boolean) {
    if (operation.current) return;
    if (!fresh && !selected) return;
    operation.current = true;
    setBusy(true);
    setError("");
    try {
      if (fresh && newPipeline) {
        const plan = await (newSplit
          ? api.StartSplitTask(newProject, newMessage.trim(), newPlanner)
          : api.StartPipeline(newProject, newMessage.trim(), newPlanner));
        setNewMessage("");
        setChats((items) =>
          items.some((item) => item.id === plan.id) ? items : [...items, plan],
        );
        setActiveChat(plan.id);
        setPage("history");
        setShowRuns(false);
        setShowNew(false);
        return;
      }
      if (fresh && newCompare) {
        const started = await api.StartComparison(
          newProject,
          newMessage.trim(),
        );
        setNewMessage("");
        setChats((items) => [
          ...items,
          ...started.chats.filter(
            (chat) => !items.some((item) => item.id === chat.id),
          ),
        ]);
        setActiveChat(started.chats[0]?.id || "");
        setPage("history");
        setShowNew(false);
        if (started.problem) setError(started.problem);
        return;
      }
      const live = fresh
        ? newCopy && can("NewChatInCopy")
          ? await api.NewChatInCopy(newProject, newTool)
          : await api.NewChat(newProject, newTool)
        : await api.ResumeChat(selected!.key);
      // A task typed in the dialog is sent before the conversation opens. If
      // sending fails, the text is kept as that conversation's draft.
      if (fresh) rememberAgent(newProject, newTool);
      const first = fresh ? newMessage.trim() : "";
      let unsent = "";
      if (first) {
        try {
          await api.SendChat(live.id, first);
        } catch (e) {
          unsent = storeDraft(live.id, first)
            ? `The conversation is open, but your message was not sent: ${errorText(e)} Your text is in the message box.`
            : `The conversation is open, but your message was not sent and could not be saved: ${errorText(e)}`;
        }
      }
      setNewMessage("");
      setChats((items) =>
        items.some((item) => item.id === live.id) ? items : [...items, live],
      );
      setActiveChat(live.id);
      setShowRuns(false);
      setShowNew(false);
      setToast("");
      if (unsent) setError(unsent);
    } catch (e) {
      setError(errorText(e));
    } finally {
      operation.current = false;
      setBusy(false);
    }
  }
  const canResume =
    can("ResumeChat") &&
    !!selected &&
    !!snapshot?.tools.find((t) => t.name === selected.tool && t.available) &&
    !!snapshot?.projects.find(
      (p) => p.path === selected.project && p.available,
    );
  // Comparing and planning with both agents run in work copies, which a
  // machine with an older ais may not offer.
  const bothAgents =
    can("StartComparison") &&
    !!snapshot &&
    snapshot.tools.filter((t) => t.available).length >= 2;
  const canStart =
    !!newProject &&
    !!snapshot?.projects.find((p) => p.path === newProject && p.available) &&
    (newCompare || newPipeline
      ? bothAgents && !!newMessage.trim()
      : !!snapshot?.tools.find((t) => t.name === newTool && t.available));

  const history: HistoryProps = {
    hidden: !!activeChat || otherPage,
    selected,
    sessions,
    loading,
    hasFilters,
    historyView,
    preview,
    busy,
    snapshot,
    setQuery,
    sessionRows,
    scopedSessions,
    canResume,
    tool,
    setSelectedKey,
    searchInput,
    searching,
    refresh,
    query,
    previewError,
    launch,
    clearFilters,
    annotate,
    setTool,
    setHistoryView,
    setHistorySort,
    project,
    pickProject,
    openNew,
    historySort,
    features: {
      resume: can("ResumeChat"),
      annotate: can("AnnotateSession"),
      start: can("NewChat"),
      chooseProject: can("PickProject") || can("AddProjectFolder"),
    },
  };
  const switcher =
    machines.length > 0 && onMachine
      ? {
          machines,
          machine,
          onMachine,
          onManage: () => {
            setActiveChat("");
            setPage("settings");
            setSettingsSection({ id: "machines", at: Date.now() });
          },
        }
      : undefined;

  return (
    <div className={`app-shell ${rail ? "rail" : ""}`}>
      <TopBar
        rail={rail}
        onToggleSidebar={() => setRail((on) => !on)}
        snapshot={snapshot}
        project={project}
        busy={busy}
        onProject={(path) => {
          showHistory();
          setProject(path);
          setQuery("");
        }}
        onAddProject={
          can("PickProject") || can("AddProjectFolder")
            ? () => void pickProject()
            : undefined
        }
        onSearch={() => setShowPalette(true)}
        usage={usage.overview?.agents}
        page={activeChat ? "" : page}
        onUsage={
          can("UsageLimits")
            ? () => {
                setActiveChat("");
                setPage("usage");
              }
            : undefined
        }
        onSettings={() => {
          setActiveChat("");
          setPage("settings");
        }}
        needs={
          chats.filter(
            (chat) => chat.status === "waiting" || chat.status === "error",
          ).length + runNeeds
        }
        onNeeds={() => {
          setActiveChat("");
          setPage("board");
        }}
      />
      <Sidebar
        view={otherPage ? page : activeChat ? "chat" : "history"}
        runNeeds={runNeeds}
        snapshot={snapshot}
        chats={chats}
        activeChat={otherPage ? "" : activeChat}
        closingChat={closingChat}
        newButton={newButton}
        canStart={!!snapshot && !busy}
        rail={rail}
        folded={folded}
        onFold={fold}
        switcher={switcher}
        onExpand={() => setRail(false)}
        onBoard={
          can("ListChats")
            ? () => {
                setActiveChat("");
                setPage("board");
              }
            : undefined
        }
        onIssues={
          can("GitHubOverview")
            ? () => {
                setActiveChat("");
                setPage("github");
              }
            : undefined
        }
        usage={usage.overview?.agents}
        onUsage={
          can("UsageLimits")
            ? () => {
                setActiveChat("");
                setPage("usage");
              }
            : undefined
        }
        onNew={can("NewChat") ? openNew : undefined}
        onHistory={showHistory}
        onSelectChat={(id) => {
          setShowRuns(false);
          setActiveChat(id);
        }}
        onCloseChat={(id) => void closeChat(id)}
        onBesideChat={wide && !otherPage ? openBeside : undefined}
        besideChat={besideChat}
      />
      <main
        className={`workspace ${activeChat ? "has-chat" : ""} ${showRuns ? "has-runs" : ""}`}
      >
        {!activeChat && (
          <header className="workspace-header">
            <div className="workspace-title">
              <h1>
                {page === "settings"
                  ? "Settings"
                  : page === "usage"
                    ? "Usage"
                    : page === "github"
                      ? "Issues and pull requests"
                      : page === "board"
                        ? "Board"
                        : showRuns
                          ? "Terminal runs"
                          : project
                            ? currentProject?.name || basename(project)
                            : "History"}
              </h1>
              <p title={project}>
                {page === "settings"
                  ? local
                    ? "Appearance, agents and shortcuts for this Mac."
                    : `Appearance for this Mac; agents and tasks on ${currentMachine().label}.`
                  : page === "usage"
                    ? "Each agent's plan limits and when they reset, and how much the agents worked in ais."
                    : page === "github"
                      ? "Open issues and pull requests on GitHub. Start a task from an issue."
                      : page === "board"
                        ? boardSummary(chats, boardRuns.tasks)
                        : showRuns
                          ? project ||
                            "Runs started with ais run in the terminal. Watch them and review their changes."
                          : project ||
                            (local
                              ? historySummary(snapshot)
                              : `${historySummary(snapshot)} · on ${currentMachine().label}`)}
              </p>
            </div>
            {page === "board" && can("ListRuns") && (
              <div className="workspace-actions">
                <button
                  className="button secondary"
                  onClick={() => setShowNewRun(true)}
                >
                  <Icon name="plus" size={15} />
                  New parallel run
                </button>
                <button
                  className="button secondary"
                  onClick={() => setShowRuns(true)}
                >
                  <Icon name="branch" size={15} />
                  Terminal runs
                </button>
              </div>
            )}
            {page === "history" && can("ListSavedChats") && (
              <button
                className="button secondary"
                onClick={() => setShowLibrary(true)}
              >
                <Icon name="folder" size={15} />
                Saved work
              </button>
            )}
          </header>
        )}
        <HistoryFilters {...history} />
        {incompatible.length > 0 && page !== "settings" && (
          <div className="notice error" role="alert">
            <span>
              {incompatible.map((item) => toolLabel(item.tool)).join(" and ")}{" "}
              may not work with this version of ais.
            </span>
            <button
              className="text-button"
              onClick={() => {
                setActiveChat("");
                setPage("settings");
                setSettingsSection({ id: "agents", at: Date.now() });
              }}
            >
              See details in Settings
            </button>
          </div>
        )}
        {error && !showNew && (
          <div className="notice error" role="alert">
            <span>{error}</span>
            <button
              className="icon-button"
              aria-label="Dismiss error"
              onClick={() => setError("")}
            >
              <Icon name="close" size={16} />
            </button>
          </div>
        )}
        {away.summary && (
          <SinceYouLeft
            {...away.summary}
            onOpen={(id) => {
              setShowRuns(false);
              setActiveChat(id);
            }}
            onDismiss={away.dismiss}
          />
        )}
        {toast && (
          <div className="notice success" role="status">
            <Icon name="check" />
            <span>{toast}</span>
            <button
              className="icon-button"
              aria-label="Dismiss notification"
              onClick={() => setToast("")}
            >
              <Icon name="close" size={16} />
            </button>
          </div>
        )}
        {!!snapshot?.warnings.length && (
          <details className="warnings">
            <summary>
              {snapshot.warnings.length}{" "}
              {snapshot.warnings.length === 1 ? "notice" : "notices"} about your
              session data
            </summary>
            {snapshot.warnings.map((w, i) => (
              <p key={i}>{w}</p>
            ))}
          </details>
        )}
        <div className={`chat-panes ${splitShown ? "split" : ""}`}>
          {chats.map((live) => (
            <ChatWorkspace
              key={live.id}
              chat={live}
              session={snapshot?.sessions.find(
                (s) => s.tool === live.tool && s.id === live.sessionId,
              )}
              active={
                (activeChat === live.id || besideChat === live.id) && !otherPage
              }
              focused={activeChat === live.id}
              pane={
                !splitShown
                  ? undefined
                  : live.id === pair!.first
                    ? "first"
                    : live.id === pair!.second
                      ? "second"
                      : undefined
              }
              onFocusPane={() => setActiveChat(live.id)}
              onClosePane={
                splitShown && (live.id === activeChat || live.id === besideChat)
                  ? () => closePane(live.id)
                  : undefined
              }
              reviewerAvailable={
                !!snapshot?.tools.some(
                  (t) => t.name !== live.tool && t.available,
                )
              }
              detailsHidden={detailsHidden}
              onDetailsHidden={setDetailsHidden}
              onOpen={openChat}
              onSelect={(id) => {
                void api
                  .ReopenChat(id)
                  .then(openChat)
                  .catch((e) => setError(errorText(e)));
              }}
              onState={chatChanged}
              onClosed={(ids) => ids.forEach(chatClosed)}
              focusMessage={
                focus?.chatId === live.id
                  ? { id: focus.id, at: focus.at }
                  : undefined
              }
            />
          ))}
        </div>
        {page === "board" && (
          <Board
            chats={chats}
            tools={snapshot?.tools || []}
            onOpen={(id) => {
              setPage("history");
              setActiveChat(id);
            }}
            onOpenRun={(run, task) => {
              setRunFocus({ run, task, at: Date.now() });
              setActiveChat("");
              setPage("runs");
            }}
            usage={usage.overview?.agents}
            runTasks={boardRuns}
            onUsage={() => setPage("usage")}
          />
        )}
        {page === "github" && (
          <IssuesPage
            projects={snapshot?.projects || []}
            project={project}
            onStartTask={startTaskFrom}
          />
        )}
        {page === "usage" && (
          <UsagePage
            agents={usage.overview?.agents}
            tools={snapshot?.tools || []}
            loading={usage.loading}
            error={usage.error}
            onRefresh={() => void usage.refresh(true)}
          />
        )}
        {page === "settings" && (
          <Settings
            appearance={appearance}
            tools={snapshot?.tools || []}
            health={health}
            checking={loading}
            projects={snapshot?.projects || []}
            project={project}
            onOpenChat={(chatId) =>
              openFromBanner.current(currentMachine().id, chatId)
            }
            focusSection={settingsSection}
            onMachinesChanged={onMachinesChanged}
            onCheck={() => {
              void refresh();
              checkHealth();
            }}
          />
        )}
        {showRuns && (
          <RunDashboard
            key={runFocus?.at || 0}
            focus={runFocus}
            project={project}
            projects={snapshot?.projects || []}
          />
        )}
        <HistoryBrowser {...history} />
      </main>
      {showPalette && (
        <CommandPalette
          commands={commands}
          search={searchConversations}
          onClose={() => setShowPalette(false)}
        />
      )}
      {showNewRun && (
        <NewRunDialog
          projects={snapshot?.projects || []}
          tools={snapshot?.tools || []}
          project={project}
          onClose={() => setShowNewRun(false)}
          onStarted={(_run, started, problem) => {
            setChats((items) => [
              ...items,
              ...started.filter(
                (chat) => !items.some((item) => item.id === chat.id),
              ),
            ]);
            setShowNewRun(false);
            if (problem) setError(problem);
          }}
        />
      )}
      {showLibrary && (
        <SavedWorkspace
          project={project}
          onClose={() => setShowLibrary(false)}
          onOpen={openChat}
        />
      )}
      {showNew && (
        // Clicking the scrim dismisses the dialog; Escape and Cancel do the same.
        // eslint-disable-next-line jsx-a11y/no-static-element-interactions
        <div
          className="modal-overlay"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget && !busy) {
              setShowNew(false);
              newButton.current?.focus();
            }
          }}
        >
          <div
            className="modal"
            ref={modal}
            role="dialog"
            aria-modal="true"
            aria-labelledby="new-session-title"
          >
            <button
              className="icon-button modal-close"
              aria-label="Close new task"
              disabled={busy}
              onClick={() => {
                setShowNew(false);
                newButton.current?.focus();
              }}
            >
              <Icon name="close" />
            </button>
            <h2 id="new-session-title">New task</h2>
            <p>
              Describe what you want done. It starts as a new conversation in
              the project and with the agent you choose.
            </p>
            <label className="field-label" htmlFor="new-message">
              Task
            </label>
            <textarea
              id="new-message"
              className="new-task-message"
              placeholder="For example: add retries to the checkout request and cover them with tests"
              value={newMessage}
              disabled={busy}
              onChange={(e) => setNewMessage(e.target.value)}
              onKeyDown={(e) => {
                // Enter adds a line here; Cmd+Enter starts the task.
                if (
                  e.key === "Enter" &&
                  (e.metaKey || e.ctrlKey) &&
                  canStart &&
                  !busy
                ) {
                  e.preventDefault();
                  void launch(true);
                }
              }}
            />
            <label className="field-label" htmlFor="new-project">
              Project
            </label>
            <div className="project-select">
              <select
                id="new-project"
                value={newProject}
                onChange={(e) => {
                  setNewProject(e.target.value);
                  const remembered = rememberedAgent(e.target.value);
                  if (remembered) setNewTool(remembered);
                }}
              >
                <option value="">Choose a project…</option>
                {snapshot?.projects.map((p) => (
                  <option key={p.path} value={p.path} disabled={!p.available}>
                    {p.name} — {p.path}
                  </option>
                ))}
              </select>
              <button
                className="button subtle"
                onClick={() => void pickProject()}
                disabled={busy}
              >
                Browse…
              </button>
            </div>
            <span className="field-label" id="new-task-agent">
              Agent
            </span>
            <AgentChoices
              tools={snapshot?.tools || []}
              chosen={newPipeline ? "pipeline" : newCompare ? "both" : newTool}
              both={bothAgents}
              disabled={busy}
              onChoose={(choice) => {
                setNewCompare(choice === "both");
                setNewPipeline(choice === "pipeline");
                if (choice !== "both" && choice !== "pipeline")
                  setNewTool(choice);
              }}
            />
            {newPipeline && (
              <label className="new-task-planner">
                <span>Plans</span>
                <select
                  value={newPlanner}
                  disabled={busy}
                  onChange={(e) => setNewPlanner(e.target.value as ToolName)}
                >
                  <option value="claude">
                    Claude Code plans, Codex builds
                  </option>
                  <option value="codex">Codex plans, Claude Code builds</option>
                </select>
              </label>
            )}
            {newPipeline && (
              <label className="new-task-planner">
                <span>Then</span>
                <select
                  value={newSplit ? "split" : "build"}
                  disabled={busy}
                  onChange={(e) => setNewSplit(e.target.value === "split")}
                >
                  <option value="build">Build it in one conversation</option>
                  <option value="split">Split it into parallel parts</option>
                </select>
              </label>
            )}
            {!newCompare && !newPipeline && can("NewChatInCopy") && (
              <label className="new-task-copy">
                <input
                  type="checkbox"
                  checked={newCopy}
                  disabled={busy}
                  onChange={(e) => setNewCopy(e.target.checked)}
                />
                <span>
                  Work in a separate copy
                  <small>
                    A Git worktree on a new branch from the last commit, so
                    other agents can work in the project at the same time. Bring
                    the changes back when you are ready.
                  </small>
                </span>
              </label>
            )}
            {snapshot?.tools.every((t) => !t.available) && (
              <p className="preview-note">
                Install Codex or Claude Code, then reopen ais. Run{" "}
                <code>ais setup</code> in your terminal for installation
                instructions.
              </p>
            )}
            {error && (
              <div className="notice error" role="alert">
                {error}
              </div>
            )}
            <p className="new-task-note">
              {newPipeline
                ? newMessage.trim()
                  ? newSplit
                    ? `${toolLabel(newPlanner)} splits the task into parts in Plan mode and changes nothing. You check the parts before they run in parallel, each in its own copy.`
                    : `${toolLabel(newPlanner)} starts planning in Plan mode and changes nothing. You read the plan before ${toolLabel(newPlanner === "claude" ? "codex" : "claude")} builds it, and every step waits for you.`
                  : "Describe the task to plan. The planner gets it first."
                : newCompare
                  ? newMessage.trim()
                    ? "Both agents start on this task, each in its own Git worktree and branch from the last commit. Uncommitted changes in the project are not included, and nothing reaches it until you choose a version."
                    : "Describe the task to compare. Both agents get the same text."
                  : newMessage.trim()
                    ? "The agent starts working as soon as you start the task."
                    : "Leave the task empty to open the conversation and write your message there. Nothing is sent until you do."}
            </p>
            <button
              className="button accent start-session"
              disabled={!canStart || busy}
              onClick={() => void launch(true)}
            >
              {busy
                ? "Starting…"
                : newPipeline
                  ? "Start planning"
                  : newCompare
                    ? "Start comparison"
                    : newMessage.trim()
                      ? "Start task"
                      : "Start in app"}
              {!busy && newMessage.trim() && <kbd>⌘⏎</kbd>}
              <Icon name="arrow" size={17} />
            </button>
          </div>
        </div>
      )}
      {browsing && (
        <FolderBrowser
          onCancel={() => setBrowsing(false)}
          onChosen={(path) => {
            setBrowsing(false);
            void projectAdded(path).catch((e) => setError(errorText(e)));
          }}
        />
      )}
    </div>
  );
}
