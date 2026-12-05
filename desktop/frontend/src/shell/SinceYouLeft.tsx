import { useEffect, useRef, useState } from "react";
import AgentMark from "../AgentMark";
import Icon from "../Icon";
import { toolLabel, type ChatState } from "../api";
import { conversationStatus } from "../chat/conversation";

/** How long the window must be away before a summary is worth showing. */
export const AWAY_MS = 5 * 60_000;

export type AwayKind = "needs" | "failed" | "finished" | "new";
export type AwayItem = {
  id: string;
  title: string;
  tool: string;
  kind: AwayKind;
  /** The conversation's state now, in words. */
  state: string;
};

const order: AwayKind[] = ["needs", "failed", "finished", "new"];
const busy = (status: string) => status === "running" || status === "stopping";

/**
 * What changed in the open conversations between leaving and coming back,
 * needs-you first. `before` holds each conversation's status on leaving.
 */
export function awayChanges(
  before: Record<string, string>,
  chats: ChatState[],
): AwayItem[] {
  const items: AwayItem[] = [];
  for (const chat of chats) {
    const was = before[chat.id];
    const now = chat.status;
    let kind: AwayKind | undefined;
    if (now === "waiting" && was !== "waiting") kind = "needs";
    else if (now === "error" && was !== "error") kind = "failed";
    else if (was === undefined) kind = "new";
    else if (busy(was) && (now === "idle" || now === "stopped"))
      kind = "finished";
    if (kind)
      items.push({
        id: chat.id,
        title: chat.title || "New conversation",
        tool: chat.tool,
        kind,
        state: conversationStatus(chat),
      });
  }
  return items.sort((a, b) => order.indexOf(a.kind) - order.indexOf(b.kind));
}

/**
 * Remembers the open conversations' states when the window loses focus and,
 * when it comes back after AWAY_MS or more, returns what changed. Nothing is
 * stored or sent.
 */
export function useSinceYouLeft(chats: ChatState[]) {
  const latest = useRef(chats);
  latest.current = chats;
  const left = useRef<
    { at: number; before: Record<string, string> } | undefined
  >(undefined);
  const [summary, setSummary] = useState<{
    since: Date;
    items: AwayItem[];
  }>();
  useEffect(() => {
    const leave = () => {
      if (left.current) return;
      left.current = {
        at: Date.now(),
        before: Object.fromEntries(
          latest.current.map((chat) => [chat.id, chat.status]),
        ),
      };
    };
    const back = () => {
      const away = left.current;
      left.current = undefined;
      if (!away || Date.now() - away.at < AWAY_MS) return;
      const items = awayChanges(away.before, latest.current);
      // A new return replaces the last summary, even with nothing new.
      setSummary(
        items.length ? { since: new Date(away.at), items } : undefined,
      );
    };
    const visibility = () =>
      document.visibilityState === "hidden" ? leave() : back();
    window.addEventListener("blur", leave);
    window.addEventListener("focus", back);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      window.removeEventListener("blur", leave);
      window.removeEventListener("focus", back);
      document.removeEventListener("visibilitychange", visibility);
    };
  }, []);
  return { summary, dismiss: () => setSummary(undefined) };
}

const kindWords: Record<AwayKind, string> = {
  needs: "Needs you",
  failed: "Failed",
  finished: "Finished",
  new: "New",
};

/** The summary itself: one line per conversation, each opening it. */
export default function SinceYouLeft({
  since,
  items,
  onOpen,
  onDismiss,
}: {
  since: Date;
  items: AwayItem[];
  onOpen: (id: string) => void;
  onDismiss: () => void;
}) {
  const time = since.toLocaleTimeString([], {
    hour: "2-digit",
    minute: "2-digit",
  });
  return (
    <section className="since-you-left" aria-labelledby="since-you-left-title">
      <div className="since-head">
        <h2 id="since-you-left-title">Since you left at {time}</h2>
        <button
          className="icon-button"
          aria-label="Dismiss summary"
          onClick={onDismiss}
        >
          <Icon name="close" size={15} />
        </button>
      </div>
      <ul>
        {items.map((item) => (
          <li key={item.id}>
            <span className={`since-kind ${item.kind}`}>
              {item.kind === "needs" && <Icon name="alert" size={12} />}
              {item.kind === "failed" && <Icon name="close" size={12} />}
              {item.kind === "finished" && <Icon name="check" size={12} />}
              {kindWords[item.kind]}
            </span>
            <button className="since-open" onClick={() => onOpen(item.id)}>
              <AgentMark tool={item.tool} dot />
              <strong>{item.title}</strong>
              <small>
                {toolLabel(item.tool)} · {item.state}
              </small>
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}
