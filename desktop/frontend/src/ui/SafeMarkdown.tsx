import {
  isValidElement,
  memo,
  useEffect,
  useState,
  type ReactNode,
} from "react";
import Markdown from "react-markdown";
import rehypeHighlight from "rehype-highlight";
import remarkGfm from "remark-gfm";
import Icon from "../Icon";
import remarkCallouts, { calloutKind, calloutLabels } from "./callouts";
import { InlineCode, remarkInlineCode } from "./fileChips";
import Foldable from "./Foldable";

// Plain text of a rendered code block, for copying.
function textOf(node: ReactNode): string {
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(textOf).join("");
  if (isValidElement<{ children?: ReactNode }>(node))
    return textOf(node.props.children);
  return "";
}

function languageOf(node: ReactNode): string {
  if (!isValidElement<{ className?: string }>(node)) return "";
  return /language-([\w+#.-]+)/.exec(node.props.className || "")?.[1] || "";
}

function CodeBlock({ children }: { children?: ReactNode }) {
  const [copied, setCopied] = useState<"" | "Copied" | "Copy failed">("");
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(""), 1600);
    return () => clearTimeout(timer);
  }, [copied]);
  const language = languageOf(Array.isArray(children) ? children[0] : children);
  const lines = textOf(children).replace(/\n$/, "").split("\n").length;
  return (
    <div className="code-block">
      <div className="code-block-bar">
        <span>{language || "text"}</span>
        <button
          aria-label="Copy code"
          onClick={() => {
            navigator.clipboard
              .writeText(textOf(children).replace(/\n$/, ""))
              .then(() => setCopied("Copied"))
              .catch(() => setCopied("Copy failed"));
          }}
        >
          <Icon name={copied === "Copied" ? "check" : "copy"} size={12} />
          <span role="status">{copied || "Copy"}</span>
        </button>
      </div>
      <Foldable
        lines={lines}
        limit={30}
        keep={20}
        more={`Show all ${lines} lines`}
        less="Show fewer lines"
      >
        <pre>{children}</pre>
      </Foldable>
    </div>
  );
}

/**
 * Agent and transcript text. Rendered without active HTML, links or remote
 * images: links become plain text and images a placeholder. Tables, task
 * lists and strikethrough are supported, and fenced code is highlighted when
 * its language is named. GitHub alerts and paragraphs that open with a bold
 * "Note:" or "Warning:" become labelled callouts.
 */
export const SafeMarkdown = memo(function SafeMarkdown({
  text,
  imageNote = "[Image omitted]",
}: {
  text: string;
  imageNote?: string;
}) {
  return (
    <Markdown
      remarkPlugins={[remarkGfm, remarkCallouts, remarkInlineCode]}
      rehypePlugins={[[rehypeHighlight, { detect: false }]]}
      components={{
        a: ({ children }) => (
          <span className="transcript-link">{children}</span>
        ),
        img: () => <span className="image-note">{imageNote}</span>,
        pre: ({ children }) => <CodeBlock>{children}</CodeBlock>,
        // Inline code may name a changed file; see ChangedFilesContext.
        code: ({ className, children }) =>
          /\binline\b/.test(className || "") ? (
            <InlineCode>{children}</InlineCode>
          ) : (
            <code className={className}>{children}</code>
          ),
        // Task list boxes show state only; they are not controls.
        input: ({ checked }) => (
          <span
            className={`task-box ${checked ? "done" : ""}`}
            role="img"
            aria-label={checked ? "Done" : "Not done"}
          >
            {checked && <Icon name="check" size={10} />}
          </span>
        ),
        // Callouts are marked by the remark plugin; any other aside is
        // rendered as plain content.
        aside: ({ className, children }) => {
          const kind = calloutKind(className);
          if (!kind) return <div>{children}</div>;
          return (
            <div className={`callout callout-${kind}`} role="note">
              <span className="callout-label">
                <Icon
                  name={kind === "note" || kind === "tip" ? "info" : "alert"}
                  size={13}
                />
                {calloutLabels[kind]}
              </span>
              <div className="callout-body">{children}</div>
            </div>
          );
        },
        table: ({ children }) => (
          <div className="table-scroll">
            <table>{children}</table>
          </div>
        ),
      }}
    >
      {text}
    </Markdown>
  );
});
