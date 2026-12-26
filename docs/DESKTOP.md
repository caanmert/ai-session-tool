# ais desktop

A shared graphical workspace for Claude Code and Codex. Browse existing sessions,
continue them with streaming chat, and ask the other agent to review a captured
Git diff. Replies, tool activity, questions and approvals appear directly in the
app. The desktop app shares session readers, project rules, search and annotations
with the `ais` CLI.

## Download a CI build

Every CI run on `main` and on pull requests builds the app and keeps it as the
`ais-desktop-macos-arm64` artifact. It runs on macOS 13 or newer on Apple silicon
and doesn't need any of the build tools below.

To download the build from the latest successful run on `main` with the GitHub CLI:

```sh
run=$(gh run list --repo caanmert/ai-session-tool --workflow CI --branch main --status success --limit 1 --json databaseId -q '.[0].databaseId')
gh run download "$run" --repo caanmert/ai-session-tool -n ais-desktop-macos-arm64
ditto -x -k ais-desktop-macos-arm64.zip .
open ais-desktop.app
```

Without the GitHub CLI, open the repository's **Actions** tab, choose the latest
successful **CI** run on `main`, and download **ais-desktop-macos-arm64** under
**Artifacts**. You need to be signed in to GitHub. The download is a zip that
contains `ais-desktop-macos-arm64.zip`; unzip both to get `ais-desktop.app`, then
move it to Applications.

CI builds are ad-hoc signed, not signed with a Developer ID or notarized. Apps
downloaded with `gh` open normally. macOS quarantines browser downloads, so the
first time you open one it says Apple could not verify the app. On macOS 15 or
later, open **System Settings → Privacy & Security** and click **Open Anyway**. On
macOS 13 and 14, Control-click the app and choose **Open**. Only do this for builds
from this repository's CI.

## Build and open

This version targets macOS 13 or newer. Building requires Go 1.25+, Node.js 22.12+
with npm, and Xcode Command Line Tools. Go 1.24.7 remains sufficient for the CLI.
Desktop dependencies live in the separate `desktop/go.mod` module.

Install the pinned Wails tool:

```sh
go install github.com/wailsapp/wails/v2/cmd/wails@v2.15.0
export PATH="$(go env GOPATH)/bin:$PATH"
```

From the repository root:

```sh
sh scripts/build-desktop.sh
open desktop/build/bin/ais-desktop.app
```

The script installs locked frontend dependencies and packages a native app for
your Mac's architecture. The resulting app needs neither Go nor Node to run;
you can move it to Applications. Install and sign in to Codex or Claude Code
separately. Only the provider you use is needed for chat; cross-provider review
requires both. Saved-history browsing works without either executable installed.

Local and CI builds use ad-hoc signing. A Developer ID signed, notarized release
is not yet published. The Homebrew CLI package does not install the desktop app.

## Screenshots

Choose **System**, **Light**, or **Dark** under **Settings › Look**.
System follows macOS appearance changes; an explicit choice stays active until
you change it. The app remembers the preference in its WebView storage and applies
it before the workspace loads. If the preference cannot be saved, it still
applies for the current visit and Settings explains that limitation.

These show the real React interface with fictional conversations and review data.
They demonstrate the layout, not output from a live model run.

![Graphical conversation with expandable tool activity](screenshots/desktop-chat.png)

![The workspace in dark appearance](screenshots/desktop-chat-dark.png)

![Preview the exact diff before sending it to the other agent](screenshots/desktop-review-preview.png)

![Review findings linked to files and ready to send back](screenshots/desktop-review.png)

![Open conversations grouped by what they need](screenshots/desktop-board.png)

![Command palette](screenshots/desktop-palette.png)

![Settings](screenshots/desktop-settings.png)

![New task with its first message](screenshots/desktop-new-task.png)

![Find in conversation](screenshots/desktop-find.png)

## Finding your way around

- **Top bar**: the project switcher (with a button to add a project folder) and
  the search field, which opens the command palette.
- **Sidebar**: **New task**, then **History**, **Agents board** and **Issues & PRs**;
  the two agents with how many of their
  conversations are running or waiting; and your open conversations grouped by
  project. A conversation that needs you is marked with an icon and warning text,
  and the Dock icon shows how many are waiting. While ais is in the background, a
  notification banner tells you when an agent needs approval, has a question,
  finishes or stops with an error, and clicking it opens that conversation.
  macOS asks for permission the first time. **Settings › Notifications** turns
  the banners off, or limits them to when an agent needs you (an approval, a
  question or an error).
- **Settings** lists its sections at the top: Look, Notifications, Agents,
  Skills, Saved prompts, Scheduled tasks, Keyboard shortcuts and Your data. The
  list stays in view and marks the section on screen. In ⌘K, "Settings:" and a
  section's name opens it there.
- **Dates** read the same everywhere: "12m ago" or "3h ago" for the last hours,
  "Today 09:30", "Yesterday 18:00" or "Tue 18:00" within a week, and "Nov 4"
  beyond.
- **Command palette** (**⌘K**): jump to an action, an open conversation, a project
  or any saved conversation. Choosing a saved conversation only shows it in
  History; it never starts an agent.
- **Issues & PRs**: the open issues and pull requests of a project on GitHub, read
  with the GitHub CLI (`gh`) you are signed in to. Filter by title, number, label or
  author; pull requests show their branch, draft state, review decision and checks
  in words. **Start task** on an issue opens New task with the issue's title, link
  and description as the task, in that project; nothing is sent until you start
  it. The 50 most recent of each are listed. Choose a title to read it beside
  the list: the description, labels in their colours, who opened it and when,
  and the latest comments; for a pull request also its branch into base, review
  state, each check and its size. **↑** and **↓** move through the list.
  Images in descriptions are never loaded, and long descriptions and comment
  threads are shortened with a note.

  **New issue…** writes an issue for the project's repository: a title, a
  Markdown description and any of the repository's labels. It is created with
  `gh issue create` only when you choose **Create issue** (or **⌘⏎**; Enter alone
  never creates it), as you, so anyone who can see the repository can read it.
  It never assigns people or adds the issue to a project. The dialog then shows
  the new issue's number with **Open on GitHub**, and the list reloads. Creating
  an issue is the only change this page makes on GitHub.
- **Agents board**: every open conversation in three columns, **Needs you** first.
  A simple approval can be allowed once or denied on its card; requests with
  questions are answered in the conversation. Tasks of the four newest parallel
  runs appear in the same columns: an outlined chip gives the process state
  (Running, Finished, or Ended with an error and its code) and a separate
  filled chip marks an agent alert or a task with no output for a while.
  Choosing a run task opens it on the Terminal runs page.
  The board only reads run state; it never starts or stops a run. Each agent's
  card at the top shows its limit closest to running out, such as "88% of week ·
  resets 17:29" (amber near a limit, red when one is used up), and opens
  **Usage**. An agent whose limits could not be read shows no bar.
- **Session** (below Changes): the model, turns, tokens and, where the model has
  a known price, what the usage would cost at API list prices. That figure is an
  equivalent: a subscription is not billed this way. Run, Agent tools and
  Session fold with the arrow by their names, and stay as you left them. The
  less frequent actions are in two menus under them. **Continue** holds handing
  the work to the other agent, continuing in a new conversation, and compacting
  the context. **More…** holds the rest:
  - **Show in Finder** opens the project folder.
  - **Copy as Markdown** copies the conversation without tool output.
  - **File an issue…** opens the same New issue dialog for the conversation's
    project, starting from its title and the agent's latest reply for you to
    edit.
  - **Project instructions…** (see below).

  Pull requests are opened from **Pull request…** under the changed files.
- **Changes** (right of a conversation; the **Changes** button or **⌘\\** hides
  and shows it, and opens it as a drawer in a narrow window; a hidden panel stays
  hidden until you show it again): the project's uncommitted files against the last commit, with
  added and removed line counts. Click a file or **Review all changes** to read the
  diff. Nothing is reverted from here. A folder that is not a Git repository
  simply says so. With many changes, the diff shows the first 100 files and up
  to 512 KiB, and says above it what was left out; a file too large to show is
  skipped the same way.
- **Motion.** Dialogs, menus, the details drawer, pages and new messages ease
  in over 200ms or less. With **Reduce motion** on in macOS Accessibility
  settings, the app does not animate.
- **Work in a separate copy.** In **New task**, "Work in a separate copy" starts
  the conversation in a Git worktree on a new branch (`ais/…`) from the last
  commit, kept in the app's data folder, so other agents can work in the
  project at the same time. The agent, Changes, undo, Run and instructions all
  work in the copy, and a "Copy" chip marks it. In the details panel, **Copy's
  changes** shows its work since it started (committed or not), **Bring changes
  back…** applies them to the project as uncommitted changes after you confirm
  the list (all or none, never into files you changed yourself), and **Remove
  copy…** deletes the folder and branch and closes the conversation, asking
  again if changes were not brought back.
- **Side by side.** On a window at least 1200px wide, an open conversation can
  open beside the current one: the columns button on its sidebar row, or
  "Open beside" in ⌘K. Each pane is a full conversation; clicking into one
  focuses it (a line along its top), and **⌘F** and **⌘\\** act on the focused pane.
  Choosing another conversation replaces the focused pane, and the × in a
  pane's header closes the pane (the conversation stays open). Narrower
  windows show the focused pane; the split returns when the window widens.
- **Plan, build, review** (in New task, with both agents installed) runs one
  task across both agents. Each step starts only when you click it.
  1. **Plan.** The agent you choose plans the task in Plan mode and changes
     nothing. If Claude Code asks to leave plan mode, ais keeps its plan and
     refuses the request, so the planner never starts building. Codex's plan is
     its reply.
  2. **Build.** **Build with …** shows the plan to read and edit. **Start the
     build** opens a conversation with the other agent and sends it the task
     and the plan; its edits and commands ask you as usual.
  3. **Review.** When the build ends, **Review with …** in the build
     conversation opens the usual review of the uncommitted changes, by the
     agent that planned. Send the findings you agree with back to the builder
     from the review.

  A strip above each of these conversations shows the steps, links them, and
  says what the task is waiting for. Committing and opening a pull request
  stay yours.

  Choose **Then › Split it into parallel parts** to have the planner divide
  the task instead: in Plan mode, without changing files, it replies with 2–6
  independent parts. **Run N parts in parallel…** on the strip opens **New
  parallel run** filled in with one task per part (and the whole task for
  context) and the other agent chosen. Edit, remove or add parts first;
  nothing starts until you choose **Start**. Each part then works in its own
  copy, like any parallel run.
- **Continue with Codex / Claude Code** (in the details panel's **Continue** menu) opens a new
  conversation with the other agent in the same project. Its message box holds
  a summary of this one, ready to edit: your messages, the agent's last reply
  and the files changed but not committed. Nothing is sent until you send it.
  The two conversations link to each other ("Continued from…" and "Continued
  in…" under the title).
- **Run** (in the details panel) runs a project command beside the
  conversation: the scripts in `package.json` (with the project's package
  manager), `Makefile` targets, `go test ./...` or `cargo test`, or a command
  you type. It runs in the project folder in your login shell, only when you
  press **Run**, one at a time per conversation, and **Stop** ends it with
  everything it started. The newest 256 KB of output and the exit status are
  shown; runs stop when the app quits. Reviews have no run panel. After a run,
  **Send output to agent** puts the command, how it ended and the end of its
  output (last 120 lines, at most 8,000 characters) in the message box, after
  anything already there; nothing is sent until you send it.
- **Agent tools** (in the details panel) shows the MCP servers the agent has in
  this project and whether they work. Problems are listed first: connected,
  failed, needs sign-in, waiting for approval, or off.
  - Nothing is read until you choose **Check tools**. Checking starts the
    servers, as a message would; it changes nothing.
  - Claude Code is asked with `claude mcp list`. Codex is asked through its app
    server, which also names each server's tools.
  - Only names and states are shown, never a server's command, URL or
    arguments, which can hold secrets.

  In the conversation, a step that used an MCP tool reads as "MCP server ›
  tool".
- **Project instructions…** (in the details panel's **More…** menu) lists the instruction files each agent
  reads for the project: `CLAUDE.md`, `.claude/CLAUDE.md` and `CLAUDE.local.md`
  for Claude Code and `AGENTS.md` for Codex, at the repository root, plus your
  own `~/.claude/CLAUDE.md` and `~/.codex/AGENTS.md`. Project files open in an
  editor and save with **Save** (**⌘S**); a missing one is created on save. A
  save is refused if the file changed on disk since you opened it, and leaving
  with unsaved edits asks first. Your own files are shown and opened in Finder.
  Only these file names can be read or written here.
- **Saved prompts.** Reusable messages, managed in Settings and kept with the
  app's data. Type **/** in the message box to find one beside the agent's
  skills; choosing it puts its text in the message box to edit, with
  `{project}`, `{branch}` and `{changed files}` filled in. A few starters are
  offered until you first change the list.
- **Without asking.** In Settings, a project can allow more, each part on its
  own. Nothing is allowed until you add it, and saving shows what it allows and
  asks first.
  - **Commands to run without asking**: when an agent asks to run exactly one of
    these, ais allows it once and notes it in the conversation. A longer
    command, a request that also wants network access, another folder or to
    leave Claude Code's sandbox, and everything in Plan mode still ask you.
    Codex asks when a command must leave its sandbox, so an approved one runs
    outside it. An agent can change what a command does by editing the
    project's files, such as a test.
  - **Keep going until the check passes**: after a turn that changed files, ais
    runs the project's check. If it fails, the agent gets the end of its output
    as the next message, marked **Sent by ais**, at most 1–5 times (you choose)
    after each message of yours. Each step is noted in the conversation, which
    stays busy, so **Stop** ends it at any point. ais hands the work back when
    the check passes, the tries are used, the agent changes nothing, the check
    can't run or takes over 15 minutes, or a spending limit or a part's limits
    are reached. The project must be a Git repository.
  - A project's setting also covers work in its copies. It is kept in
    `desktop-autonomy.json` in the ais data folder; files in the project can't
    change it. A command that commits, pushes or merges is refused.
- **Scheduled tasks.** In Settings, a task sends a message to an agent at a set
  time: every day, on weekdays or on one day of the week. Each run opens a new
  conversation in the task's project, named after the task and marked
  **Scheduled**, and a notification says it started (under your notification
  settings).
  - A task can start larger work instead. **Split a task into parts** has the
    agent propose the parts in Plan mode, as in **Plan, build, review**, and they
    wait for you to edit and start them. **Run parts in parallel** starts parts
    you wrote, each in its own copy, as a [parallel run](#parallel-runs) named
    after the task and the time. A scheduled run must limit each part's time
    and turns, and Claude Code's parts may use Auto-edit. You review and bring
    back each part yourself.
  - A task is created off. Turning it on asks first, and **Run now** runs it
    once by hand.
  - It runs in **Plan** mode unless you choose the agent's default mode (Ask
    for Claude Code; for Codex, Default, which edits the project). Approvals
    wait for you as in any conversation.
  - Tasks run only while ais is open. A time that passes while ais is closed,
    or that ais can't reach within ten minutes (for example while the Mac
    sleeps), is shown as **Missed** and is not made up later, so opening ais
    never starts a turn.
  - A run is skipped, with the reason, when the previous run of the task is
    still going or the agent can't start (for example, eight agents already
    running).
  - Tasks are kept in `desktop-schedules.json` in the ais data folder.
- **Comment on changed lines.** In **Review all changes** (or a file's diff),
  click a line number to comment on it; shift-click another to include the
  lines between. Comments are listed under **Comments** in the details panel,
  where they can be edited or removed, and are kept for the conversation until
  sent. **Send to agent** puts them all in the message box as one message
  (file and lines, the code quoted, your note) to edit; nothing is sent until
  you send it. A comment whose lines have changed since is marked out of date.
- **Time per turn.** Each turn that ran in the app ends with how long the agent
  worked, and the tokens it reported, cached input included ("Worked 2m 14s ·
  48k tokens"). Claude Code also reports a cost estimate at API prices; it shows
  only on hover, since a subscription is not charged by token. Codex reports no
  cost. A stopped or failed turn still shows how long it ran.
- **Changes since this message.** The code button on one of your messages shows
  what changed in the project since that message's turn began (read-only), such
  as what the agent did about your comments.
- **What was sent.** The ⓘ button on one of your messages lists what ais sent
  to the agent with it:
  - the agent, and whether it continued its session;
  - the folder it worked in;
  - the model and effort, or the agent's own setting;
  - the permission mode;
  - Codex's web search;
  - the message's size and any images.

  When the conversation shows a shorter line than was sent, such as a review's
  instructions, the full text is there to read and copy. The agent also reads
  its own instruction files, such as CLAUDE.md or AGENTS.md, from the folder;
  ais doesn't send them. Messages from before this was recorded have no button.
- **Undo a turn.** Before each turn in a Git project, ais keeps the project's
  files as they are (tracked and untracked, not ignored ones) as a checkpoint
  under `refs/ais/`, without committing, moving the branch, or touching the
  index or stash. The undo arrow on the message that started a turn, **Restore
  files to before this turn**, lists the files that would change and asks first.
  Restoring keeps the files as they are just before, so the note it leaves can
  undo the restore too. The newest 50 checkpoints of a conversation are kept.
  The undo arrow beside a changed file discards its uncommitted changes (back to
  the last commit, or removed if new) after a confirmation, and can be undone
  the same way. Staged changes stay staged.
- **Commit…** (below the changed files) makes a local commit of the files you
  check, with a message prefilled from the conversation title. Other staged work is
  left out and stays staged; Git hooks and commit signing run as they do in a
  terminal. If a hook rejects the commit, the repository is left exactly as it
  was and the hook's message is shown. On the default branch the dialog offers to
  commit on a new branch (checked by default). It is not available while the agent
  is working. **⌘⏎** commits; **Enter** adds a line to the message. Nothing is
  pushed.
- **Pull request…** pushes the current branch and opens a pull request on GitHub
  with the GitHub CLI (`gh`) you are signed in to. The dialog names the branch,
  remote, base branch and repository before anything happens, and offers a draft.
  If the branch already has an open pull request, it pushes new commits to it
  instead. Pushes are never forced, and nothing is merged. Without `gh`, on the
  default branch, or with nothing to propose, the dialog explains why.

## Usage

The usage glance at the right of the top bar shows each agent's tightest
limit; choose it to open **Usage**, which shows how much of each agent's plan limits you have
used and when each limit resets, as the agents report them for the account they are
signed in to: the same figures as Claude Code's `/usage` and Codex's `/status`.

- **Claude Code** reports the 5-hour session and the weekly limits (all models, and
  per model where your plan has one), whether extra usage is on, and where the
  week's usage went. It is asked with the `get_usage` request of a session started
  with no tools, MCP servers or slash commands.
- **Codex** reports its windows (for example weekly, or 5-hour and weekly) and any
  free full resets you have. It is asked with the app server's
  `account/rateLimits/read`. ais shows the free resets and never uses one.

Reading limits starts no model turn and leaves no conversation behind. Under each
agent in the sidebar, a line such as "Session 59% · Week 88%" turns amber near a
limit and red when one is used up; it opens the page. ais reads the limits when it
starts, every ten minutes while it is in front, when it comes back to the front after
a while, just after a limit's reset time, and when you choose **Refresh**. A read is
reused for a minute. If an agent can't report limits, for example when it is signed
in with an API key or is an older version, the page says why.

**History**, below the limits, adds up the turns run in ais over the last 7 or 30
days:
- turns, time worked, tokens and estimated cost, with a bar per day (hover a day
  for its figures);
- tables by project and by agent.

It counts from what ais saved with each turn (the line that ends it, such as
"Worked 2m 14s · 48k tokens"), in closed conversations too, so it reads nothing
from the agents and turns from before ais recorded them are not included.
- Tokens are what each agent reported, cached input included.
- Cost is Claude Code's own estimate at API prices. It is not a charge on a
  subscription, and Codex reports none.

**Spending limits** in Settings set a stop for each agent: off (the default), or
50%, 75%, 90% or 95% of any plan limit. When an agent reports a session or weekly
limit used up to its stop, or says its usage is blocked, ais holds the turns it
would start on its own:
- A scheduled task that comes due is not started. Its last run says why, such as
  "Held: Codex: Weekly is 92% used, at or over your stop at 90%."
- The waiting parts of a parallel run are not started when another part
  finishes. The run's summary shows the reason.
- A failed check is not sent back to the agent. The conversation says why.

What you start yourself is never held: your own messages, **Run now**, starting
a run, and **Start waiting parts**. The check reads the limits as above, reusing
a read from the last minute. If an agent can't report its usage, nothing is held.

**Start a usage window before work**, in Settings → Agents, sends each agent one
short message a set time before you usually start. A plan's 5-hour window starts
with its first message. Started 2.5 hours before you sit down, it resets partway
through your session, so one sitting gets close to two windows. For each agent:
- Turn it on, say when you usually start and on which days. A message for a 09:00
  start goes at 06:30, and the window it starts resets at 11:30. Turning it on asks
  first. It does not change how much a plan allows in a week.
- When the time comes, ais reads the agent's usage, which starts no turn. If a
  5-hour window is already running, or the agent reports none, nothing is sent and
  the last result says why. Your spending limits hold it like a scheduled task. If
  the usage can't be read, the message is sent anyway.
- The message asks for a one-word answer. Claude Code gets it with its smallest
  model (`haiku`), Codex with its default model, in neither case in a project, with
  no tools or MCP servers. Neither agent saves it as a session
  (`--no-session-persistence`, `codex exec --ephemeral`). It opens no conversation
  and shows no notification.
- It runs in the ais of the machine it is set on, on that machine's clock. Set on a
  home server, it works while this Mac sleeps. Like a scheduled task, a time that
  passes while ais isn't running, or that it can't reach within ten minutes, is
  recorded as **Missed** and not made up later.
- **Send now** sends the message at once, whether or not a window is running.
- The setting is kept in `desktop-warmup.json` in the ais data folder.

**Leftover usage**, in Settings, spends weekly usage that would be lost at the
reset on jobs you wrote in advance. It is off until you turn it on.
- Add jobs in the order you want them: a project, an agent, a mode and a text.
  **Start from** fills in one of a few low-risk ones. A job runs once, or once
  before every weekly reset. **Run now** tries it at once.
- Choose how long before the reset jobs may start, below what weekly use, and at
  what use of any limit they stop, the 5-hour session included. You also choose
  how many work at once and per week, and how long one works. When nothing
  starts, the page says why.
- Each job works in its own copy of the project, as a part of a
  [parallel run](#parallel-runs) named after the day. Review it, bring it back
  or remove it from there. Nothing is committed, pushed or merged.
- Nobody is there to answer, so what an agent asks for is declined and noted.
  What the project allows under **Without asking** still runs. Once you write to
  the job, requests wait for you again.
- **What ran** lists each job with its result, the files it changed, the requests
  declined and the agent's last words, and opens its conversation.
- If an agent can't report its weekly limits, as with an API key, nothing
  starts. Your spending limits hold jobs too.
- It runs in the ais of the machine it is set on. A home server's daemon keeps
  running while jobs wait. The list is kept in `desktop-backlog.json` in the ais
  data folder. The reasons are in [the design note](design/leftover-usage.md).

## Compare two agents

With both agents installed, choose **Both, compared** in New task and describe the
task. Each agent gets the same text in its own Git worktree and branch
(`ais-compare/<id>/<agent>`), started from the project's last commit, under
`worktrees/` in the ais data directory. Uncommitted changes in your project are not
included, and the agents cannot touch each other's files or your working tree.

Both conversations open side by side in the sidebar and work like any other
conversation: answer approvals, send follow-ups, commit, or open a pull request from
their branch. **Compare** in either header shows both sides: status, the files each
changed with line counts measured from the starting commit (including commits an
agent made), and both diffs of a file next to each other.

**Use this version…** copies one side's changes into your project's working tree
after a confirmation. Nothing is committed. If your project has its own uncommitted
changes in any of those files, or the changes no longer apply, nothing is copied
and the dialog says why. **Remove comparison…** deletes both worktrees and branches
and closes both conversations after a confirmation; changes that were not copied
or committed and pushed are lost.

## Start or continue a conversation

1. Open **History** and, if you like, pick a project in the top bar. Filter by
   titles, project paths, branches, tags and conversation contents; use the agent
   filters to narrow results.
2. Select a saved conversation to preview it. The preview reads like an open
   conversation: tool calls as steps such as "Run `npm test`" with their results,
   long runs of steps folded to a summary, and the time of each message. **Continue in app** opens that
   provider's saved session in its recorded directory. Codex lets only one program write to a
   conversation at a time. While a Codex conversation is shown, ais checks
   whether another program (the Codex app, `codex` in a terminal) has it open,
   using macOS's `lsof` read-only, and says so above the message box; it checks
   again when a turn ends, when the window comes back, on **Check again**, and
   just before sending, so a message that would be refused stops at once. Close
   it there and send again; your message stays in the conversation.
3. For a fresh conversation, choose **New task** (**⌘N**). Describe the task,
   select a project and agent, then **Start task** (**⌘⏎**): the conversation is
   created and your message is sent in one step. Leave the task empty and choose
   **Start in app** to open the conversation without sending anything. Use
   **Browse** to choose another folder. The app remembers the twelve most recently
   added project folders, and preselects the agent you last started in a project.
   If the first message cannot be sent, the conversation still opens with your
   text in its message box.
4. Type in the message box. **Enter** sends; **Shift+Enter** inserts a new line.
   A new provider process starts when you send the first message. Responses stream
   into the conversation, with tables, task lists and highlighted code blocks
   (each with a copy button). Type **@** to find a file in the project and insert
   its path; the paperclip opens the system file picker instead. Type **/** to
   find one of the agent's skills: Claude Code's skills and plugin commands, or
   Codex's skills for the project, user and system. Choosing one adds `/name`
   (Claude Code) or `$name` (Codex) to the message; it runs when you send.
   Listing skills starts no model turn. **Settings › Skills** lists every skill
   each agent has for a project. **↑** in an
   empty message box recalls your earlier messages.

   The toolbar under the message keeps to a few controls: **+** attaches
   images or mentions project files, the permission mode, the globe for Codex's
   web search, and a model pill such as "Codex demo model · High" that opens
   the model and reasoning choices. They apply from your next message.

   **Web search.** Claude Code searches and fetches pages when it needs to,
   asking first like for any other tool. Codex's web search is off unless its
   own setting turns it on; the globe button in a Codex conversation chooses,
   from the next message: Codex's own setting, **Off**, **Cached** (an index of
   pages) or **Live** (pages as they are now). The button is marked while search
   is on, and searches show as "Web" steps.

   Next to the send button, a small ring shows how full the conversation's
   context is after the agent's latest response, for example **84%**; hover it
   for the tokens ("168K of 200K"). It turns amber from 80% and red from 95%,
   when a new conversation is the way to an empty context. The figure comes
   from the agent's own token counts and is saved with the conversation;
   nothing is shown until the agent has reported it. **Session** in the details
   lists the same figure as **Context**.

   From 80%, a note above the message box offers two ways to free the context.
   Both run only when you click them, and both are also in the details panel's
   **Continue** menu.
   - **Compact**: the agent summarizes the conversation so far and carries on
     from the summary. Claude Code runs its `/compact`, and Codex its own
     compaction. This is a turn, shown as `/compact` and then a "Compacted"
     step. Every message stays in ais; only the agent's context shrinks, and
     the ring is blank until the agent reports again.
   - **Continue in a new conversation**: opens a new conversation with the same
     agent, its message box holding a summary like **Continue with…**. Nothing
     is sent. The two link to each other under the title.

   The note is hidden while the agent works. Dismissing it hides it until the
   context passes 95%.

   While the agent works, **Enter** (or **Queue**) queues your message instead:
   it shows above the box and is sent when the response ends normally. More
   messages join it. If the response is stopped or ends with an error, it is held
   as **Not sent** with **Send now**, **Edit** (back into the box) and
   **Discard**. A queued message is kept on this Mac; one left from before ais
   quit is held, never sent on its own. Images can only be sent once the
   response ends.

   To show the agent a screenshot, paste it into the message box, drop image
   files onto it, or use the image button. Up to six PNG, JPEG, GIF or WebP
   images of at most 5 MB each can go with one message. They are checked by
   their contents, stored with the conversation under `attachments/` in the ais
   data directory with owner-only permissions, and given to the agent with your
   message. Attached images are not part of the saved draft.

   Consecutive tool calls are grouped into one block with a row per step. A row
   says what was done and to what, for example "Read `src/checkout.ts`" or "Run
   `npm test`"; expand it for the output. Edits show how many lines changed and
   expand to the removed and added lines; the latest edit in a block starts
   expanded. Once a turn is done, a block of more than three steps folds to one
   line such as "7 steps · 2 edits · 3 commands · 1 failed"; the turn still
   running stays open.

   Your messages longer than about twelve lines and code blocks longer than 30
   lines are folded with **Show more** / **Show all N lines**. **⌘F** still finds
   text in folded parts and opens them at the match; the output of closed steps
   stays out of the search, as before. Each message shows when it arrived (older
   saved messages may have no time), and **Reuse this message** (the pencil on
   your messages) puts its text in the message box after anything you have
   already written there, without sending it.
5. Answer questions or choose **Allow once** / **Deny** on approval cards. While
   focus is inside a card, **Enter** allows a simple request and **Esc** denies it.
   A command request shows the command and the agent's reason. When the agent
   itself offers a wider grant, the card has a third button and says exactly what
   it does: Claude Code's **Always allow in this project** makes Claude Code add
   the rule to the project's `.claude/settings.local.json`; Codex's **Always allow
   this command** makes Codex add a rule to its own settings. ais passes the
   agent's offer back unchanged and keeps no approval rules of its own; a request
   that offers nothing wider has only the one-time buttons.
6. Choose a **permission mode** in the message box before sending. **Plan** lets
   the agent read and propose but change nothing (Claude Code's plan mode; a
   read-only sandbox for Codex). Claude Code also has **Ask** (the default),
   **Auto-edit**, which stops asking about file edits but still asks before
   commands, and **Auto**. Codex's **Default** already edits inside the project
   and asks for anything beyond it. When Claude Code presents a plan, the card
   shows it and says which mode approving it returns to: the one the
   conversation had before Plan. The mode applies from the next message and
   cannot be changed during a response. Modes that skip all permission checks
   are not offered.

   **Auto** is Claude Code's own auto mode: its automatic check reviews actions
   instead of you and blocks what it finds risky, so most commands run without
   an approval card. Some actions still ask, such as those your own `ask` rules
   name. It is never the default; choose it per conversation. It suits a machine
   reached over SSH, where the "always allow" rules saved on this Mac do not
   apply: Claude Code keeps those in each project's `.claude/settings.local.json`,
   which normally is not in Git. An older Claude Code without Auto is refused
   when you choose it. If Claude Code turns Auto down for another reason, such as
   the model or a setting, the message runs in Ask and a note above the message
   box says why.
   Approvals retain the installed agent's normal permission behavior; ais does
   not bypass permissions. Unsupported requests fail closed and may require the CLI.

Switch conversations in the sidebar or return to **History** while an agent works.
**⌘K** opens the command palette (it also searches the text of conversations and opens one at the matching message), **⌘N** opens New task, and **Esc** closes
dialogs. History refreshes when a response finishes; the refresh button rescans
manually. **⌘1**–**⌘9** switch to an open conversation by its place in the
sidebar, **⌘F** finds text in the open conversation, and **⌘,** opens Settings,
which lists all shortcuts.

**⌘B**, or the button left of the project picker, narrows the sidebar to icons:
every page, each agent and each open conversation stay one click away, with their
names in tooltips, and a count of conversations that need you stays on the
Agents board icon. The **Agents** section and each project's group of open
conversations fold with their headings. A folded group still shows the
conversation that is open, and says how many it holds and how many need you. The
app remembers these choices on this Mac.

Sidebar rows show conversation titles, the agent, and working, waiting or error
states in words. **↑/↓**, **Home**, and **End** move between open conversations
when a row has keyboard focus. Close a stopped or idle conversation with its close
button; saved work and drafts remain available. A busy conversation asks you to
stop the response first.

When you scroll back through a conversation, new messages keep your reading
position. **Jump to latest** returns to the newest reply and resumes following.
Tool activity stays collapsed until opened. The composer and its model settings
remain available while reading longer replies.

Use **Pinned** or **Live** above history to narrow the list; their counts follow
the current project, agent, and search. Choose **Pinned · Recent**, **Oldest first**,
or **Title A–Z** to sort. Recent order keeps pinned conversations first. **Clear
filters** resets search, agent, and status while keeping the selected project.
The filter's clear button (or **Esc** in the filter) clears just the query.

Press **↓** in the filter to enter the list. **↑/↓**, **Home**, and **End** select and
preview conversations; **Enter** continues the focused conversation in the app.
Tab moves to the other controls. Rename, pin and tag the selected conversation from
its preview, or with `ais rename`, `ais pin` and `ais tag` in the CLI; both edit
the same ais annotations.

![Session history with status filters and sorting](screenshots/desktop-history.png)

**Stop response** asks first, then terminates that response's local process group. Files already
changed remain changed; stopping is not an undo. Send a new message to continue
using the provider's saved session. Up to eight responses can run concurrently,
with up to 100 open conversations. Continuing an already-open native session selects the
existing conversation instead of creating another copy.

Unsent messages are saved on this Mac as you type, separately for each desktop
conversation. Closing a conversation or restarting the app keeps the draft. It is cleared
after a successful send or when you choose **Discard draft**; a failed send keeps
the text. Drafts use the app WebView's local storage, separate from provider
transcripts and `desktop-chats` records. Clearing the app's website data removes
them. If storage is unavailable or full, the composer tells you to keep a copy;
you can still write and send messages.

Open conversations and review metadata persist across restarts. Closing a
conversation hides it and retains its local record. Normal provider conversations can be reopened from
History; a review can also reopen its original conversation.

Choose **Saved work** at the top of History to find desktop conversations and independent reviews, including closed ones and fresh
conversations that have not sent a message yet. Filter by project or type, or
search titles, project paths and agents. The list includes review completion,
finding/sent counts and file counts.

**Reopen** restores the same conversation and its saved state; **View** selects an
already open one. Neither starts an agent or consumes model usage. Reviews retain their
captured diff and findings, including sent markers, even if their project folder
has moved or is temporarily unavailable. Sending messages or requesting fixes
still requires an available project and the normal snapshot checks. Opening a
review's **Original conversation** link also saves that conversation's reopened state.
Use **Esc** or the close button to leave the library. Native provider sessions
remain available from History as before.

![Saved desktop conversations and reviews](screenshots/desktop-saved-workspace.png)

Quitting asks for confirmation if an agent is running. **Cancel** keeps the app
open; **Quit and stop agents** stops the local processes. Files the agents already
edited, conversations, drafts and review snapshots are kept. **Stop response** in
a conversation asks in the same way before ending a response. Running responses do
not survive an app restart. An interrupted conversation shows a stopped state, with no
stale approval buttons. Existing external terminal processes are not attached;
avoid simultaneously continuing the same native session in two applications.

## Choose a model and reasoning effort

The composer has **Model** and **Reasoning** selectors. Model names and supported
effort levels come from the installed agent; they are not a fixed list in ais.
Choose a model, then an effort level if that model supports it. Changing models
resets the effort override. **Agent default** leaves the choice to the provider's
settings; explicitly returning Codex to default resolves its configured model and
supported default effort, so a prior ais selection is not silently retained.

Choices are saved per conversation and applied to the next message, including
when continuing the same native session. Controls are disabled while a response
is running and while a setting is being saved. Existing conversations without
saved model preferences keep the provider's inherited behavior.

In the review preview, **Reviewer model** and **Reasoning** are separate choices.
They are remembered on the original conversation for future reviews. Sending
findings back uses the original conversation's coding model preferences.

A reply's model label comes from the agent's reported model, including reported
reroutes; it is not copied from the selection menu. Older imported messages or
provider events without model metadata may have no label. Completed reviews
show their reported model in the review banner.

**Refresh** reloads the catalog. Lists are otherwise cached for five minutes,
scoped by provider and project; reviewers use the same empty-directory scope as
review execution. Discovery initializes the CLI and requests metadata without
sending a prompt. Account restrictions still apply: a catalog entry is not proof
that a request will be authorized. Provider failures appear in the conversation.
An unavailable saved model stays visible until you select a replacement; ais does
not silently replace your saved choice.

If discovery fails, the picker shows the error and retains an **Agent default**
option. You can clear overrides or retry discovery after fixing the CLI. Models
with no advertised effort levels expose only the default effort. Cost estimates
and account usage displays are not part of these controls.

## Review with the other agent

The diff preview shows the selected file and added/removed line counts.
Use **↑/↓**, **Home**, and **End** in the file list to switch files, or click a
finding's file/line link to focus its location. **Wrap lines** makes long patches
easier to read. At larger window sizes, the **Files** slider adjusts the file
panel width. The code area is keyboard focusable for scrolling.

For example: implement with Codex, review with Claude Code, then return selected
findings to Codex for investigation and fixes. The reverse direction also works.

1. Finish or stop the original response, then click **Review with Claude Code**
   or **Review with Codex** in its header.
2. Inspect the file-by-file diff preview. The scope is **all current uncommitted
   changes relative to HEAD** in the Git working tree: staged, unstaged and eligible
   untracked files. A conversation in its own copy is reviewed from the commit the
   copy started at, so commits its agent made there are included. This may include your own edits and changes from other tools.
   It is not limited to edits attributed to the selected conversation.
3. Click **Send snapshot**. This sends the displayed patch to the other provider
   using its installed account and can consume that provider's usage allowance.
   A separate review tab appears. The reviewer receives a fixed snapshot and is
   instructed to analyze it without editing or running commands. It runs from an
   empty temporary directory; Codex uses its read-only sandbox and Claude runs
   with tools, MCP servers and slash commands disabled.
4. Read the summary and findings. Click a file/line link to see its location in
   the captured diff. Findings are suggestions, not proof that an issue exists.
5. Select findings and click **Send findings**. The original conversation receives
   a request to verify them, fix valid issues and run relevant checks. Its normal
   approval flow remains active. This does not apply a patch automatically.

The app checks the snapshot again before starting the review and before sending
findings back. If the working tree changed, capture a fresh review. A preview is
single-use and expires after ten minutes. Already-sent findings cannot be sent
again through the same review.

Review requires a Git repository with an initial commit. Each snapshot is limited
to 100 changed files and 512 KiB of diff text; unlike reading the changes, a
review is never partial, so larger changes are refused. Binary contents and non-regular
untracked files are omitted with warnings; ignored files are excluded. Large
changes must be narrowed first. Findings must reference files and visible lines
in the snapshot, or use line zero for a file-level observation. Invalid reviewer
output is shown as an error and cannot be handed back as accepted findings.

## Parallel runs

**New parallel run** at the top of the Agents board starts one conversation per
task, each in its own copy of the project from the last commit, like **Work in a
separate copy**. The run's name groups them: each board card shows it, and
**Show** on the board filters to one run. Review, bring back and remove each
task's copy on its own; nothing is merged or committed for you. No tmux is
needed.

Limits are set before the run starts, and ais keeps them even with the window
closed. Agents' approvals still come to you.
- **Agents at once** (default: all): parts beyond it wait with their task and
  start, in order, as others finish.
- **Time per part** (default: 30 minutes): a part's working time across its
  turns. A part that reaches it is stopped.
- **Turns per part** (default: 3): the messages a part takes, its task
  included. A part that has used them takes no more.

The run's summary shows what each part has used. **Lift limits** removes a
part's time and turn limits. If nothing in the run is working while parts still
wait, for example after ais restarted, **Start waiting parts** starts them.

**Review N parts with the other agent…** sends each finished part's changes to
the other agent for an independent review: Claude Code reviews Codex's parts,
and the reverse. It asks first, since this uses that agent's account. Each
part's row then shows the review's result, with **Open review** to choose which
findings go back. A part with unsent P1 findings is not brought back until it
has had another turn. A part can be reviewed again after a new turn.

## Terminal runs

Runs started with `ais run` in the terminal use Git worktrees and tmux windows.
The desktop app no longer starts them; choose **Terminal runs** at the top of the
Agents board to monitor saved ones. Filter by project, select a run and task, then choose **All changes** or
a changed file. The dashboard shows the pane's process state, exit code, current
branch, worktree path, changed files and separate event/silence alerts. Missing
worktrees are reported per task; Git review remains available when tmux cannot
be inspected. Status refreshes every five seconds while the dashboard is open,
preserving task and file selection. **Refresh now** also reloads saved manifests.

**Copy terminal command** copies a tmux command for the selected task when its
pane is available. Paste it into a new terminal outside an existing tmux session
to answer questions or approvals in the agent's normal UI. The ais CLI is not
required. Copying does not execute the command or start another agent.

**Stop run…** opens a confirmation before terminating that run's tmux session.
Branches, worktrees and saved changes remain. A daemon-backed provider may
continue after its terminal exits; pane state and alerts do not prove it has
finished or is still waiting. Stop or pause agents before treating a diff as
final. A stopped run remains reviewable. Patch display is limited to 512 KiB;
select a file or use `ais run diff <id>` for the complete output.

![Desktop parallel run status and file review](screenshots/desktop-runs-light.png)

The fixture-only browser check is reproducible with:

```sh
AIS_PLAYWRIGHT_MODULE=/tmp/ais-ui-check/node_modules/playwright/index.mjs \
  node scripts/run-screenshots.mjs
```

It checks task/file selection, refresh, missing worktrees, explicit stop
confirmation, that the page starts no runs, and the minimum window size, without
launching a provider or tmux. `AIS_SCREENSHOT_DIR` chooses an output directory.

## Other machines

The app can work on another computer's Claude Code and Codex, such as a Linux
home server reached over Tailscale, as it does on this Mac: its sessions and
conversations, changes, checkpoints, commits and pull requests, reviews, work
copies and comparisons, guided tasks, parallel and terminal runs, project
commands, terminals, saved prompts, project instructions, skills, usage,
spending limits and scheduled tasks. Everything runs on that machine with its
own tools and sign-ins: `git`, `gh` for GitHub, and `tmux` for parallel runs.
Only what needs this Mac itself stays here: the folder and file dialogs, Finder,
notifications and the Dock, which cover every machine. This Mac needs no setup and stays the default.

**Set up the machine once:**

1. Install the agents you use there and sign in to them on that machine, over SSH if you like: run `claude` and sign in with `/login`, and
   run `codex login --device-auth`, which shows a link and code to open in a
   browser on any device. Settings → Agents says when an agent there is not
   signed in.
2. Make sure `ssh <host>` reaches the machine from Terminal on this Mac: with a
   key, an SSH agent such as 1Password's, or Tailscale SSH. A `Host` entry in
   `~/.ssh/config` gives it a short name:

   ```sshconfig
   Host homeserver
     HostName homeserver.tailnet-name.ts.net
     User me
   ```

3. On Linux with systemd, run `loginctl enable-linger` on the machine once.
   Otherwise systemd can end your processes when you log out
   (`KillUserProcesses=yes`), and agents working there stop with them. If it is
   refused, run `sudo loginctl enable-linger $USER`.

**Add it in the app:** Settings → Machines → **Add machine**. Enter the SSH host
(what you type after `ssh`), optionally a name, and the path of `ais` there if it
is not on its PATH or in `~/.local/bin`, `~/go/bin`, Homebrew's folders or
`/usr/local/bin`. If ais is not there yet, **Install ais** sends this app's own
ais to the machine (see below); you can also install it yourself from a release
archive (see [Usage](USAGE.md)) or with
`go install github.com/caanmert/ai-session-tool/cmd/ais@latest`.
**Test connection** connects and reports the ais version and
system it found; when ais is missing there, or is another version of this app's
own, it offers **Save and install ais** (or **Save and update ais**). Then choose the machine at the top of the sidebar. A window
shows one machine at a time; the switcher appears once there is another machine,
and the app opens on the machine it showed last.

The app runs the system `ssh` with keep-alives every 15 seconds and connection
sharing, so your `~/.ssh/config`, ProxyJump and SSH agent apply
as in Terminal. On the machine it runs `ais serve --stdio`, which starts that
user's `ais daemon` when needed; see [the daemon](USAGE.md#the-daemon-for-the-desktop-app-on-another-machine).
This Mac keeps only the machine settings (`machines.json` in the ais data
directory) and its own window state: drafts and layout are kept per machine.
Everything else stays on the machine.

**Working there.** Add a project with **+** or **Browse…** in New task: the
window lists the machine's folders, starting at your home folder, with Git
repositories marked, and you can type a path. Conversations run in that
machine's `ais daemon`, so a turn keeps going when the Mac sleeps, the network
drops or the app quits; open the machine again to see where it is and answer
what waits for you. Images you attach are sent over the connection. Type `@` to
mention a file there. Scheduled tasks you add for a machine run there, on its clock.
Its daemon keeps running while a task, or a usage window setting, is turned on; it stops after 10 idle
minutes only when none is on, no agent works and no window is connected. After
the machine restarts, tasks wait until the app connects again, unless **Start ais
when this machine starts** is on (see below). Notifications name their conversation's machine: clicking one
shows that machine.

Runs use `tmux` on the machine; **Copy terminal command** copies an
`ssh -t <host> 'tmux attach …'` command to paste into Terminal on this Mac.
Terminals read their output by cursor over the connection, so a terminal picks
up where it was after a reconnect; on a slow link, typing echoes after a round
trip.

**Starting with the machine.** Settings → Machines → **Start ais when this machine
starts** has systemd start that machine's `ais daemon` at boot, so scheduled tasks
and usage window messages run after a restart or a power cut without this app. It
needs Linux with systemd, and lingering (step 3 above); the setting shows whether
it is on and says when lingering is off. It keeps the `PATH` ais has when the app
connects, so agents are found as before, and follows updates of ais. API keys and
other variables that can hold secrets are not copied; the setting names them and
the file to add them to. Turning it off leaves the running daemon and its agents
alone. The command there is `ais daemon install`; see
[the daemon](USAGE.md#the-daemon-for-the-desktop-app-on-another-machine).

**Questions ssh asks.** When you choose a machine, ssh may ask whether to trust
a host key it has not seen, or for your key's passphrase. The app shows the
question in a dialog with ssh's own text, including the key's fingerprint, and
passes your answer to ssh as its `SSH_ASKPASS` program; nothing is kept. A
trusted key goes into `~/.ssh/known_hosts` as in Terminal. A **changed** host
key is never accepted: fix `known_hosts` in Terminal. Background reconnects
never ask; they wait until you choose the machine again.

**Reconnecting.** When the connection to the shown machine drops, the window
keeps what it showed, dimmed and read-only, under a **Reconnecting to …**
banner, and the app tries again after 1, 2, 4… seconds, up to 30, with some
jitter. It tries at once when the Mac wakes from sleep, the network comes back,
or you click **Try now**. A refused login or an unknown host key stops the
retries and shows the problem. Work on the machine goes on meanwhile.

**Alerts from every machine.** While the window shows one machine, the app
checks the conversations open on the others, and on This Mac, every 10 seconds,
over connections it already has, and once for each other saved machine after it
opens. The Dock count adds them up, and notifications say which machine needs
you; clicking one shows that machine.

**Installing and updating ais.** The app carries ais for Linux and macOS on
Intel and Apple processors, built from the same commit as the app, so the
version on the machine matches the app exactly and the machine needs no
internet access. **Install ais** in Settings → Machines, or on the error screen
when ais is missing or too old there, copies it over SSH to
`~/.local/share/ais/server/<build>/ais`, checks that it runs, and connects. After
the app is updated, a machine with only an earlier version's build asks for
**Update ais**: one click installs this version's build next to it. The
app looks there first. Each build has its own folder, so a daemon still running
an older one keeps it until it stops; the app keeps the two newest builds. It
adds about 74 MB to the app.

When a machine can't be shown, the window says why, with the end of ssh's own
message: the host could not be found or reached, it refused the login, its host
key is unknown or changed, `ais` was not found there, or its ais needs updating
(or this app does). **Install ais** or **Update ais** fixes a missing or old ais; **Try again**
connects anew; **Back to This Mac** returns.

## Agent discovery and local data

Finder does not load shell startup files. The app checks its inherited `PATH`
plus `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin` and standard system
locations. For custom installations, launch from a configured terminal:

```sh
./desktop/build/bin/ais-desktop.app/Contents/MacOS/ais-desktop
```

The app honors `CODEX_HOME`, `CODEX_SQLITE_HOME`, `CLAUDE_CONFIG_DIR`,
`AIS_CACHE_DIR` and `AIS_DATA_DIR`. Provider processes inherit your environment and
use their own sign-in. Recent projects live in `desktop-projects.json` under the
ais data directory. Desktop conversations and captured review patches are stored
in `desktop-chats/*.json` in that directory, using owner-only file permissions.
These records can contain source code, prompts and tool output. Provider-native
transcripts remain in the provider's own store.

The history preview contains up to 200 recent messages, each capped at 20,000 bytes.
A conversation in the app retains up to 5,000 messages / 8 MiB of message text,
with individual messages capped at 100,000 bytes. A notice indicates shortened
history. Opening a conversation reads its newest 300 messages; **Show earlier
messages** reads older ones as you need them, and jumping to a search result or
**Copy as Markdown** reads whatever they need. Embedded
HTML and remote images are not activated; links render as text. The provider's
native saved conversation is unaffected by display limits.

If startup fails, check installation and sign-in in the agent's CLI. `ais setup`
and `ais doctor` provide provider diagnostics. Restore moved or missing project
folders before continuing their sessions. **Reconnect** retries the desktop state
connection; it does not restart a failed model response. An initialization timeout
or unsupported protocol usually means the CLI needs attention or an update.

Git worktrees and nested repositories remain separate projects. Without Git,
projects match their exact directory. Archived native sessions are hidden. CLI
renames, pins and tags appear after refreshing.

## Development and validation

```sh
cd desktop/frontend
npm ci
npm run lint
npm run format:check
npm test
npm run build
cd ..
go vet ./...
go test -race ./...
wails dev
```

After a frontend build, `sh scripts/ui-check.sh` (from the repository root, with
Google Chrome installed) runs the fixture-based browser checks in light and dark:
text contrast, overflow and the 960×640 minimum window. CI runs the same script.
It installs a pinned Playwright into a temporary folder unless
`AIS_PLAYWRIGHT_MODULE` points at one, and writes captures to
`AIS_SCREENSHOT_DIR` if set.

Build the frontend before ordinary Go tests because the app embeds `frontend/dist`.
`wails dev` starts Go and Vite together; opening Vite alone does not provide the
native bridge. The backend is `internal/workspace` in the root module and has no
window code; `desktop/` is the window around it. `frontend/src/api.ts` defines
the typed API. Workspace methods go through one binding,
`Call(machine, method, args)`, to the workspace's dispatcher, which runs the
method on this Mac ("local"). Only what the window itself does is bound directly:
dialogs, Finder, notifications, the Dock, appearance and opening links
(`windowMethods`). `desktop/bindings_test.go` checks both lists against the Go
code. Production builds skip unused generated bindings; Go and frontend API types
must be updated together. Test doubles provide `Call` too: `frontend/src/fakeDesktop.ts`
and the screenshot scripts.

Codex uses the [app-server protocol](https://learn.chatgpt.com/docs/app-server).
Claude Code uses its bidirectional stream-JSON CLI interface, including the
[streaming output](https://code.claude.com/docs/en/agent-sdk/streaming-output) and
[user-input control flow](https://code.claude.com/docs/en/agent-sdk/user-input).
The conversation view does not poll on a timer. `ReadChat` waits in the backend
until the conversation changes (up to 20 seconds), then returns only the messages
changed since the caller's version; the frontend merges them and re-renders only
those rows (`frontend/src/chatUpdates.ts`). If a partial update does not fit, the
frontend reads the whole conversation again.

At startup, and from **Settings › Agents › Check again**, the app asks each
installed agent for its version and whether it still accepts the options ais
starts it with (`claude … --version` with the conversation options, and
`codex app-server --help`). This contacts no model. Settings shows the version
and reports **Not compatible** with the tool's own error if an option is rejected,
naming a version known to work (`testedAgentVersions` in `internal/workspace/chat_health.go`).
ais always runs the agent version installed on the Mac; it does not pin one. Claude Code's
`--permission-prompt-tool` option is not listed in its `--help`, and newer versions
list `manual` rather than `default` for `--permission-mode`; both were still
accepted by Claude Code 2.1.325 on 2026-11-14.

Each response starts a provider process, resumes its native conversation ID where
available, and reaps the process on completion or stop. CLI compatibility is
version-sensitive. On November 15, 2026, the authenticated checks passed with
Codex 0.167.1 and Claude Code 2.1.325: new/resumed conversations, explicit
model selection, saved settings and conversation recovery after restart,
stop/continue, command approval denial and acceptance, both directions of the
review-to-fix loop, Claude Code writing an "always allow" rule into a temporary
project's settings and then not asking again, and plan mode writing nothing with
either agent, and both agents naming the color of an attached image. Codex's
"always allow this command" was not exercised live, because
it would add a rule to the real Codex settings on the machine running the check. Each fix was checked independently in a temporary repository.
The checks also caught and fixed an early-stop bug: a new Claude conversation no
longer retains an unusable session ID when stopped before its first model activity.

Backend tests use real local fixture subprocesses for both providers to exercise
streaming, native resume IDs, approval decisions, duplicate requests, malformed
output, stopping, persistence and process cleanup. Temporary Git repositories
exercise diff capture, review validation, cross-provider handoff and stale-snapshot
rejection. Frontend tests cover chat, approvals, review previews, finding selection,
late responses and history workflows. Model-control tests cover catalog pagination,
unsupported choices, defaults, preference persistence, resumed sessions, provider
model reporting, save failures and separate reviewer preferences. The earlier PTY implementation and its tests
remain available internally; the main UI now uses structured chat.

### Live compatibility checks

Ordinary `go test` skips authenticated checks. To repeat them from `desktop/`,
install and sign in to both CLIs, ensure `node` and `git` are on your PATH, then run:

```sh
AIS_TEST_INSTALLED_MODELS=1 go test -run '^TestInstalledModelCatalogs$' -v -count=1
AIS_TEST_LIVE_AGENTS=1 go test -run '^TestLive' -v -count=1 -timeout=15m
```

The first command queries catalogs without model turns. The second consumes real
model usage and creates native provider sessions. It uses temporary projects and
temporary app state, stops long responses as soon as output begins, and approves
only a fixed `printf` command or narrowly scoped fixture edits/test commands.
Provider-native session history may remain after the temporary projects are removed.
Unexpected approval requests fail the check without being granted. Select one
check/provider with Go's subtest filter, for example
`-run '^TestLiveStopFirstTurn$/claude$'`.

These are backend integration checks, not native window automation. Before release,
also manually check folder selection, tab switching, resizing, quit confirmation,
and the rendered live chat, approval and review controls in the macOS app.

For another machine, check once against a real Linux host with both agents
signed in (`ais` and the agents installed as in [Other machines](#other-machines)):
add the machine and **Test connection**; add a project with the folder browser;
start a Claude Code and a Codex conversation, attach an image, mention a file
with `@` and answer an approval; while one works, turn Wi-Fi off or quit the
app, then reconnect and see the turn finished or waiting; run a scheduled task
now and see its conversation appear; and check that `ais daemon status` on the
machine lists the running agents. Then, over Tailscale: open a terminal and
check that typing feels immediate; start a parallel run (tmux installed there),
copy its terminal command and attach from Terminal on this Mac; commit, open a
pull request with `gh` signed in there, and bring back a work copy. With a
packaged app: remove the machine's ais and use **Install ais**; remove its line
from `~/.ssh/known_hosts` and use a key with a passphrase, then choose the
machine and answer both questions; sleep the Mac while a machine is shown and
see the banner, then the app reconnect on wake; and let a conversation on the
machine wait for you while This Mac is shown, and see the notification and Dock
count. For starting with the machine: turn it on in Settings → Machines, add a
scheduled task due a few minutes later, quit the app and restart the machine;
after the task's time, `ais daemon status` there shows a daemon started at boot,
and the app shows the task's conversation. Update ais from the app and check that
status names the new version, then turn the setting off. The automated stand-ins are the `OverSSH` tests and the reconnect,
askpass and install tests in `internal/remote`, which run fake agents, a fake
`tmux` and real Git through a fake `ssh`, and the reconnect and prompt tests in
`desktop`.

### Reproduce the screenshots

With Google Chrome installed, start `npm run dev -- --port 5183` in
`desktop/frontend`. In another terminal, install Playwright into a temporary
folder and run the fixture-based visual check from the repository root:

```sh
npm install --prefix /tmp/ais-ui-check --no-audit --no-fund playwright@1.58.2
AIS_PLAYWRIGHT_MODULE=/tmp/ais-ui-check/node_modules/playwright/index.mjs \
  node scripts/desktop-screenshots.mjs
```

This replaces the desktop screenshots with fresh renders, checks a
960×640 viewport, and writes a small-window capture into the system temporary
directory. It injects fictional provider responses into a fresh browser context;
it does not read real conversations or contact an AI provider.

Repeat with `AIS_APPEARANCE=dark` to capture the dark screenshots and run the same
checks in that appearance. The script checks real rendered text contrast,
appearance persistence across reload, system appearance changes, approval/error
states, and the minimum window size. `AIS_SCREENSHOT_DIR` selects a different
output folder for validation without replacing documentation images.

## Current scope

The desktop app provides history browsing, graphical conversations and a
cross-provider review/fix workflow and parallel-run dashboard on macOS. Titles,
pins and tags can be edited from the History preview; they are ais annotations
shared with the CLI, and the agent's own transcript is not changed. The paperclip
in the composer adds the paths of chosen files to your message; the agent opens
them itself and nothing is uploaded. Other machines are reached over SSH and
offer the same workspace ([#221](https://github.com/caanmert/ai-session-tool/issues/221)).
Image and binary attachments, full provider
slash-command
parity, Windows/Linux support, and signed releases remain
future work. The CLI retains its session-management and parallel-task workflows.
