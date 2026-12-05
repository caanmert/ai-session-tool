import { createContext, useContext, type ReactNode } from "react";
import type { ChangedFile } from "../api";

/**
 * The project's uncommitted changes, offered to agent replies: inline code
 * that names one of these files renders as a chip that opens its diff.
 */
export type ChangedFiles = {
  find: (text: string) => ChangedFile | undefined;
  open: (path: string) => void;
};

export const ChangedFilesContext = createContext<ChangedFiles | undefined>(
  undefined,
);

/** Builds the lookup. A path matches exactly, with a leading "./", with a
 * ":line" or ":line:col" suffix, or as the end of a longer absolute path.
 * Bare file names are not guessed. */
export function changedFiles(
  files: ChangedFile[],
  open: (path: string) => void,
): ChangedFiles {
  const byPath = new Map(files.map((file) => [file.path, file]));
  return {
    open,
    find(text) {
      const path = text
        .trim()
        .replace(/^\.\//, "")
        .replace(/:\d+(?::\d+)?$/, "");
      if (!path || /\s/.test(path)) return undefined;
      const exact = byPath.get(path);
      if (exact) return exact;
      if (!path.startsWith("/")) return undefined;
      return files.find((file) => path.endsWith(`/${file.path}`));
    },
  };
}

// The few Markdown syntax tree fields the plugin below writes.
type MdNode = {
  type: string;
  children?: MdNode[];
  data?: { hProperties?: Record<string, unknown> };
};

/** A remark plugin: marks inline code so it can be told from code blocks. */
export function remarkInlineCode() {
  const mark = (node: MdNode) => {
    if (node.type === "inlineCode")
      node.data = { ...node.data, hProperties: { className: ["inline"] } };
    node.children?.forEach(mark);
  };
  return mark;
}

const statusWords: Record<string, string> = {
  M: "modified",
  A: "added",
  D: "deleted",
  "?": "new, untracked",
};

/** Inline code; a chip when it names a changed file. */
export function InlineCode({ children }: { children?: ReactNode }) {
  const changes = useContext(ChangedFilesContext);
  const text = typeof children === "string" ? children : "";
  const file = text && changes?.find(text);
  if (!file || !changes) return <code>{children}</code>;
  const counts = file.binary
    ? "binary"
    : `${file.added} added, ${file.removed} removed`;
  return (
    <button
      type="button"
      className="file-chip"
      aria-label={`${text}: ${statusWords[file.status] || "changed"}, ${counts}. Show changes`}
      title="Show the changes to this file"
      onClick={() => changes.open(file.path)}
    >
      <span className="file-chip-status" aria-hidden="true">
        {file.status}
      </span>
      <code>{text}</code>
      {!file.binary && (
        <span className="file-chip-stats" aria-hidden="true">
          {file.added > 0 && <span className="add">+{file.added}</span>}
          {file.removed > 0 && <span className="del">−{file.removed}</span>}
        </span>
      )}
    </button>
  );
}
