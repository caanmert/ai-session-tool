import { useEffect, useState } from "react";
import Icon from "../Icon";
import { api, errorText, toolLabel, type WorkCopyInfo } from "../api";
import ConfirmDialog from "../ui/ConfirmDialog";
import { basename, plural, when } from "../ui/format";

/** Bytes as "820 KB", "1.4 GB". */
export function size(bytes: number) {
  const units = ["bytes", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1000 && unit < units.length - 1) {
    value /= 1000;
    unit++;
  }
  return unit === 0
    ? `${bytes} bytes`
    : `${value < 10 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`;
}

/** Whether a copy can be removed without losing anything. */
const safe = (copy: WorkCopyInfo) => !copy.unbrought && !copy.busy;

/**
 * The copies of projects that conversations and parallel runs work in. They
 * stay in the ais data folder until removed here or from their conversation.
 * Removing one that has changes not brought back always says so first.
 */
export default function WorkCopiesSection({
  onOpenChat,
}: {
  onOpenChat?: (chatId: string) => void;
}) {
  const [copies, setCopies] = useState<WorkCopyInfo[]>();
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  const [removing, setRemoving] = useState<WorkCopyInfo[]>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let active = true;
    api
      .WorkCopies()
      .then((list) => {
        if (!active) return;
        setCopies(list);
        setError("");
      })
      .catch((e) => active && setError(errorText(e)));
    return () => {
      active = false;
    };
  }, [revision]);

  const total = (copies || []).reduce((sum, copy) => sum + copy.size, 0);
  const removable = (copies || []).filter(safe);
  const losing = removing?.filter((copy) => copy.unbrought) || [];

  async function remove(list: WorkCopyInfo[]) {
    setBusy(true);
    setError("");
    const failed: string[] = [];
    for (const copy of list) {
      try {
        // A copy with changes not brought back was confirmed as such.
        await api.RemoveCopy(copy.chatId, copy.unbrought);
      } catch (e) {
        failed.push(`${copy.title || copy.branch}: ${errorText(e)}`);
      }
    }
    setBusy(false);
    setRemoving(undefined);
    if (failed.length) setError(failed.join(" "));
    setRevision((n) => n + 1);
  }

  return (
    <section aria-labelledby="settings-copies">
      <div className="settings-heading">
        <h2 id="settings-copies">Work copies</h2>
        <button
          className="button secondary"
          disabled={!copies}
          onClick={() => setRevision((n) => n + 1)}
        >
          Refresh
        </button>
      </div>
      <p className="setting-note">
        Copies of your projects that conversations and parallel runs work in,
        kept in the ais data folder until you remove them. Removing a copy
        deletes its folder and branch; changes are kept only if they were
        brought back.
      </p>
      <div className="setting-group">
        {!copies && !error && <p className="setting-note">Reading…</p>}
        {copies && !copies.length && (
          <p className="setting-note">No work copies.</p>
        )}
        {!!copies?.length && (
          <>
            <div className="copies-summary">
              <span>
                {plural(copies.length, "copy", "copies")} · {size(total)}
              </span>
              <button
                className="text-button"
                disabled={!removable.length || busy}
                onClick={() => setRemoving(removable)}
              >
                Remove copies with nothing to lose
                {removable.length ? ` (${removable.length})` : ""}
              </button>
            </div>
            <ul className="prompt-list copies-list">
              {copies.map((copy) => (
                <li key={copy.chatId}>
                  <div>
                    {onOpenChat ? (
                      <button
                        className="copy-title"
                        onClick={() => onOpenChat(copy.chatId)}
                      >
                        {copy.title || "New conversation"}
                      </button>
                    ) : (
                      <strong>{copy.title || "New conversation"}</strong>
                    )}
                    <span>
                      {toolLabel(copy.tool)} · {basename(copy.project)} ·{" "}
                      <code>{copy.branch}</code>
                      {copy.run ? ` · ${copy.run}` : ""}
                    </span>
                    <span>
                      {size(copy.size)}
                      {copy.changedAt &&
                        !copy.changedAt.startsWith("0001") &&
                        ` · changed ${when(copy.changedAt).toLowerCase()}`}
                      {copy.open ? "" : " · conversation closed"}
                    </span>
                  </div>
                  <span
                    className={`copy-state ${
                      copy.busy ? "busy" : copy.unbrought ? "unbrought" : "safe"
                    }`}
                    title={copy.problem || undefined}
                  >
                    {copy.busy ? (
                      "Agent is working"
                    ) : copy.unbrought ? (
                      <>
                        <Icon name="alert" size={12} />
                        {copy.problem
                          ? "Changes unreadable"
                          : `${plural(copy.files, "file")} not brought back`}
                      </>
                    ) : (
                      <>
                        <Icon name="check" size={12} />
                        {copy.files ? "Brought back" : "No changes"}
                      </>
                    )}
                  </span>
                  <button
                    className="text-button"
                    disabled={copy.busy || busy}
                    title={
                      copy.busy ? "Stop the agent before removing" : undefined
                    }
                    onClick={() => setRemoving([copy])}
                  >
                    Remove
                  </button>
                </li>
              ))}
            </ul>
          </>
        )}
        {error && (
          <p className="setting-note" role="alert">
            {error}
          </p>
        )}
      </div>
      {removing && (
        <ConfirmDialog
          title={
            losing.length
              ? "Remove this copy and lose its changes?"
              : removing.length === 1
                ? "Remove this copy?"
                : `Remove ${removing.length} copies?`
          }
          confirmLabel={
            losing.length
              ? "Remove and lose changes"
              : removing.length === 1
                ? "Remove copy"
                : `Remove ${removing.length} copies`
          }
          cancelLabel="Keep"
          busy={busy}
          onCancel={() => setRemoving(undefined)}
          onConfirm={() => void remove(removing)}
        >
          {losing.length ? (
            <p>
              {plural(losing[0].files, "changed file")} in{" "}
              <code>{losing[0].branch}</code> were never brought back to{" "}
              {basename(losing[0].project)}. They will be deleted with the copy
              and can&apos;t be recovered.
            </p>
          ) : removing.length === 1 ? (
            <p>
              Its folder and branch are deleted. Nothing is lost: it has no
              changes, or they were brought back.
            </p>
          ) : (
            <p>
              Their folders and branches are deleted. Nothing is lost: each has
              no changes, or its changes were brought back.
            </p>
          )}
          {removing.length > 1 && (
            <ul className="restore-list">
              {removing.map((copy) => (
                <li key={copy.chatId}>
                  <code>{copy.branch}</code>
                  <small>{size(copy.size)}</small>
                </li>
              ))}
            </ul>
          )}
        </ConfirmDialog>
      )}
    </section>
  );
}
