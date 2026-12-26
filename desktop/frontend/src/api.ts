import { LOCAL, currentMachine } from "./machine";
export type ToolName = "codex" | "claude";
export type Session = {
  key: string;
  id: string;
  tool: ToolName;
  title: string;
  cwd: string;
  project: string;
  gitBranch?: string;
  updatedAt: string;
  model?: string;
  userTurns: number;
  assistantTurns: number;
  pinned?: boolean;
  tags?: string[];
  live?: { pid: number };
  usage: {
    input: number;
    output: number;
    cacheRead: number;
    cacheWrite: number;
  };
  /** USD at API list prices; absent when the usage cannot be priced. A
   * subscription is not billed this way. */
  cost?: number;
  /** Some usage has no known price and is left out of `cost`. */
  costPartial?: boolean;
};
export type Project = {
  path: string;
  name: string;
  sessions: number;
  available: boolean;
  recent: boolean;
};
/** Result of asking an installed agent for its version and whether it still
 * accepts the options ais uses. No model is contacted. */
export type AgentHealth = {
  tool: ToolName;
  version: string;
  /** A version known to work, offered when the installed one is not compatible. */
  tested: string;
  problem?: string;
  /** How to sign in, when the agent says it is not signed in there. */
  signIn?: string;
};
export type FolderListing = {
  path: string;
  /** Empty at the top of the file system. */
  parent: string;
  home: string;
  folders: { name: string; path: string; project: boolean }[];
  /** Only the first 500 folders are listed. */
  truncated: boolean;
};
export type AnnotationChange = {
  /** An empty title restores the agent's own title. */
  title?: string;
  pinned?: boolean;
  addTags?: string[];
  removeTags?: string[];
};
export type Tool = { name: ToolName; available: boolean; path: string };
export type AgentSkill = {
  name: string;
  description: string;
  /** The arguments it takes, when the agent says. */
  hint?: string;
  /** Where it comes from: repo, user, system (Codex). */
  scope?: string;
  path?: string;
};
export type SkillList = {
  tool: ToolName;
  skills: AgentSkill[];
  reason?: string;
};
export type GitHubLabel = { name: string; color: string; description: string };
/** Where a new issue would go. When reason is set, none can be created. */
export type GitHubIssueForm = {
  reason?: string;
  repository?: string;
  url?: string;
  labels: GitHubLabel[];
  /** Labels could not be read; an issue can still be created without them. */
  partial?: string;
};
export type GitHubIssueCreated = { number: number; url: string };
export type UsageLimit = {
  label: string;
  /** "session" or "weekly", when the agent says which. */
  window?: string;
  percent: number;
  resetsAt?: string;
  level: "normal" | "warning" | "reached";
};
export type AgentUsage = {
  tool: ToolName;
  plan?: string;
  limits: UsageLimit[];
  /** The agent says ordinary usage is not allowed right now. */
  blocked?: boolean;
  extraUsage?: "on" | "off";
  /** Where this week's usage went, when the agent reports it. */
  breakdown?: { label: string; percent: number }[];
  /** Free full resets Codex offers. Shown only; never used by ais. */
  resetCredits?: { available: number; nextExpiry?: string };
  /** Why no limits could be read. */
  reason?: string;
  readAt: string;
};
export type UsageOverview = { agents: AgentUsage[] };
export type Snapshot = {
  sessions: Session[];
  projects: Project[];
  tools: Tool[];
  warnings: string[];
};
export type Message = {
  role: "user" | "assistant";
  kind: "text" | "tool_use" | "tool_result" | "thinking";
  text?: string;
  toolName?: string;
  time?: string;
};
export type Preview = { messages: Message[]; truncated: boolean };
export type LiveSession = {
  id: string;
  tool: ToolName;
  project: string;
  key: string;
  exited: boolean;
  exitCode: number;
};
export type TerminalChunk = {
  data: string;
  cursor: number;
  lost: boolean;
  exited: boolean;
  exitCode: number;
};
export type ModelSettings = {
  model: string;
  effort: string;
  configured?: boolean;
};
export type ModelOption = {
  id: string;
  name: string;
  description: string;
  efforts: string[];
  defaultEffort: string;
};
export type ModelCatalog = {
  models: ModelOption[];
  defaultModel: string;
  defaultEffort: string;
};
/** An image attached to a message: its name and bytes in base64. */
export type ChatImage = { name: string; data: string };
/** One finished turn: how long it ran, and what the agent reported using. */
export type TurnStats = {
  ms: number;
  /** Tokens processed, cached input included; absent when not reported. */
  tokens?: number;
  /** Claude Code's estimate at API prices; not a subscription charge. */
  costUsd?: number;
};
/** What ais sent to the agent with one message. */
export type SentTurn = {
  tool: string;
  /** Where the agent worked; absent for a review, run in an empty folder. */
  folder?: string;
  review?: boolean;
  resumed?: boolean;
  /** ais chose the model; otherwise the agent used its own setting. */
  configured?: boolean;
  /** Empty with `configured`: the agent's default model. */
  model?: string;
  effort?: string;
  /** What the agent may do, in words. */
  permissions: string;
  webSearch?: string;
  /** Size of the message text sent. */
  bytes: number;
  /** The message as sent, when the conversation shows something else. */
  text?: string;
  /** A review's captured diff followed the text. */
  withDiff?: boolean;
  images?: { name: string; mediaType: string; bytes: number }[];
};
export type ChatMessage = {
  /** What was sent to the agent with a user's message; absent on older ones. */
  sent?: SentTurn;
  /** Names of images attached to a user message. */
  images?: string[];
  /** On the message that started a turn, once that turn has ended. */
  turn?: TurnStats;
  /** When the message first arrived (RFC 3339); absent on older saved messages. */
  at?: string;
  model?: string;
  id: string;
  role: string;
  kind: string;
  text: string;
  name?: string;
  status?: string;
  /** ais sent this on its own, such as a failed check. */
  auto?: boolean;
};
export type ChatQuestion = {
  id: string;
  text: string;
  options: string[];
  secret?: boolean;
};
/** A wider grant the agent itself offered for a request. */
export type ApprovalOption = { id: string; label: string; detail?: string };
export type ChatApproval = {
  id: string;
  title: string;
  detail: string;
  questions: ChatQuestion[];
  /** Offered next to "Allow once"; absent when the agent offers nothing wider. */
  options?: ApprovalOption[];
  /** The proposed plan, when the agent asks to leave plan mode. */
  plan?: string;
  /** The permission mode that approving the plan returns to, and what it does. */
  afterPlan?: string;
};
/** A permission mode the conversation's agent supports. */
export type ModeOption = { id: string; label: string; detail: string };
export type ReviewFile = { path: string; patch: string };
export type ReviewSnapshot = {
  root: string;
  base: string;
  hash: string;
  diff: string;
  files: ReviewFile[];
  warnings: string[];
  /** Every changed file, shown or not. */
  total?: number;
  /** A view that leaves changed files out; the warnings say which. */
  partial?: boolean;
};
export type ChangedFile = {
  path: string;
  /** M modified, A added, D deleted, ? untracked */
  status: string;
  added: number;
  removed: number;
  binary?: boolean;
};
export type CommitPlan = {
  branch: string;
  defaultBranch?: string;
  /** On the branch pull requests go into; a new branch is suggested. */
  onDefault: boolean;
  files: ChangedFile[];
  added: number;
  removed: number;
  truncated?: boolean;
  message: string;
  newBranch: string;
};
export type CommitRequest = {
  message: string;
  files: string[];
  newBranch?: string;
};
export type CommitResult = {
  commit: string;
  branch: string;
  subject: string;
  files: number;
};
export type PullRequestInfo = {
  number: number;
  url: string;
  title?: string;
  isDraft?: boolean;
};
/** When `reason` is set nothing can be done, and it says why. */
export type PullRequestPlan = {
  reason?: string;
  repository?: string;
  remote?: string;
  branch?: string;
  base?: string;
  commits: string[];
  unpushed: number;
  uncommitted: number;
  existing?: PullRequestInfo;
  title?: string;
  body?: string;
};
export type PullRequestRequest = {
  title: string;
  body: string;
  draft: boolean;
};
export type PullRequestResult = {
  number: number;
  url: string;
  created: boolean;
  pushed: number;
};
export type GitHubIssue = {
  number: number;
  title: string;
  url: string;
  author: string;
  labels: string[];
  /** A label's GitHub colour, by name. */
  labelColors?: Record<string, string>;
  updatedAt: string;
};
export type GitHubPull = {
  number: number;
  title: string;
  url: string;
  author: string;
  branch: string;
  isDraft: boolean;
  updatedAt: string;
  /** APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED or "". */
  review: string;
  /** passing, failing, running or "". */
  checks: string;
};
/** When `reason` is set nothing could be read, and it says why. */
export type GitHubOverview = {
  reason?: string;
  repository?: string;
  url?: string;
  issues: GitHubIssue[];
  pulls: GitHubPull[];
  /** One of the two lists could not be read. */
  partial?: string;
};
/** The copy of a project a conversation works in: a worktree on its own branch. */
export type WorkCopy = {
  project: string;
  base: string;
  branch: string;
  worktree: string;
  brought?: string;
  /** The parallel run this conversation is a task of, by name. */
  run?: string;
};
/** Bounds chosen for a parallel run; 0 is no limit. */
export type RunLimits = {
  /** Parts that work at once. */
  agents: number;
  /** Each part's working time, across its turns. */
  minutes: number;
  /** Messages each part takes, its task included. */
  turns: number;
};
/** One part's bounds and what it has used of them. */
export type PartLimits = {
  /** The part's place in the run, from 1. */
  part: number;
  agents?: number;
  minutes?: number;
  turns?: number;
  /** Working time used, in milliseconds. */
  worked?: number;
  /** Messages taken so far. */
  sent?: number;
  /** The part's task, while it waits for a free agent. */
  waiting?: string;
  /** Set when the part was stopped at its time limit. */
  timedOut?: boolean;
  /** Why a waiting part was not started on its own, such as a spending limit. */
  held?: string;
};
/** Stops for turns ais starts on its own, as % of any plan limit; 0 is off. */
export type SpendingLimits = { claude: number; codex: number };
/** One agent's setting for starting a usage window before work. */
export type WarmupAgent = {
  enabled: boolean;
  /** When you usually start, HH:MM on the machine's clock. */
  start: string;
  /** daily, weekdays, or one weekday: mon … sun. */
  days: string;
  /** The time last considered, and what came of it. */
  lastAt?: string;
  lastResult?: "sent" | "skipped" | "held" | "failed" | "missed";
  lastNote?: string;
  /** When the next message goes, while on. */
  next?: string;
  /** Set while a message is on its way. */
  sending?: boolean;
};
export type UsageWarmup = { claude: WarmupAgent; codex: WarmupAgent };
/** The parts a run started with, and what went wrong after the first. */
export type RunStart = { chats: ChatState[]; problem?: string };
/** A work copy as Settings lists it. */
export type WorkCopyInfo = {
  chatId: string;
  title: string;
  tool: ToolName;
  project: string;
  branch: string;
  worktree: string;
  run?: string;
  /** Whether its conversation is open in the app. */
  open: boolean;
  /** The agent is working; it can't be removed now. */
  busy: boolean;
  /** Its files in bytes, without Git's own data. */
  size: number;
  /** When a file in it last changed. */
  changedAt: string;
  /** Files that differ from where it started. */
  files: number;
  /** Changes that were not brought back: removing would lose them. */
  unbrought: boolean;
  problem?: string;
};
/** A reusable message; {project}, {branch} and {changed files} are filled in. */
export type SavedPrompt = { id: string; name: string; text: string };
/** A conversation continued with the other agent, and its drafted first message. */
export type HandOff = { chat: ChatState; prompt: string };
/** A conversation's part in a guided task. */
export type PipelineLink = {
  id: string;
  step: "plan" | "build";
  task: string;
  planner: ToolName;
  builder: ToolName;
  plan?: string;
  build?: string;
  planChat?: string;
  /** The planner splits the task into parallel parts. */
  split?: boolean;
  /** The parallel run a split task's parts were started as. */
  run?: string;
};
/** One part of a split task, ready to give to an agent. */
export type PlanPart = { title: string; prompt: string };
/** A guided task as it stands, worked out from its conversations. */
export type Pipeline = {
  id: string;
  task: string;
  project: string;
  planner: ToolName;
  builder: ToolName;
  planChat: string;
  buildChat?: string;
  reviewChat?: string;
  plan?: string;
  step:
    | "planning"
    | "unplanned"
    | "planned"
    | "building"
    | "built"
    | "reviewing"
    | "reviewed";
  findings?: number;
  /** Split tasks: the parts read from the plan and the run they started as. */
  split?: boolean;
  parts?: PlanPart[];
  run?: string;
};
/**
 * What agents and ais may do in a project without asking: run exactly these
 * commands, and get a failed check back at most `tries` times in a row.
 */
export type ProjectAutonomy = {
  project: string;
  commands: string[];
  check?: string;
  tries?: number;
};
/** When backlog jobs may start, and how much they may take. */
export type BacklogRule = {
  enabled: boolean;
  /** Hours before the weekly reset from which the first job may start. */
  hours: number;
  /** The weekly use, in percent, below which it starts. */
  below: number;
  /** The use of any limit, in percent, from which none starts. */
  stopAt: number;
  atOnce: number;
  perWeek: number;
  minutes: number;
};
/** A job that runs on leftover weekly usage, in its own copy. */
export type BacklogJob = {
  id: string;
  name: string;
  project: string;
  tool: ToolName;
  prompt: string;
  mode: string;
  /** Runs before every reset instead of once. */
  weekly: boolean;
  done?: boolean;
  /** Why it could not start. */
  note?: string;
};
export type BacklogRun = {
  job: string;
  name: string;
  project: string;
  tool: ToolName;
  chat: string;
  startedAt: string;
  endedAt?: string;
  result: "running" | "finished" | "stopped" | "failed";
  note?: string;
  files: number;
  /** The agent's requests that were turned down. */
  declined?: number;
  /** The start of the agent's last message. */
  reply?: string;
};
export type Backlog = {
  rule: BacklogRule;
  jobs: BacklogJob[];
  /** Why an agent's jobs are not starting now. */
  holds: { tool: ToolName; at: string; note: string }[];
  /** What ran, newest first. */
  runs: BacklogRun[];
};
/** Something an agent is asked at a set time while ais is open. */
export type Schedule = {
  id: string;
  name: string;
  project: string;
  tool: ToolName;
  /**
   * "" sends the prompt; "split" asks for its parts, which wait for approval;
   * "parts" runs `tasks` in parallel, each in a copy, within `limits`.
   */
  kind?: "" | "split" | "parts";
  prompt: string;
  tasks?: string[];
  limits?: RunLimits;
  /** "plan", or "" for the agent's default mode; parts may use acceptEdits. */
  mode: string;
  /** daily, weekdays, or one weekday: mon … sun. */
  days: string;
  /** Local time of day, HH:MM. */
  time: string;
  enabled: boolean;
  /** The scheduled time last considered, and what came of it. */
  lastAt?: string;
  lastResult?: "started" | "missed" | "skipped";
  lastNote?: string;
  lastChat?: string;
  /** When it runs next, while on. */
  next?: string;
};
/** One MCP server as the agent reports it. Never its command or URL. */
export type AgentServer = {
  name: string;
  state: "connected" | "failed" | "needs-auth" | "pending" | "off" | "unknown";
  /** The agent's own words for the state, or its error. */
  detail?: string;
  /** The server's tools, when the agent lists them (Codex). */
  tools?: string[];
  /** Tools left out of `tools`. */
  more?: number;
};
export type AgentTools = { tool: string; servers: AgentServer[] };
/** Turns added up: their count, time, reported tokens and cost estimate. */
export type UsageTotals = {
  turns: number;
  ms: number;
  tokens: number;
  costUsd: number;
};
/** The turns run in ais over a number of days, today included. */
export type UsageHistory = {
  /** Every day, oldest first, as YYYY-MM-DD in local time. */
  days: (UsageTotals & { day: string })[];
  /** By project folder, most time first. */
  projects: (UsageTotals & { key: string })[];
  /** By agent, most time first. */
  agents: (UsageTotals & { key: string })[];
  total: UsageTotals;
};
/** A command the project offers, such as a package script. */
export type ProjectCommand = {
  label: string;
  command: string;
  /** Where it was found, such as package.json or Makefile. */
  source: string;
};
/** The latest command run beside a conversation. */
export type ProjectRunState = {
  command: string;
  running: boolean;
  exitCode: number;
  output: string;
  shortened?: boolean;
  startedAt: string;
  endedAt?: string;
  stopped?: boolean;
};
/** An instructions file an agent reads for a project. */
export type InstructionFile = {
  agent: string;
  /** "project" (editable here) or "user" (shown, edited outside ais). */
  scope: string;
  name: string;
  path: string;
  exists: boolean;
  size: number;
  editable: boolean;
};
export type InstructionText = {
  name: string;
  text: string;
  exists: boolean;
  /** Changes with the content, so a save can tell the file changed meanwhile. */
  version: string;
};
/** A conversation whose text matches a search. */
export type MessageHit = {
  /** "chat" for a conversation in the app, "session" for a saved agent session. */
  kind: "chat" | "session";
  chatId?: string;
  messageId?: string;
  key?: string;
  title?: string;
  tool?: string;
  /** The matching passage, with matches between "\u0002" and "\u0003". */
  snippet: string;
};
export type Checkpoint = {
  id: string;
  /** The message it belongs to: the one that started a turn, or a restore's note. */
  messageId: string;
  commit: string;
  at: string;
  /** "turn" for before a turn, "restore" for before a restore or discard. */
  kind: string;
};
/** One file a restore changes back: "restore" earlier content or "remove" a new file. */
export type RestoreChange = { path: string; change: "restore" | "remove" };
export type GitHubComment = { author: string; body: string; createdAt: string };
export type GitHubIssueDetail = {
  number: number;
  title: string;
  body: string;
  url: string;
  state?: string;
  author?: string;
  labels?: { name: string; color: string }[];
  createdAt?: string;
  updatedAt?: string;
  /** The latest comments; commentCount says how many there are. */
  comments?: GitHubComment[];
  commentCount?: number;
  /** The description was cut to fit. */
  shortened?: boolean;
};
export type GitHubPullDetail = GitHubIssueDetail & {
  branch: string;
  base: string;
  isDraft: boolean;
  review: string;
  /** Each check, with state passing, failing, running or skipped. */
  checks: { name: string; state: string }[];
  additions: number;
  deletions: number;
  changedFiles: number;
};
export type ComparisonSide = {
  tool: ToolName;
  chatId: string;
  worktree: string;
  branch: string;
};
export type Comparison = {
  id: string;
  project: string;
  base: string;
  prompt: string;
  createdAt: string;
  sides: ComparisonSide[];
};
export type ComparisonStart = {
  comparison: Comparison;
  chats: ChatState[];
  /** A side could not start; its conversation is open to try again. */
  problem?: string;
};
export type ComparisonSideView = ComparisonSide & {
  status: string;
  changes: ChangeSummary;
};
export type ComparisonView = {
  id: string;
  project: string;
  base: string;
  prompt: string;
  sides: ComparisonSideView[];
};
export type ChangeSummary = {
  available: boolean;
  reason?: string;
  files: ChangedFile[];
  added: number;
  removed: number;
  truncated?: boolean;
  /** The checked-out branch; absent when HEAD is detached. */
  branch?: string;
};
export type ReviewFinding = {
  id: string;
  priority: string;
  file: string;
  line: number;
  title: string;
  body: string;
  sent: boolean;
};
export type ReviewState = {
  sourceId: string;
  snapshot: ReviewSnapshot;
  summary: string;
  findings: ReviewFinding[];
  complete: boolean;
};
export type ReviewDraft = {
  settings?: ModelSettings;
  id: string;
  sourceId: string;
  tool: ToolName;
  snapshot: ReviewSnapshot;
  created: string;
};
export type ChatState = {
  /** Codex's web search here: "" for Codex's own setting, or disabled, cached or live. */
  webSearch?: string;
  /** The files before each turn and each restore, so a turn can be undone. */
  checkpoints?: Checkpoint[];
  /** How full the context is after the latest response, as the agent reported it. */
  context?: { used: number; window?: number };
  /** Set on both conversations of a comparison. */
  comparison?: string;
  /** Permission mode for the next message; "" is the agent's normal asking. */
  mode?: string;
  /** Why the conversation is not in the mode that was chosen. */
  modeNotice?: string;
  settings?: ModelSettings;
  reviewerSettings?: ModelSettings;
  activeModel?: string;
  id: string;
  tool: ToolName;
  project: string;
  sessionId: string;
  sourceKey: string;
  title: string;
  status: string;
  error: string;
  messages: ChatMessage[];
  approvals: ChatApproval[];
  /** The conversation this one continues, with the other agent. */
  handedFrom?: string;
  /** Conversations that continue this one with the other agent. */
  handedTo?: string[];
  /** The conversation this one continues with the same agent, afresh. */
  continuedFrom?: string;
  /** Conversations that continue this one with the same agent. */
  continuedIn?: string[];
  /** The scheduled task that opened this conversation. */
  schedule?: string;
  /** The backlog job that opened this conversation. */
  backlog?: { job: string; name: string; declined?: number };
  /** Ties the conversation to a guided task: plan, build, review. */
  pipeline?: PipelineLink;
  /** Set when the conversation works in its own copy of the project. */
  copy?: WorkCopy;
  /** Bounds of a part of a parallel run. */
  limits?: PartLimits;
  review?: ReviewState;
  updatedAt: string;
  shortened: boolean;
  /** Older messages this read left out; ChatEarlier loads them. */
  earlier?: number;
  closed?: boolean;
  version: number;
};
/**
 * `state` is null when nothing changed. When `partial` is set,
 * `state.messages` holds only the messages changed since the caller's version;
 * `first` and `count` describe the complete list. See chatUpdates.ts.
 */
export type ChatUpdate = {
  version: number;
  state: ChatState | null;
  partial?: boolean;
  first?: string;
  count?: number;
};
/** Older messages of a conversation, and how many come before them. */
export type ChatPage = { messages: ChatMessage[]; earlier: number };
export type RunTask = {
  prompt: string;
  branch: string;
  path: string;
  window: string;
};
export type Run = {
  id: string;
  tool: ToolName;
  repository: string;
  base: string;
  createdAt: string;
  notifications: boolean;
  tasks: RunTask[];
};
export type RunTaskStatus = {
  task: RunTask;
  state: string;
  pane?: string;
  exitCode?: number;
  signal?: string;
  attention: boolean;
  quiet: boolean;
  currentBranch?: string;
  files: { status: string; path: string }[];
  error?: string;
};
export type RunStatus = {
  id: string;
  base: string;
  tasks: RunTaskStatus[];
  warning?: string;
};
export type RunPatch = { patch: string; truncated: boolean };
export type ChatSummary = {
  id: string;
  tool: ToolName;
  project: string;
  title: string;
  status: string;
  updatedAt: string;
  closed: boolean;
  isReview: boolean;
  complete: boolean;
  findingCount: number;
  sentCount: number;
  fileCount: number;
};
export interface Backend {
  SetAppearance(theme: "light" | "dark"): Promise<void>;
  /** Dock badge with the number of conversations waiting; `alert` bounces the icon. */
  SetAttention(count: number, alert: boolean): Promise<void>;
  /** Posts a notification banner. macOS asks for permission the first time. */
  /** Posts a banner; clicking it opens the conversation chatId names. */
  Notify(title: string, body: string, chatId: string): Promise<void>;
  AgentHealth(): Promise<AgentHealth[]>;
  /** Opens the conversation's project folder in Finder. */
  RevealProject(id: string): Promise<void>;
  ChatModels(
    id: string,
    reviewer: boolean,
    refresh: boolean,
  ): Promise<ModelCatalog>;
  SetChatSettings(
    id: string,
    settings: ModelSettings,
    reviewer: boolean,
  ): Promise<void>;
  NewChat(project: string, tool: ToolName): Promise<ChatState>;
  ResumeChat(key: string): Promise<ChatState>;
  ListChats(): Promise<ChatState[]>;
  ListSavedChats(): Promise<ChatSummary[]>;
  ReopenChat(id: string): Promise<ChatState>;
  ReadChat(id: string, version: number): Promise<ChatUpdate>;
  ChatEarlier(id: string, before: string, limit: number): Promise<ChatPage>;
  /** The other program holding a Codex conversation open; "" when none. */
  CodexHolder(chatId: string): Promise<string>;
  SendChat(id: string, text: string): Promise<void>;
  SendChatWithImages(
    id: string,
    text: string,
    images: ChatImage[],
  ): Promise<void>;
  StopChat(id: string): Promise<void>;
  CloseChat(id: string): Promise<void>;
  AnswerChat(
    id: string,
    request: string,
    allow: boolean,
    answers: Record<string, string>,
  ): Promise<void>;
  /** Paths of files the user chose to mention, relative to the project when inside it. */
  PickFiles(id: string): Promise<string[]>;
  /** Files in the conversation's project matching a query, best first. */
  ProjectFiles(id: string, query: string): Promise<string[]>;
  ChatModes(id: string): Promise<ModeOption[]>;
  SetChatMode(id: string, mode: string): Promise<void>;
  /** Allow a request using a wider grant the agent offered for it. */
  AnswerChatOption(id: string, request: string, option: string): Promise<void>;
  PrepareReview(id: string): Promise<ReviewDraft>;
  ChatChanges(id: string): Promise<ChangeSummary>;
  CommitPlan(id: string): Promise<CommitPlan>;
  /** A local commit of the chosen files. Nothing is pushed. */
  Commit(id: string, request: CommitRequest): Promise<CommitResult>;
  PullRequestPlan(id: string): Promise<PullRequestPlan>;
  CreatePullRequest(
    id: string,
    request: PullRequestRequest,
  ): Promise<PullRequestResult>;
  /** Opens an https link in the default browser. */
  OpenURL(link: string): Promise<void>;
  /** The same task for both agents, each in its own worktree and branch. */
  StartComparison(project: string, text: string): Promise<ComparisonStart>;
  ComparisonOverview(id: string): Promise<ComparisonView>;
  ComparisonDiff(id: string, tool: string): Promise<ReviewSnapshot>;
  /** Copies one side's changes into the project. Nothing is committed. */
  UseComparisonSide(id: string, tool: string): Promise<string[]>;
  /** Deletes both worktrees and branches, and closes both conversations. */
  RemoveComparison(id: string): Promise<void>;
  /** Each agent's plan limits. A read from the last minute is reused unless refresh is set. */
  UsageLimits(refresh: boolean): Promise<UsageOverview>;
  /** An agent's skills in a project. Starts no model turn. */
  AgentSkills(
    tool: string,
    project: string,
    refresh: boolean,
  ): Promise<SkillList>;
  /** Codex's web search for a conversation, from its next message. */
  SetChatWebSearch(id: string, mode: string): Promise<void>;
  /** Reads where a new issue would go and its labels. Only reads. */
  GitHubIssueForm(project: string): Promise<GitHubIssueForm>;
  /** Creates an issue through the GitHub CLI, after the user confirms. */
  CreateGitHubIssue(
    project: string,
    title: string,
    body: string,
    labels: string[],
  ): Promise<GitHubIssueCreated>;
  /** A project's open issues and pull requests, read with the GitHub CLI. */
  GitHubOverview(project: string): Promise<GitHubOverview>;
  GitHubIssue(project: string, number: number): Promise<GitHubIssueDetail>;
  /** Starts a conversation in a new copy (Git worktree) of the project. */
  NewChatInCopy(project: string, tool: ToolName): Promise<ChatState>;
  /**
   * Starts a parallel run: one part per task, each in its own copy, within
   * the limits. Parts beyond the agent limit wait and start as others finish.
   */
  StartParallelRun(
    project: string,
    tool: ToolName,
    run: string,
    tasks: string[],
    limits: RunLimits,
  ): Promise<RunStart>;
  /** Stops for the turns ais starts on its own. */
  SpendingLimits(): Promise<SpendingLimits>;
  SetSpendingLimits(limits: SpendingLimits): Promise<void>;
  /** Jobs that run on leftover weekly usage. */
  Backlog(): Promise<Backlog>;
  SetBacklogRule(rule: BacklogRule): Promise<void>;
  SaveBacklogJob(job: BacklogJob): Promise<BacklogJob>;
  /** Puts a job at a place in the list, from 0. */
  MoveBacklogJob(id: string, to: number): Promise<void>;
  DeleteBacklogJob(id: string): Promise<void>;
  RunBacklogJob(id: string): Promise<ChatState>;
  /** The projects where agents or ais may act without asking. */
  Autonomy(): Promise<ProjectAutonomy[]>;
  /** Saves what a project allows; allowing nothing removes it. */
  SetAutonomy(setting: ProjectAutonomy): Promise<void>;
  /** Each agent's setting for starting a usage window before work. */
  UsageWarmup(): Promise<UsageWarmup>;
  SaveUsageWarmup(tool: ToolName, change: WarmupAgent): Promise<WarmupAgent>;
  /** Sends the message now, whether or not a window is running. */
  SendUsageWarmup(tool: ToolName): Promise<WarmupAgent>;
  /** Starts a part's run's waiting parts, as its agent limit allows. */
  StartWaitingParts(chatId: string): Promise<void>;
  /** Removes a part's time and turn limits. */
  LiftPartLimits(chatId: string): Promise<void>;
  /** What bringing a copy back would change. Only reads. */
  CopyChanges(chatId: string): Promise<ReviewSnapshot>;
  /** Applies a copy's changes to the project, uncommitted; all or none. */
  BringBackCopy(chatId: string): Promise<string[]>;
  /** Deletes a copy and closes its conversation; refused with changes not
   * brought back unless discard is set. */
  RemoveCopy(chatId: string, discard: boolean): Promise<void>;
  /** Every work copy with its size and whether removing it loses changes. */
  WorkCopies(): Promise<WorkCopyInfo[]>;
  /** The saved prompts, or a few starters until the list is first saved. */
  SavedPrompts(): Promise<SavedPrompt[]>;
  SetSavedPrompts(prompts: SavedPrompt[]): Promise<void>;
  /** What changed since a checkpoint, such as a message's turn. Only reads. */
  TurnDiff(chatId: string, checkpointId: string): Promise<ReviewSnapshot>;
  /** Opens a conversation with the other agent in the same project and
   * drafts its first message from this one. Sends nothing. */
  HandOffChat(chatId: string): Promise<HandOff>;
  /** Opens a new conversation with the same agent and drafts its first
   * message from this one, so the work goes on with an empty context. */
  ContinueChat(chatId: string): Promise<HandOff>;
  /** Asks the agent to summarize its history to free context. Starts a turn. */
  CompactChat(chatId: string): Promise<void>;
  /** Adds up the turns saved over the last days. Only reads. */
  UsageHistory(days: number): Promise<UsageHistory>;
  /** Asks the conversation's agent for its MCP servers in the project. This
   * starts them, as a turn would; nothing is changed. */
  AgentTools(chatId: string): Promise<AgentTools>;
  /** Starts a guided task: the planner plans it in Plan mode. */
  StartPipeline(
    project: string,
    task: string,
    planner: ToolName,
  ): Promise<ChatState>;
  /** Where a guided task stands. Only reads. */
  PipelineView(id: string): Promise<Pipeline>;
  /** Starts a split task: the planner divides it into parallel parts in Plan
   * mode and changes nothing. */
  StartSplitTask(
    project: string,
    task: string,
    planner: ToolName,
  ): Promise<ChatState>;
  /** Records the parallel run a split task's parts were started as. */
  SetPipelineRun(id: string, run: string): Promise<void>;
  /** Gives the plan to the other agent in a new conversation and starts it. */
  BuildPipeline(id: string, plan: string): Promise<ChatState>;
  /** The scheduled tasks, with their next run. */
  Schedules(): Promise<Schedule[]>;
  /** Adds a task, off, or changes one. Never turns a task on. */
  SaveSchedule(task: Schedule): Promise<Schedule>;
  SetScheduleEnabled(id: string, enabled: boolean): Promise<void>;
  DeleteSchedule(id: string): Promise<void>;
  /** Runs a task now: opens its conversation and sends its message. */
  RunSchedule(id: string): Promise<ChatState>;
  /** The commands the conversation's project offers. Only reads. */
  ProjectCommands(chatId: string): Promise<ProjectCommand[]>;
  /** Runs a command the user chose in the project folder. */
  StartProjectCommand(
    chatId: string,
    command: string,
  ): Promise<ProjectRunState>;
  ProjectRun(chatId: string): Promise<ProjectRunState>;
  StopProjectCommand(chatId: string): Promise<void>;
  /** The instructions files each agent reads for a project. */
  ProjectInstructions(project: string): Promise<InstructionFile[]>;
  ReadInstruction(project: string, name: string): Promise<InstructionText>;
  /** Saves a project's instructions file; refused if it changed on disk. */
  WriteInstruction(
    project: string,
    name: string,
    text: string,
    version: string,
  ): Promise<InstructionText>;
  RevealInstruction(project: string, name: string): Promise<void>;
  /** Conversations whose text matches, with the passage. Only reads. */
  SearchMessages(query: string): Promise<MessageHit[]>;
  /** The files restoring a checkpoint would change. Changes nothing. */
  RestorePlan(chatId: string, checkpointId: string): Promise<RestoreChange[]>;
  /** Puts files back as they were at a checkpoint, after the user confirmed. */
  RestoreCheckpoint(
    chatId: string,
    checkpointId: string,
  ): Promise<RestoreChange[]>;
  /** Undoes the uncommitted changes to one file, after the user confirmed. */
  DiscardFile(chatId: string, path: string): Promise<void>;
  /** One pull request in full. Only reads. */
  GitHubPull(project: string, number: number): Promise<GitHubPullDetail>;
  ChatDiff(id: string): Promise<ReviewSnapshot>;
  StartReview(id: string): Promise<ChatState>;
  SendReviewFindings(id: string, findings: string[]): Promise<string>;
  Refresh(): Promise<Snapshot>;
  AnnotateSession(key: string, change: AnnotationChange): Promise<Snapshot>;
  Search(query: string): Promise<string[]>;
  Transcript(key: string): Promise<Preview>;
  PickProject(): Promise<string>;
  /** The folders inside one, or inside the home folder for "". */
  ListFolders(dir: string): Promise<FolderListing>;
  /** Records a folder from ListFolders as a project; returns its path. */
  AddProjectFolder(dir: string): Promise<string>;
  NewSession(project: string, tool: ToolName): Promise<LiveSession>;
  ResumeSession(key: string): Promise<LiveSession>;
  LiveSessions(): Promise<LiveSession[]>;
  ReadTerminal(id: string, cursor: number): Promise<TerminalChunk>;
  WriteTerminal(id: string, data: string): Promise<void>;
  ResizeTerminal(id: string, cols: number, rows: number): Promise<void>;
  StopTerminal(id: string): Promise<void>;
  CloseTerminal(id: string): Promise<void>;
  ListRuns(): Promise<Run[]>;
  RunStatus(id: string): Promise<RunStatus>;
  RunDiff(id: string, task: string, file: string): Promise<RunPatch>;
  StartRun(project: string, tool: ToolName, prompts: string[]): Promise<Run>;
  StopRun(id: string): Promise<void>;
  RunAttachCommand(id: string, task: string): Promise<string>;
  Machines(): Promise<Machine[]>;
  SaveMachine(machine: Machine): Promise<Machine>;
  RemoveMachine(id: string): Promise<void>;
  TestMachine(machine: Machine): Promise<MachineTest>;
  ConnectMachine(id: string): Promise<MachineInfo>;
  /** Where the connection to a machine stands. */
  MachineStatus(id: string): Promise<MachineStatus>;
  /** Tells the app which machine the window shows. */
  ShowingMachine(id: string): Promise<void>;
  /** Tries dropped connections again now. */
  ReconnectMachines(): Promise<void>;
  /** Answers a question ssh asked; ok false declines. Nothing is kept. */
  AnswerPrompt(id: string, answer: string, ok: boolean): Promise<void>;
  /** Installs or updates ais on a machine with this app's build. */
  InstallAIS(id: string): Promise<MachineInfo>;
  /** Whether ais starts there when the machine does. */
  MachineBoot(id: string): Promise<MachineBoot>;
  /** Turns that on or off. A running ais there keeps running. */
  SetMachineBoot(id: string, on: boolean): Promise<MachineBoot>;
}
/** Another computer the app works with, reached with ssh. Only these
 * settings are kept on this Mac. */
export type Machine = {
  /** Empty for a machine not saved yet. */
  id: string;
  /** What `ssh <alias>` connects to. */
  alias: string;
  /** A nickname shown instead of the alias. */
  name?: string;
  /** Where ais is on the machine, when not in a usual place. */
  ais?: string;
};
export type MachineStatus = {
  machine: string;
  /** Empty when not connected and not trying to be. */
  state: "connected" | "reconnecting" | "problem" | "";
  kind?: string;
  error?: string;
  /** Failed attempts to reconnect, and the wait before the next, in ms. */
  attempt?: number;
  retryIn?: number;
  /** Installing this app's ais there would fix the problem. */
  canInstall?: boolean;
};
/** A question ssh asks, such as trusting a new host key. */
export type MachinePrompt = {
  id: string;
  machine: string;
  label: string;
  text?: string;
  /** A yes-or-no question. */
  confirm?: boolean;
  /** The question is gone, unanswered. */
  done?: boolean;
};
/** What Test connection found: what a machine offers, or why it can't connect. */
export type MachineTest = { info?: MachineInfo; problem?: MachineStatus };
export type MachineInfo = {
  machine: Machine;
  version: string;
  protocolVersion: number;
  os: string;
  arch: string;
  /** The workspace methods the window may call there. */
  methods: string[];
};
/** Whether ais starts when a machine does, through systemd there. */
export type MachineBoot = {
  /** False where nothing can start it, for the reason given. */
  supported: boolean;
  reason?: string;
  on: boolean;
  /** Whether systemd starts the user's services at boot, not at login.
   * Missing when the machine did not say. */
  linger?: boolean;
  unit?: string;
  /** Where to add variables for it, and the ones left out as possible
   * secrets when it was turned on. */
  envFile?: string;
  notSaved?: string[];
};
export const machineLabel = (machine: Machine) => machine.name || machine.alias;
declare global {
  interface Window {
    go?: { main: { App: DesktopApp } };
    /** The desktop shell's event channel; absent outside the app. */
    runtime?: {
      EventsOn?: (
        name: string,
        callback: (...data: unknown[]) => void,
      ) => () => void;
    };
  }
}

/**
 * Calls back with the conversation a scheduled task just opened on the
 * machine the window shows. Another machine's events come as machine:event,
 * naming the machine.
 */
export function onScheduleStarted(callback: (chat: ChatState) => void) {
  const accept = (chat: unknown) => {
    const state = chat as ChatState | undefined;
    if (state && typeof state.id === "string" && state.id) callback(state);
  };
  const offLocal = window.runtime?.EventsOn?.("schedule:started", (chat) => {
    if (currentMachine().id === LOCAL) accept(chat);
  });
  const offRemote = window.runtime?.EventsOn?.("machine:event", (event) => {
    const e = event as
      { machine?: unknown; name?: unknown; data?: unknown } | undefined;
    if (e?.machine === currentMachine().id && e.name === "schedule:started")
      accept(e.data);
  });
  return () => {
    offLocal?.();
    offRemote?.();
  };
}
/** Calls back when the connection to another machine ends. */
/** Calls back when the connection to another machine changes. */
export function onMachineState(callback: (status: MachineStatus) => void) {
  const off = window.runtime?.EventsOn?.("machine:state", (event) => {
    const status = event as MachineStatus | undefined;
    if (typeof status?.machine === "string") callback(status);
  });
  return () => off?.();
}
/** Calls back with each question ssh asks, and when one is gone. */
export function onMachinePrompt(callback: (prompt: MachinePrompt) => void) {
  const off = window.runtime?.EventsOn?.("machine:prompt", (event) => {
    const prompt = event as MachinePrompt | undefined;
    if (typeof prompt?.id === "string") callback(prompt);
  });
  return () => off?.();
}
/**
 * Calls back with the open conversations of a machine the window does not
 * show, when they change, for its alerts.
 */
export function onMachineChats(
  callback: (machine: string, chats: ChatState[]) => void,
) {
  const off = window.runtime?.EventsOn?.("machine:chats", (event) => {
    const e = event as { machine?: unknown; chats?: unknown } | undefined;
    if (typeof e?.machine === "string" && Array.isArray(e.chats))
      callback(e.machine, e.chats as ChatState[]);
  });
  return () => off?.();
}
/** A notification about a conversation on any machine. */
export function notifyAbout(
  machine: string,
  title: string,
  body: string,
  chatId: string,
) {
  return backend().Notify(
    title,
    body,
    machine === LOCAL ? chatId : `${machine}/${chatId}`,
  );
}
/** Calls back with a conversation's ID when its notification is clicked. */
/**
 * Calls back with a conversation's machine and ID when its notification is
 * clicked.
 */
export function onNotificationOpen(
  callback: (machine: string, chatId: string) => void,
) {
  const off = window.runtime?.EventsOn?.("notification:open", (chatId) => {
    if (typeof chatId !== "string" || !chatId) return;
    const at = chatId.indexOf("/");
    if (at > 0) callback(chatId.slice(0, at), chatId.slice(at + 1));
    else callback(LOCAL, chatId);
  });
  return () => off?.();
}
/** The methods only the window can carry out: native dialogs, Finder,
 * notifications, the Dock, appearance and the other machines. Everything
 * else is the workspace's, reached through `Call`. */
export const windowMethods = [
  "SetAppearance",
  "SetAttention",
  "Notify",
  "PickProject",
  "PickFiles",
  "RevealProject",
  "RevealInstruction",
  "OpenURL",
  "Machines",
  "SaveMachine",
  "RemoveMachine",
  "TestMachine",
  "ConnectMachine",
  "MachineStatus",
  "ShowingMachine",
  "ReconnectMachines",
  "AnswerPrompt",
  "InstallAIS",
  "MachineBoot",
  "SetMachineBoot",
] as const;
type WindowMethod = (typeof windowMethods)[number];
type WorkspaceMethod = Exclude<keyof Backend, WindowMethod>;
/** The desktop window's bindings. */
export type DesktopApp = Pick<Backend, WindowMethod> & {
  /** Runs a workspace method on a machine; arguments in parameter order. */
  Call(machine: string, method: string, args: unknown[]): Promise<unknown>;
};
function backend(): DesktopApp {
  const app = window.go?.main.App;
  if (!app)
    throw new Error(
      "The desktop connection is unavailable. Reopen ais to reconnect.",
    );
  return app;
}
function call<M extends WorkspaceMethod>(
  method: M,
  args: Parameters<Backend[M]>,
): ReturnType<Backend[M]> {
  return backend().Call(currentMachine().id, method, args) as ReturnType<
    Backend[M]
  >;
}
export const api: Backend = {
  SetAppearance: async (theme) => backend().SetAppearance(theme),
  SetAttention: async (count, alert) => backend().SetAttention(count, alert),
  // A notification names its conversation's machine, so a click opens it
  // there; This Mac's conversations keep their plain ID.
  Notify: async (title, body, chatId) =>
    backend().Notify(
      title,
      body,
      currentMachine().id === LOCAL
        ? chatId
        : `${currentMachine().id}/${chatId}`,
    ),
  AgentHealth: async () => call("AgentHealth", []),
  RevealProject: async (id) => backend().RevealProject(id),
  ChatModels: async (id, reviewer, refresh) =>
    call("ChatModels", [id, reviewer, refresh]),
  SetChatSettings: async (id, settings, reviewer) =>
    call("SetChatSettings", [id, settings, reviewer]),
  NewChat: async (project, tool) => call("NewChat", [project, tool]),
  ResumeChat: async (key) => call("ResumeChat", [key]),
  ListChats: async () => call("ListChats", []),
  ListSavedChats: async () => call("ListSavedChats", []),
  ReopenChat: async (id) => call("ReopenChat", [id]),
  ReadChat: async (id, version) => call("ReadChat", [id, version]),
  ChatEarlier: async (id, before, limit) =>
    call("ChatEarlier", [id, before, limit]),
  CodexHolder: async (chatId) => call("CodexHolder", [chatId]),
  SendChat: async (id, text) => call("SendChat", [id, text]),
  SendChatWithImages: async (id, text, images) =>
    call("SendChatWithImages", [id, text, images]),
  StopChat: async (id) => call("StopChat", [id]),
  CloseChat: async (id) => call("CloseChat", [id]),
  AnswerChat: async (id, request, allow, answers) =>
    call("AnswerChat", [id, request, allow, answers]),
  PickFiles: async (id) => backend().PickFiles(id),
  ProjectFiles: async (id, query) => call("ProjectFiles", [id, query]),
  ListFolders: async (dir) => call("ListFolders", [dir]),
  AddProjectFolder: async (dir) => call("AddProjectFolder", [dir]),
  ChatModes: async (id) => call("ChatModes", [id]),
  SetChatMode: async (id, mode) => call("SetChatMode", [id, mode]),
  AnswerChatOption: async (id, request, option) =>
    call("AnswerChatOption", [id, request, option]),
  PrepareReview: async (id) => call("PrepareReview", [id]),
  ChatChanges: async (id) => call("ChatChanges", [id]),
  CommitPlan: async (id) => call("CommitPlan", [id]),
  Commit: async (id, request) => call("Commit", [id, request]),
  PullRequestPlan: async (id) => call("PullRequestPlan", [id]),
  CreatePullRequest: async (id, request) =>
    call("CreatePullRequest", [id, request]),
  OpenURL: async (link) => backend().OpenURL(link),
  StartComparison: async (project, text) =>
    call("StartComparison", [project, text]),
  ComparisonOverview: async (id) => call("ComparisonOverview", [id]),
  ComparisonDiff: async (id, tool) => call("ComparisonDiff", [id, tool]),
  UseComparisonSide: async (id, tool) => call("UseComparisonSide", [id, tool]),
  RemoveComparison: async (id) => call("RemoveComparison", [id]),
  UsageLimits: async (refresh) => call("UsageLimits", [refresh]),
  GitHubIssueForm: async (project) => call("GitHubIssueForm", [project]),
  AgentSkills: async (tool, project, refresh) =>
    call("AgentSkills", [tool, project, refresh]),
  SetChatWebSearch: async (id, mode) => call("SetChatWebSearch", [id, mode]),
  CreateGitHubIssue: async (project, title, body, labels) =>
    call("CreateGitHubIssue", [project, title, body, labels]),
  GitHubOverview: async (project) => call("GitHubOverview", [project]),
  GitHubIssue: async (project, number) =>
    call("GitHubIssue", [project, number]),
  GitHubPull: async (project, number) => call("GitHubPull", [project, number]),
  SearchMessages: async (query) => call("SearchMessages", [query]),
  HandOffChat: async (chatId) => call("HandOffChat", [chatId]),
  ContinueChat: async (chatId) => call("ContinueChat", [chatId]),
  CompactChat: async (chatId) => call("CompactChat", [chatId]),
  UsageHistory: async (days) => call("UsageHistory", [days]),
  AgentTools: async (chatId) => call("AgentTools", [chatId]),
  StartPipeline: async (project, task, planner) =>
    call("StartPipeline", [project, task, planner]),
  PipelineView: async (id) => call("PipelineView", [id]),
  StartSplitTask: async (project, task, planner) =>
    call("StartSplitTask", [project, task, planner]),
  SetPipelineRun: async (id, run) => call("SetPipelineRun", [id, run]),
  BuildPipeline: async (id, plan) => call("BuildPipeline", [id, plan]),
  Schedules: async () => call("Schedules", []),
  SaveSchedule: async (task) => call("SaveSchedule", [task]),
  SetScheduleEnabled: async (id, enabled) =>
    call("SetScheduleEnabled", [id, enabled]),
  DeleteSchedule: async (id) => call("DeleteSchedule", [id]),
  RunSchedule: async (id) => call("RunSchedule", [id]),
  NewChatInCopy: async (project, tool) =>
    call("NewChatInCopy", [project, tool]),
  StartParallelRun: async (project, tool, run, tasks, limits) =>
    call("StartParallelRun", [project, tool, run, tasks, limits]),
  SpendingLimits: async () => call("SpendingLimits", []),
  SetSpendingLimits: async (limits) => call("SetSpendingLimits", [limits]),
  Backlog: async () => call("Backlog", []),
  SetBacklogRule: async (rule) => call("SetBacklogRule", [rule]),
  SaveBacklogJob: async (job) => call("SaveBacklogJob", [job]),
  MoveBacklogJob: async (id, to) => call("MoveBacklogJob", [id, to]),
  DeleteBacklogJob: async (id) => call("DeleteBacklogJob", [id]),
  RunBacklogJob: async (id) => call("RunBacklogJob", [id]),
  Autonomy: async () => call("Autonomy", []),
  SetAutonomy: async (setting) => call("SetAutonomy", [setting]),
  UsageWarmup: async () => call("UsageWarmup", []),
  SaveUsageWarmup: async (tool, change) =>
    call("SaveUsageWarmup", [tool, change]),
  SendUsageWarmup: async (tool) => call("SendUsageWarmup", [tool]),
  StartWaitingParts: async (chatId) => call("StartWaitingParts", [chatId]),
  LiftPartLimits: async (chatId) => call("LiftPartLimits", [chatId]),
  CopyChanges: async (chatId) => call("CopyChanges", [chatId]),
  BringBackCopy: async (chatId) => call("BringBackCopy", [chatId]),
  RemoveCopy: async (chatId, discard) => call("RemoveCopy", [chatId, discard]),
  WorkCopies: async () => call("WorkCopies", []),
  SavedPrompts: async () => call("SavedPrompts", []),
  SetSavedPrompts: async (prompts) => call("SetSavedPrompts", [prompts]),
  TurnDiff: async (chatId, checkpointId) =>
    call("TurnDiff", [chatId, checkpointId]),
  ProjectCommands: async (chatId) => call("ProjectCommands", [chatId]),
  StartProjectCommand: async (chatId, command) =>
    call("StartProjectCommand", [chatId, command]),
  ProjectRun: async (chatId) => call("ProjectRun", [chatId]),
  StopProjectCommand: async (chatId) => call("StopProjectCommand", [chatId]),
  ProjectInstructions: async (project) =>
    call("ProjectInstructions", [project]),
  ReadInstruction: async (project, name) =>
    call("ReadInstruction", [project, name]),
  WriteInstruction: async (project, name, text, version) =>
    call("WriteInstruction", [project, name, text, version]),
  RevealInstruction: async (project, name) =>
    backend().RevealInstruction(project, name),
  RestorePlan: async (chatId, checkpointId) =>
    call("RestorePlan", [chatId, checkpointId]),
  RestoreCheckpoint: async (chatId, checkpointId) =>
    call("RestoreCheckpoint", [chatId, checkpointId]),
  DiscardFile: async (chatId, path) => call("DiscardFile", [chatId, path]),
  ChatDiff: async (id) => call("ChatDiff", [id]),
  StartReview: async (id) => call("StartReview", [id]),
  SendReviewFindings: async (id, findings) =>
    call("SendReviewFindings", [id, findings]),
  Refresh: async () => call("Refresh", []),
  AnnotateSession: async (key, change) =>
    call("AnnotateSession", [key, change]),
  Search: async (q) => call("Search", [q]),
  Transcript: async (key) => call("Transcript", [key]),
  PickProject: async () => backend().PickProject(),
  NewSession: async (project, tool) => call("NewSession", [project, tool]),
  ResumeSession: async (key) => call("ResumeSession", [key]),
  LiveSessions: async () => call("LiveSessions", []),
  ReadTerminal: async (id, cursor) => call("ReadTerminal", [id, cursor]),
  WriteTerminal: async (id, data) => call("WriteTerminal", [id, data]),
  ResizeTerminal: async (id, cols, rows) =>
    call("ResizeTerminal", [id, cols, rows]),
  StopTerminal: async (id) => call("StopTerminal", [id]),
  CloseTerminal: async (id) => call("CloseTerminal", [id]),
  ListRuns: async () => call("ListRuns", []),
  RunStatus: async (id) => call("RunStatus", [id]),
  RunDiff: async (id, task, file) => call("RunDiff", [id, task, file]),
  StartRun: async (project, tool, prompts) =>
    call("StartRun", [project, tool, prompts]),
  StopRun: async (id) => call("StopRun", [id]),
  RunAttachCommand: async (id, task) => call("RunAttachCommand", [id, task]),
  Machines: async () => backend().Machines(),
  SaveMachine: async (machine) => backend().SaveMachine(machine),
  RemoveMachine: async (id) => backend().RemoveMachine(id),
  TestMachine: async (machine) => backend().TestMachine(machine),
  ConnectMachine: async (id) => backend().ConnectMachine(id),
  MachineStatus: async (id) => backend().MachineStatus(id),
  ShowingMachine: async (id) => backend().ShowingMachine(id),
  ReconnectMachines: async () => backend().ReconnectMachines(),
  AnswerPrompt: async (id, answer, ok) =>
    backend().AnswerPrompt(id, answer, ok),
  InstallAIS: async (id) => backend().InstallAIS(id),
  MachineBoot: async (id) => backend().MachineBoot(id),
  SetMachineBoot: async (id, on) => backend().SetMachineBoot(id, on),
};
export const toolLabel = (tool: string) =>
  tool === "claude" ? "Claude Code" : "Codex";
export function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
