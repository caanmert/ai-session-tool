# Spending leftover weekly usage

Design note for [#247](https://github.com/caanmert/ai-session-tool/issues/247),
26 December 2026. A plan's weekly usage that isn't spent before the reset is
lost. ais can spend some of it on jobs you wrote in advance.

## What it is

A **backlog**: a list of jobs in the order you want them, each with a project,
an agent, a mode and a text. When an agent's weekly limits are about to reset
with enough left, ais starts its jobs one after another. It works in the ais of
the machine it is set on, so a home server's daemon does it while the Mac sleeps.

## Decisions

**It is not a second orchestrator.** A job is a conversation in a work copy
([#131](https://github.com/caanmert/ai-session-tool/issues/131)) with a part's
limits. The jobs of one day form a run, so the board, the run summary, review,
bringing back and removing copies work as for any
[parallel run](../DESKTOP.md#parallel-runs). What a project allows without asking
([#135](https://github.com/caanmert/ai-session-tool/issues/135)) also covers its
jobs, including the check that sends a failure back. A scheduled task starts at a
time; a job starts when there is usage left. That trigger is all that's new.

**When jobs start.** All of these must hold for the agent:

- Every weekly limit it reports resets within N hours (24 by default).
- Before the first job, every weekly limit is used below X% (60%).
- No limit, the 5-hour session included, has reached the stop (80%). Once a first
  job ran, only the stop counts, as the jobs use some of the week themselves.
- Fewer than the chosen number of jobs ran before this reset (3) and are working
  now (1).
- Your spending limits don't hold the agent.

If the agent's usage can't be read, nothing starts. Spending limits do the
opposite, because they hold back work you already asked for. Reading usage starts
no model turn. Whenever nothing starts, the reason is kept and shown.

**What the stop can't do.** A job that is already working isn't stopped when the
limit is reached; its time limit (30 minutes) bounds what it can still take. The
default stop leaves 20% for you.

**Modes.** Plan for jobs that read, such as reviewing or triage. For jobs that
change files, Codex's default mode or Claude Code's Auto-edit, which is safe here
because the files are a copy. Claude Code's Auto isn't offered: its own check
would approve commands with nobody watching.

**Nobody is there to approve.** Requests are declined at once, not left waiting:
a waiting job would only hold its place until its time is up. The agent is told
so in advance and again with each refusal, the conversation notes what was
declined, and the summary counts it. Questions and plans are kept the same way.
Your first message to the job ends this; from then on requests wait for you.

**Nothing leaves the copy.** ais commits, pushes and merges nothing. Claude Code
is started with `git commit`, `push`, `merge`, `rebase`, `tag` and `gh` denied,
which wins over your own allow rules. Codex's sandbox keeps the network off,
whatever your settings say. If an agent commits in its copy anyway, the summary
says so. One gap remains: a rule in your own Codex settings that lets a command
run outside the sandbox without asking also applies to jobs.

**Which jobs are offered.** Four starters, which you add yourself: review recent
changes (Plan), add missing tests, fix lint warnings, and update the docs. Jobs
that need GitHub, such as reviewing pull requests or triaging issues, aren't
offered: Codex has no network and `gh` is denied. Allowing `gh` to read only
would need its own decision.

**Once or weekly.** A job runs once and is then done, or once before every reset.
A job that can't start gives way to the next one, says why, and is tried again
before the next reset.

## Not included

- Starting jobs because the 5-hour session has room. That usage isn't lost.
- Moving a job to the other agent when its own has nothing left.
- Bringing changes back without you.
