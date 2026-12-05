import { expect, test } from "vitest";
import { findSecrets, mask, redactSecrets } from "./secrets";

test("finds common credentials and hides most of each", () => {
  const found = findSecrets(
    [
      "aws AKIAIOSFODNN7EXAMPLE",
      "gh ghp_abcdefghijklmnopqrstuvwxyz0123456789AB",
      "claude sk-ant-api03-abcdefghijklmnopqrstuvwxyz",
      "slack xoxb-1234567890-abcdefghij",
      "-----BEGIN OPENSSH PRIVATE KEY-----",
      'DB_PASSWORD="correct-horse-battery-staple"',
    ].join("\n"),
  );
  expect(found.map((match) => match.kind)).toEqual([
    "Private key",
    "AWS access key",
    "GitHub token",
    "Anthropic API key",
    "Slack token",
    "Password or secret in an assignment",
  ]);
  expect(found[1].preview).toBe("AKIA••••••••");
  expect(found.at(-1)!.preview).toBe("corr••••••••");
  // No full value is ever shown.
  for (const match of found)
    expect(match.preview).not.toMatch(/IOSFODNN|battery|abcdefghij/);
});

test("ignores placeholders, environment reads and ordinary text", () => {
  expect(
    findSecrets(
      [
        "password: <your-password-here>",
        "api_key = process.env.ANTHROPIC_API_KEY",
        'secret = os.environ["SECRET_VALUE_NAME"]',
        "token=$GITHUB_TOKEN_FROM_THE_ENV",
        "Set the password field to at least 12 characters.",
        "Run npm test -- checkout and sk-learn later.",
      ].join("\n"),
    ),
  ).toEqual([]);
});

test("reports a repeated value once", () => {
  expect(
    findSecrets("AKIAIOSFODNN7EXAMPLE and again AKIAIOSFODNN7EXAMPLE"),
  ).toHaveLength(1);
  expect(mask("abc")).toBe("abc••••");
});

test("redacts each secret by kind and leaves the rest as written", () => {
  const { text, count } = redactSecrets(
    [
      "Use ghp_abcdefghijklmnopqrstuvwxyz0123456789AB for the API.",
      "Again: ghp_abcdefghijklmnopqrstuvwxyz0123456789AB",
      "-----BEGIN RSA PRIVATE KEY-----",
      "MIIEowIBAAKCAQEA",
      "-----END RSA PRIVATE KEY-----",
      "api_key = process.env.KEY stays.",
    ].join("\n"),
  );
  expect(count).toBe(2);
  expect(text).toBe(
    [
      "Use [redacted: GitHub token] for the API.",
      "Again: [redacted: GitHub token]",
      "[redacted: Private key]",
      "api_key = process.env.KEY stays.",
    ].join("\n"),
  );
  expect(redactSecrets("Nothing here.")).toEqual({
    text: "Nothing here.",
    count: 0,
  });
});
