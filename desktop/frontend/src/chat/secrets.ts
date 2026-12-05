/**
 * Text that looks like a credential, found before a message is sent to an
 * agent. This is a warning, never a block: the user sees what matched and
 * decides. Matching is local; nothing is sent anywhere to check.
 */
export type SecretMatch = {
  /** What it looks like, in words. */
  kind: string;
  /** The match with most of it hidden, safe to show on screen. */
  preview: string;
};

const patterns: [string, RegExp][] = [
  ["Private key", /-----BEGIN (?:[A-Z]+ )?PRIVATE KEY-----/g],
  ["AWS access key", /\b(?:AKIA|ASIA)[0-9A-Z]{16}\b/g],
  [
    "GitHub token",
    /\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{50,})\b/g,
  ],
  ["Anthropic API key", /\bsk-ant-[A-Za-z0-9_-]{20,}/g],
  ["OpenAI API key", /\bsk-(?:proj-)?[A-Za-z0-9_-]{32,}/g],
  ["Stripe secret key", /\b[rs]k_live_[A-Za-z0-9]{20,}\b/g],
  ["Slack token", /\bxox[abprs]-[A-Za-z0-9-]{10,}/g],
  ["Google API key", /\bAIza[0-9A-Za-z_-]{35}\b/g],
  [
    "JSON web token",
    /\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}/g,
  ],
  [
    "Password or secret in an assignment",
    /\b[\w-]*(?:password|passwd|secret|api[_-]?key|access[_-]?token|auth[_-]?token)\s*[:=]\s*["']?([^\s"'`]{12,})/gi,
  ],
];

/** Shows the first four characters and hides the rest. */
export function mask(value: string) {
  const shown = value.slice(0, 4);
  return `${shown}${"•".repeat(Math.min(8, Math.max(4, value.length - 4)))}`;
}

// A whole private key, header to footer, so redacting it hides the body too.
const privateKeyBlock =
  /-----BEGIN (?:[A-Z]+ )?PRIVATE KEY-----[\s\S]*?(?:-----END (?:[A-Z]+ )?PRIVATE KEY-----|$)/g;

/** Each likely secret's kind and exact value, once per distinct value. */
function scan(text: string) {
  const seen = new Set<string>();
  const found: { kind: string; value: string }[] = [];
  for (const [kind, pattern] of patterns) {
    for (const match of text.matchAll(pattern)) {
      const value = match[1] || match[0];
      // A placeholder such as "<your-key>" or "xxxx…" is not a secret.
      if (/^[<{[$]|^(?:x+|\*+|\.+)$/i.test(value)) continue;
      // Neither is a value read from the environment or a call.
      if (/process\.env|os\.environ|getenv|\(/i.test(value)) continue;
      if (seen.has(value)) continue;
      seen.add(value);
      found.push({ kind, value });
    }
  }
  return found;
}

/** Likely secrets in text, at most one entry per distinct value. */
export function findSecrets(text: string): SecretMatch[] {
  return scan(text).map(({ kind, value }) => ({
    kind,
    preview:
      kind === "Private key" ? "-----BEGIN … PRIVATE KEY-----" : mask(value),
  }));
}

/**
 * The text with each likely secret replaced by "[redacted: <kind>]", and how
 * many distinct secrets were hidden. A private key block goes whole.
 */
export function redactSecrets(text: string) {
  const found = scan(text);
  let out = text;
  for (const { kind, value } of found) {
    const marker = `[redacted: ${kind}]`;
    out =
      kind === "Private key"
        ? out.replace(privateKeyBlock, marker)
        : out.split(value).join(marker);
  }
  return { text: out, count: found.length };
}
