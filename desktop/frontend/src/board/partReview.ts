import { plural } from "../ui/format";
import type { ChatState } from "../api";

const working = (chat: ChatState) =>
  chat.status === "running" || chat.status === "stopping";
const time = (at?: string) => (at ? Date.parse(at) || 0 : 0);

/** When a conversation was last sent a message, or 0 if unknown. */
function lastTurn(chat: ChatState) {
  for (let i = chat.messages.length - 1; i >= 0; i--)
    if (chat.messages[i].role === "user") return time(chat.messages[i].at);
  return 0;
}

export type PartReview = {
  /** The latest review conversation of the part. */
  chat: ChatState;
  words: string;
  running: boolean;
  /** The part has had a turn since the review started. */
  stale: boolean;
  /** Unsent P1 findings on the part's current changes. */
  blocking: boolean;
};

/**
 * A part's latest review by the other agent, read from the review
 * conversations whose source is the part.
 */
export function partReview(
  part: ChatState,
  reviews: ChatState[],
): PartReview | undefined {
  const mine = reviews
    .filter((chat) => chat.review?.sourceId === part.id)
    .sort((a, b) => time(a.messages[0]?.at) - time(b.messages[0]?.at));
  const chat = mine.at(-1);
  if (!chat?.review) return undefined;
  const review = chat.review;
  const running = working(chat);
  const started = time(chat.messages[0]?.at);
  const stale = !!started && lastTurn(part) > started;
  const p1 = review.findings.filter(
    (finding) => finding.priority === "P1" && !finding.sent,
  ).length;
  let words: string;
  if (running) words = "Reviewing…";
  else if (!review.complete) words = "Review failed";
  else if (!review.findings.length) words = "Review: no findings";
  else
    words = `Review: ${plural(review.findings.length, "finding")}${
      p1 ? ` (${p1} P1)` : ""
    }`;
  if (stale && !running) words += ", before the last turn";
  return {
    chat,
    words,
    running,
    stale,
    blocking: !running && review.complete && !stale && p1 > 0,
  };
}

/**
 * Whether a finished part with changes can be reviewed now: never reviewed,
 * changed since, or the last review failed.
 */
export function reviewable(review: PartReview | undefined) {
  return (
    !review ||
    (!review.running && (review.stale || !review.chat.review?.complete))
  );
}
