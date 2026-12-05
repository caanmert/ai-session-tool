// Callouts in agent text. GitHub alerts (`> [!WARNING]`) and paragraphs that
// open with a bold "Note:" or "Warning:" are marked so they render as a
// labelled box instead of another paragraph. Only top-level blocks are read,
// and nothing new is allowed in: the content stays the same Markdown nodes.

export const calloutLabels = {
  note: "Note",
  tip: "Tip",
  important: "Important",
  warning: "Warning",
  caution: "Caution",
} as const;

export type CalloutKind = keyof typeof calloutLabels;

// The few Markdown syntax tree fields this plugin reads and writes.
type MdNode = {
  type: string;
  value?: string;
  children?: MdNode[];
  data?: { hName?: string; hProperties?: Record<string, unknown> };
};

const alertMarker = /^\[!(note|tip|important|warning|caution)\][ \t]*(?:\n|$)/i;
const leadWord = /^(note|tip|important|warning|caution)\s*:?$/i;

const kindOf = (word: string) => word.toLowerCase() as CalloutKind;

function textOf(node: MdNode): string {
  if (typeof node.value === "string") return node.value;
  return (node.children || []).map(textOf).join("");
}

/** Renders the node as `<aside class="callout callout-<kind>">`. */
function asCallout(node: MdNode, kind: CalloutKind): MdNode {
  node.data = {
    ...node.data,
    hName: "aside",
    hProperties: { className: ["callout", `callout-${kind}`] },
  };
  return node;
}

/** `> [!WARNING]` followed by the body. */
function alert(quote: MdNode): MdNode | undefined {
  const first = quote.children?.[0];
  const text = first?.type === "paragraph" ? first.children?.[0] : undefined;
  if (!first || text?.type !== "text") return;
  const match = alertMarker.exec(text.value || "");
  if (!match) return;
  text.value = (text.value || "").slice(match[0].length);
  if (!text.value) first.children!.shift();
  if (!first.children!.length) quote.children!.shift();
  return asCallout(quote, kindOf(match[1]));
}

/** A paragraph that opens with **Note:** or **Warning**: … */
function lead(paragraph: MdNode): MdNode | undefined {
  const [strong, next] = paragraph.children || [];
  if (strong?.type !== "strong") return;
  const match = leadWord.exec(textOf(strong).trim());
  if (!match) return;
  const rest = paragraph.children!.slice(1);
  if (next?.type === "text") {
    next.value = (next.value || "").replace(/^\s*:?\s*/, "");
    if (!next.value) rest.shift();
  }
  if (!rest.length) return;
  paragraph.children = rest;
  return asCallout(
    { type: "blockquote", children: [paragraph] },
    kindOf(match[1]),
  );
}

/** A remark plugin: marks top-level alerts and bold-lead notes as callouts. */
export default function remarkCallouts() {
  return (tree: MdNode) => {
    tree.children = (tree.children || []).map(
      (node) =>
        (node.type === "blockquote" && alert(node)) ||
        (node.type === "paragraph" && lead(node)) ||
        node,
    );
  };
}

/** The callout kind named in a rendered element's class, if any. */
export function calloutKind(className?: string): CalloutKind | undefined {
  const match = /\bcallout-(note|tip|important|warning|caution)\b/.exec(
    className || "",
  );
  return match ? (match[1] as CalloutKind) : undefined;
}
