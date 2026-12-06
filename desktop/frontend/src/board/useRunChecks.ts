import { useEffect, useState } from "react";
import {
  api,
  errorText,
  type ChatState,
  type ProjectCommand,
  type ProjectRunState,
} from "../api";
import { runMessage } from "../chat/RunPanel";

/** The command to offer first: a test or check script, else the first. */
export function preferredCommand(commands: ProjectCommand[]) {
  return (
    commands.find((item) =>
      /\b(test|tests|check|verify)\b/i.test(`${item.label} ${item.command}`),
    ) || commands[0]
  );
}

export type PartCheck = ProjectRunState | { error: string };

/** Whether a part's last check ended in failure. */
export const checkFailed = (check?: PartCheck) =>
  !!check &&
  ("error" in check ||
    (!check.running && (check.stopped || check.exitCode !== 0)));

/** A part's check, in words. */
export function checkWords(check?: PartCheck) {
  if (!check) return "";
  if ("error" in check) return `Check could not start: ${check.error}`;
  if (check.running) return "Checking…";
  if (check.stopped) return "Check stopped";
  if (check.exitCode === 0) return "Checks passed";
  if (check.exitCode < 0) return "Check could not finish";
  return `Checks failed (exit ${check.exitCode})`;
}

/**
 * Checks for a run's parts: one of the project's commands, run in each
 * part's own copy only when asked, and a failure sent to the part's agent
 * only when asked. ais sends nothing on its own.
 */
export function useRunChecks(chats: ChatState[]) {
  const [commands, setCommands] = useState<ProjectCommand[]>();
  const [command, setCommand] = useState("");
  const [checks, setChecks] = useState<Record<string, PartCheck>>({});
  const [sent, setSent] = useState<Record<string, string>>({});
  const first = chats.find((chat) => chat.copy)?.id || "";
  useEffect(() => {
    if (!first) return;
    let active = true;
    api
      .ProjectCommands(first)
      .then((list) => {
        if (!active) return;
        setCommands(list);
        setCommand(
          (current) => current || preferredCommand(list)?.command || "",
        );
      })
      .catch(() => active && setCommands([]));
    return () => {
      active = false;
    };
  }, [first]);

  // Follow the checks that are still running.
  const runningIds = Object.entries(checks)
    .filter(([, check]) => !("error" in check) && check.running)
    .map(([id]) => id)
    .join();
  useEffect(() => {
    if (!runningIds) return;
    const timer = window.setInterval(() => {
      for (const id of runningIds.split(","))
        api
          .ProjectRun(id)
          .then((run) => setChecks((all) => ({ ...all, [id]: run })))
          .catch((e) =>
            setChecks((all) => ({ ...all, [id]: { error: errorText(e) } })),
          );
    }, 1500);
    return () => window.clearInterval(timer);
  }, [runningIds]);

  /** Runs the chosen command in each part's copy. */
  async function run(parts: ChatState[]) {
    if (!command) return;
    for (const part of parts) {
      try {
        const started = await api.StartProjectCommand(part.id, command);
        setChecks((all) => ({ ...all, [part.id]: started }));
        setSent((all) => {
          const next = { ...all };
          delete next[part.id];
          return next;
        });
      } catch (e) {
        setChecks((all) => ({ ...all, [part.id]: { error: errorText(e) } }));
      }
    }
  }

  /** Sends a part's failed check to its agent, as the Run panel words it. */
  async function sendFailure(part: ChatState) {
    const check = checks[part.id];
    if (!check || "error" in check) return;
    try {
      await api.SendChat(part.id, runMessage(check));
      setSent((all) => ({ ...all, [part.id]: "sent" }));
    } catch (e) {
      setSent((all) => ({ ...all, [part.id]: errorText(e) }));
    }
  }

  return {
    commands,
    command,
    setCommand,
    checks,
    sent,
    checking: !!runningIds,
    run,
    sendFailure,
  };
}
