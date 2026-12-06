import type { ReactNode } from "react";
import { toolLabel, type SentTurn } from "../api";
import { byteSize } from "../ui/format";
import { webSearchChoices } from "./WebSearchPicker";

/** The rows of a sent record, as label and words. */
export function sentRows(sent: SentTurn): [string, string][] {
  const agent = toolLabel(sent.tool);
  const rows: [string, string][] = [
    [
      "Agent",
      `${agent}, ${sent.resumed ? "continuing its session" : "in a new session"}`,
    ],
    [
      "Folder",
      sent.review
        ? "An empty temporary folder: only this message is sent"
        : sent.folder || "Unknown",
    ],
    [
      "Model",
      !sent.configured
        ? `${agent}'s own setting`
        : `${sent.model || `${agent}'s default model`}${
            sent.effort ? `, ${sent.effort} effort` : ""
          }`,
    ],
  ];
  if (sent.permissions) rows.push(["Permissions", sent.permissions]);
  if (sent.tool === "codex" && !sent.review)
    rows.push([
      "Web search",
      webSearchChoices.find((choice) => choice.id === (sent.webSearch || ""))
        ?.label || sent.webSearch!,
    ]);
  rows.push([
    "Message",
    `${byteSize(sent.bytes)}${
      sent.withDiff
        ? ": the instructions below, then the captured diff shown in this review"
        : sent.text
          ? ": the text below, not the shorter line shown"
          : ", as shown"
    }`,
  ]);
  for (const image of sent.images || [])
    rows.push([
      "Image",
      `${image.name} · ${image.mediaType.replace("image/", "").toUpperCase()} · ${byteSize(image.bytes)}`,
    ]);
  return rows;
}

/**
 * What ais sent to the agent with one message: the agent and session, the
 * folder, model and permissions, the message and its images.
 */
export default function SentDetails({
  sent,
  id,
  copy,
}: {
  sent: SentTurn;
  id: string;
  /** A button that copies the text sent, when it differs from the message. */
  copy?: ReactNode;
}) {
  return (
    <section
      className="message-sent"
      id={id}
      aria-label={`What was sent to ${toolLabel(sent.tool)}`}
    >
      <dl>
        {sentRows(sent).map(([label, words], index) => (
          <div key={index}>
            <dt>{label}</dt>
            <dd>{words}</dd>
          </div>
        ))}
      </dl>
      {sent.text && (
        <div className="message-sent-text">
          <pre>{sent.text}</pre>
          {copy}
        </div>
      )}
      {!sent.review && (
        <p>
          {toolLabel(sent.tool)} also reads its own instruction files, such as
          CLAUDE.md or AGENTS.md, from the folder. ais doesn&apos;t send them.
        </p>
      )}
    </section>
  );
}
