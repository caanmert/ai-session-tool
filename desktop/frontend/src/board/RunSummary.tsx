import { useEffect, useState } from "react";
import AgentMark from "../AgentMark";
import Icon from "../Icon";
import { api, errorText, toolLabel, type ChatState } from "../api";
import { conversationStatus } from "../chat/conversation";
import ConfirmDialog from "../ui/ConfirmDialog";
import { plural } from "../ui/format";
import { partReview, reviewable } from "./partReview";
import { checkFailed, checkWords, useRunChecks } from "./useRunChecks";

const busy = (chat: ChatState) =>
  chat.status === "running" || chat.status === "stopping";
const waiting = (chat: ChatState) => !!chat.limits?.waiting;

/**
 * What a part has used of its limits, and whether it reached one. Working
 * time is counted when a turn ends.
 */
export function limitWords(chat: ChatState) {
  const limits = chat.limits;
  if (!limits || limits.waiting) return { words: "", reached: false };
  const sent = limits.sent || 0;
  const minutes = limits.minutes || 0;
  const turns = limits.turns || 0;
  const used = Math.floor((limits.worked || 0) / 60_000);
  if (limits.timedOut)
    return { words: `Stopped at the ${minutes}-min limit`, reached: true };
  if (!busy(chat) && turns && sent >= turns)
    return { words: `Used all ${plural(turns, "turn")}`, reached: true };
  if (!busy(chat) && minutes && used >= minutes)
    return { words: `Used all ${minutes} min`, reached: true };
  const words = [
    turns ? `Turn ${Math.min(sent, turns)} of ${turns}` : "",
    !minutes
      ? ""
      : busy(chat)
        ? `${minutes}-min limit`
        : `${used} of ${minutes} min`,
  ].filter(Boolean);
  return { words: words.join(" · "), reached: false };
}

/** What each part changed, read from its copy: paths, or why not. */
type Changes = { files: string[]; partial: boolean } | { error: string };

/**
 * Which other parts changed each part's files. Only parts whose changes
 * were read count; a file changed by two parts can't come back from both.
 */
export function overlaps(changes: Record<string, string[]>) {
  const byFile = new Map<string, string[]>();
  for (const [id, files] of Object.entries(changes))
    for (const file of files)
      byFile.set(file, [...(byFile.get(file) || []), id]);
  const result: Record<string, { file: string; with: string[] }[]> = {};
  for (const [file, ids] of byFile)
    if (ids.length > 1)
      for (const id of ids)
        (result[id] ||= []).push({
          file,
          with: ids.filter((other) => other !== id),
        });
  return result;
}

/**
 * A parallel run at a glance, above the board when one run is shown: what
 * each part changed, which parts touch the same files, and bringing back the
 * finished parts that don't. Nothing is committed or merged.
 */
export default function RunSummary({
  run,
  chats,
  reviews = [],
  onOpen,
}: {
  run: string;
  chats: ChatState[];
  /** Review conversations of the parts, by the other agent. */
  reviews?: ChatState[];
  onOpen: (id: string) => void;
}) {
  const [changes, setChanges] = useState<Record<string, Changes>>({});
  const [revision, setRevision] = useState(0);
  const [confirming, setConfirming] = useState(false);
  const [working, setWorking] = useState(false);
  const [result, setResult] = useState("");
  const [limitError, setLimitError] = useState<Record<string, string>>({});
  const [starting, setStarting] = useState(false);
  const [askReview, setAskReview] = useState(false);
  const [reviewing, setReviewing] = useState(false);
  const checks = useRunChecks(chats);
  // Read again when a part starts or stops working.
  const states = chats.map((chat) => `${chat.id}:${chat.status}`).join();
  useEffect(() => {
    let active = true;
    for (const chat of chats) {
      if (busy(chat) || waiting(chat) || !chat.copy) continue;
      api
        .CopyChanges(chat.id)
        .then((snapshot) => {
          if (!active) return;
          setChanges((all) => ({
            ...all,
            [chat.id]: {
              files: snapshot.files.map((file) => file.path),
              partial: !!snapshot.partial,
            },
          }));
        })
        .catch(
          (e) =>
            active &&
            setChanges((all) => ({
              ...all,
              [chat.id]: { error: errorText(e) },
            })),
        );
    }
    return () => {
      active = false;
    };
    // chats is read through states, which changes when a part's state does.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [states, revision]);

  const read: Record<string, string[]> = {};
  for (const chat of chats) {
    const change = changes[chat.id];
    if (change && "files" in change && !busy(chat))
      read[chat.id] = change.files;
  }
  const clashes = overlaps(read);
  const reviewOf = Object.fromEntries(
    chats.map((chat) => [chat.id, partReview(chat, reviews)]),
  );
  const titleOf = (id: string) =>
    chats.find((chat) => chat.id === id)?.title || "another part";
  const ready = chats.filter((chat) => {
    const change = changes[chat.id];
    return (
      !busy(chat) &&
      change &&
      "files" in change &&
      !change.partial &&
      change.files.length > 0 &&
      !clashes[chat.id] &&
      !chat.copy?.brought &&
      !checkFailed(checks.checks[chat.id]) &&
      !reviewOf[chat.id]?.blocking
    );
  });
  const running = chats.filter(busy).length;
  const queued = chats.filter(waiting);
  const finished = chats.filter(
    (chat) => !busy(chat) && !waiting(chat) && chat.copy,
  );

  const toReview = finished.filter((chat) => {
    const change = changes[chat.id];
    return (
      change &&
      "files" in change &&
      change.files.length > 0 &&
      !chat.copy?.brought &&
      reviewable(reviewOf[chat.id])
    );
  });
  const other = (chat: ChatState) =>
    toolLabel(chat.tool === "codex" ? "claude" : "codex");

  async function review() {
    setReviewing(true);
    const failed: string[] = [];
    let started = 0;
    for (const chat of toReview) {
      try {
        const draft = await api.PrepareReview(chat.id);
        await api.StartReview(draft.id);
        started++;
      } catch (e) {
        failed.push(`${chat.title || "A part"}: ${errorText(e)}`);
      }
    }
    setReviewing(false);
    setAskReview(false);
    setResult(
      [started ? `Started ${plural(started, "review")}.` : "", ...failed]
        .filter(Boolean)
        .join(" "),
    );
  }

  async function lift(chat: ChatState) {
    try {
      await api.LiftPartLimits(chat.id);
      setLimitError((all) => ({ ...all, [chat.id]: "" }));
    } catch (e) {
      setLimitError((all) => ({ ...all, [chat.id]: errorText(e) }));
    }
  }
  async function startWaiting() {
    setStarting(true);
    try {
      await api.StartWaitingParts(queued[0].id);
      setResult("");
    } catch (e) {
      setResult(errorText(e));
    } finally {
      setStarting(false);
    }
  }

  async function bringBack() {
    setWorking(true);
    const done: string[] = [];
    const failed: string[] = [];
    for (const chat of ready) {
      try {
        await api.BringBackCopy(chat.id);
        done.push(chat.title || "a part");
      } catch (e) {
        failed.push(`${chat.title || "A part"}: ${errorText(e)}`);
      }
    }
    setWorking(false);
    setConfirming(false);
    setResult(
      [
        done.length
          ? `Brought back ${plural(done.length, "part")} as uncommitted changes.`
          : "",
        ...failed,
      ]
        .filter(Boolean)
        .join(" "),
    );
    setRevision((n) => n + 1);
  }

  return (
    <section className="run-summary" aria-labelledby="run-summary-title">
      <div className="run-summary-head">
        <h2 id="run-summary-title">
          <Icon name="branch" size={14} />
          {run}
        </h2>
        <span>
          {plural(chats.length, "part")}
          {running ? ` · ${running} running` : ""}
          {queued.length ? ` · ${queued.length} waiting` : ""}
        </span>
        {!!queued.length && !running && (
          <button
            className="button secondary"
            disabled={starting}
            onClick={() => void startWaiting()}
          >
            {starting ? "Starting…" : "Start waiting parts"}
          </button>
        )}
        <button
          className="button primary"
          disabled={!ready.length || working}
          onClick={() => setConfirming(true)}
        >
          {ready.length
            ? `Bring back ${plural(ready.length, "part")} without overlaps…`
            : "Nothing to bring back yet"}
        </button>
      </div>
      <div className="run-checks">
        {checks.commands && !checks.commands.length ? (
          <span>
            The project offers no command to check with. Run one from a
            part&apos;s Run panel.
          </span>
        ) : (
          <>
            <label>
              <span>Check with</span>
              <select
                className="field"
                value={checks.command}
                disabled={!checks.commands || checks.checking}
                onChange={(e) => checks.setCommand(e.target.value)}
              >
                {(checks.commands || []).map((item) => (
                  <option key={item.command} value={item.command}>
                    {item.label} ({item.command})
                  </option>
                ))}
              </select>
            </label>
            <button
              className="button secondary"
              disabled={!checks.command || !finished.length || checks.checking}
              onClick={() => void checks.run(finished)}
            >
              {checks.checking
                ? "Checking…"
                : `Run checks in ${plural(finished.length, "finished part")}`}
            </button>
          </>
        )}
        <button
          className="button secondary"
          disabled={!toReview.length || reviewing}
          onClick={() => setAskReview(true)}
        >
          {reviewing
            ? "Starting reviews…"
            : toReview.length
              ? `Review ${plural(toReview.length, "part")} with the other agent…`
              : "No part to review"}
        </button>
      </div>
      <ul>
        {chats.map((chat) => {
          const change = changes[chat.id];
          const clash = clashes[chat.id];
          const limit = limitWords(chat);
          const verdict = reviewOf[chat.id];
          return (
            <li key={chat.id}>
              <button className="run-part" onClick={() => onOpen(chat.id)}>
                <AgentMark tool={chat.tool} dot />
                <strong>{chat.title || "New conversation"}</strong>
              </button>
              <span className="run-part-state">
                {toolLabel(chat.tool)} · {conversationStatus(chat)}
                {limit.words && (
                  <small className={limit.reached ? "reached" : ""}>
                    {limit.words}
                    {limit.reached && (
                      <button
                        className="text-button"
                        onClick={() => void lift(chat)}
                      >
                        Lift limits
                      </button>
                    )}
                  </small>
                )}
                {chat.limits?.waiting && chat.limits.held && (
                  <small className="reached">{chat.limits.held}</small>
                )}
                {limitError[chat.id] && (
                  <small role="alert">{limitError[chat.id]}</small>
                )}
              </span>
              <span className="run-part-files">
                {waiting(chat)
                  ? "Not started"
                  : busy(chat)
                    ? "Still working"
                    : !change
                      ? "Reading changes…"
                      : "error" in change
                        ? `Changes unreadable: ${change.error}`
                        : change.partial
                          ? "Too many changes to check here"
                          : change.files.length
                            ? plural(change.files.length, "changed file")
                            : "No changes"}
                {chat.copy?.brought ? " · brought back" : ""}
              </span>
              <span
                className={`run-part-check ${
                  checkFailed(checks.checks[chat.id]) ? "failed" : ""
                }`}
              >
                {checkWords(checks.checks[chat.id])}
                {checkFailed(checks.checks[chat.id]) &&
                  !("error" in checks.checks[chat.id]) &&
                  (checks.sent[chat.id] === "sent" ? (
                    <small>Failure sent</small>
                  ) : (
                    <button
                      className="text-button"
                      disabled={busy(chat)}
                      onClick={() => void checks.sendFailure(chat)}
                    >
                      Send the failure to {toolLabel(chat.tool)}
                    </button>
                  ))}
                {checks.sent[chat.id] && checks.sent[chat.id] !== "sent" && (
                  <small role="alert">{checks.sent[chat.id]}</small>
                )}
                {verdict && (
                  <small
                    className={`run-part-review ${verdict.blocking ? "blocking" : ""}`}
                  >
                    {verdict.words}
                    <button
                      className="text-button"
                      onClick={() => onOpen(verdict.chat.id)}
                    >
                      Open review
                    </button>
                  </small>
                )}
              </span>
              {clash && (
                <p className="run-part-clash">
                  <Icon name="alert" size={12} />
                  Shares <code>{clash[0].file}</code>
                  {clash.length > 1
                    ? ` and ${clash.length - 1} more`
                    : ""} with {clash[0].with.map(titleOf).join(", ")}. Bring
                  back one, then ask the other to redo its part on top.
                </p>
              )}
            </li>
          );
        })}
      </ul>
      {result && (
        <p className="run-summary-result" role="status">
          {result}
        </p>
      )}
      {askReview && (
        <ConfirmDialog
          title={`Review ${plural(toReview.length, "part")}?`}
          confirmLabel={`Send ${plural(toReview.length, "part")} for review`}
          cancelLabel="Cancel"
          busy={reviewing}
          onCancel={() => setAskReview(false)}
          onConfirm={() => void review()}
        >
          <p>
            Each part&apos;s changes go to the other agent, which reports
            findings without changing anything. This uses that agent&apos;s
            account. You choose which findings go back to a part.
          </p>
          <ul className="restore-list">
            {toReview.map((chat) => (
              <li key={chat.id}>
                <code>{chat.title || chat.copy?.branch}</code>
                <small>reviewed by {other(chat)}</small>
              </li>
            ))}
          </ul>
        </ConfirmDialog>
      )}
      {confirming && (
        <ConfirmDialog
          title={`Bring back ${plural(ready.length, "part")}?`}
          confirmLabel={`Bring back ${plural(ready.length, "part")}`}
          cancelLabel="Cancel"
          busy={working}
          onCancel={() => setConfirming(false)}
          onConfirm={() => void bringBack()}
        >
          <p>
            Each part&apos;s changes are applied to the project as uncommitted
            changes, one part at a time: all of a part&apos;s files or none, and
            never into files you have changed. Nothing is committed.
          </p>
          <ul className="restore-list">
            {ready.map((chat) => {
              const change = changes[chat.id];
              return (
                <li key={chat.id}>
                  <code>{chat.title || chat.copy?.branch}</code>
                  <small>
                    {change && "files" in change
                      ? plural(change.files.length, "file")
                      : ""}
                  </small>
                </li>
              );
            })}
          </ul>
        </ConfirmDialog>
      )}
    </section>
  );
}
