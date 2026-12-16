import { useEffect, useId, useRef, useState } from "react";
import type { MachinePrompt } from "../api";

/**
 * A question ssh asks while connecting to another machine: whether to trust
 * a host key it has not seen, or a key's passphrase. The answer goes to ssh
 * and is not kept. Escape and Cancel decline, which ends that attempt.
 */
export default function SSHPrompt({
  prompt,
  onAnswer,
}: {
  prompt: MachinePrompt;
  onAnswer: (answer: string, ok: boolean) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const first = useRef<HTMLButtonElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const id = useId();
  const [secret, setSecret] = useState("");
  useEffect(() => {
    const el = dialog.current;
    if (el?.showModal) el.showModal();
    // A host key needs a decision, so the safe choice has the focus.
    if (prompt.confirm) first.current?.focus();
    else input.current?.focus();
    return () => el?.close?.();
  }, [prompt.confirm]);
  const title = prompt.confirm
    ? `Trust ${prompt.label}?`
    : `Unlock your SSH key for ${prompt.label}`;
  return (
    <dialog
      ref={dialog}
      className="confirm-dialog ssh-prompt"
      aria-labelledby={id}
      onCancel={(e) => {
        e.preventDefault();
        onAnswer("", false);
      }}
    >
      <h2 id={id}>{title}</h2>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          onAnswer(prompt.confirm ? "yes" : secret, true);
        }}
      >
        <div className="confirm-body">
          <p className="ssh-prompt-text">{prompt.text}</p>
          {prompt.confirm ? (
            <p>
              ssh has not seen this machine&apos;s key before. Trust it only if
              the fingerprint matches the machine; it is then kept in
              ~/.ssh/known_hosts, as in Terminal.
            </p>
          ) : (
            <div className="ssh-prompt-field">
              <label htmlFor={`${id}-secret`}>Passphrase</label>
              <input
                ref={input}
                id={`${id}-secret`}
                type="password"
                autoComplete="off"
                aria-describedby={`${id}-note`}
                value={secret}
                onChange={(e) => setSecret(e.target.value)}
              />
              <small id={`${id}-note`}>
                Sent to ssh only; ais does not keep it.
              </small>
            </div>
          )}
        </div>
        <div className="confirm-actions">
          <button
            ref={first}
            type="button"
            className="button secondary"
            onClick={() => onAnswer("", false)}
          >
            Cancel
          </button>
          <button type="submit" className="button accent">
            {prompt.confirm ? "Trust and connect" : "Unlock"}
          </button>
        </div>
      </form>
    </dialog>
  );
}
