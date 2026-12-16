import { useEffect, useId, useRef, useState } from "react";
import { api, errorText, type FolderListing } from "../api";
import { currentMachine } from "../machine";
import Icon from "../Icon";

/**
 * Choose a project folder on another machine, where the Mac's folder dialog
 * cannot look. It lists one folder at a time, starting at the home folder;
 * Git repositories are marked. Choosing adds the folder as a project.
 */
export default function FolderBrowser({
  onChosen,
  onCancel,
}: {
  onChosen: (path: string) => void;
  onCancel: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const id = useId();
  const [listing, setListing] = useState<FolderListing>();
  const [typed, setTyped] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const seq = useRef(0);

  async function open(dir: string) {
    const mine = ++seq.current;
    setBusy(true);
    setError("");
    try {
      const next = await api.ListFolders(dir);
      if (mine !== seq.current) return;
      setListing(next);
      setTyped(next.path);
    } catch (e) {
      if (mine === seq.current) setError(errorText(e));
    } finally {
      if (mine === seq.current) setBusy(false);
    }
  }
  async function choose(dir: string) {
    setBusy(true);
    setError("");
    try {
      onChosen(await api.AddProjectFolder(dir));
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  }
  useEffect(() => {
    const el = dialog.current;
    if (el?.showModal) el.showModal();
    void open("");
    return () => el?.close?.();
    // Opens the home folder once, when the dialog appears.
  }, []);

  const shown = listing?.path ?? "";
  const home = listing?.home ?? "";
  const place =
    home && (shown === home || shown.startsWith(home + "/"))
      ? "~" + shown.slice(home.length)
      : shown;
  return (
    <dialog
      ref={dialog}
      className="confirm-dialog folder-browser"
      aria-labelledby={id}
      onClose={onCancel}
      onCancel={(e) => {
        e.preventDefault();
        onCancel();
      }}
    >
      <h2 id={id}>Choose a project folder on {currentMachine().label}</h2>
      <form
        className="folder-path"
        onSubmit={(e) => {
          e.preventDefault();
          if (typed.trim()) void open(typed.trim());
        }}
      >
        <button
          type="button"
          className="button subtle"
          aria-label="Up one folder"
          title="Up one folder"
          disabled={busy || !listing?.parent}
          onClick={() => listing?.parent && void open(listing.parent)}
        >
          <Icon name="arrow-up" size={15} />
        </button>
        <input
          aria-label="Folder"
          value={typed}
          spellCheck={false}
          onChange={(e) => setTyped(e.target.value)}
        />
        <button type="submit" className="button secondary" disabled={busy}>
          Go
        </button>
      </form>
      <div className="folder-list" aria-busy={busy}>
        {listing && !listing.folders.length && (
          <p className="setting-note">No folders in {place}.</p>
        )}
        <ul ref={list} aria-label={`Folders in ${place || "…"}`}>
          {listing?.folders.map((folder) => (
            <li key={folder.path}>
              <button
                type="button"
                className="folder-row"
                disabled={busy}
                onClick={() => void open(folder.path)}
              >
                <Icon name="folder" size={15} />
                <span>{folder.name}</span>
                {folder.project && <small className="chip">Git</small>}
              </button>
            </li>
          ))}
        </ul>
        {listing?.truncated && (
          <p className="setting-note">
            Only the first 500 folders are listed. Type a path above to go
            further.
          </p>
        )}
      </div>
      {error && (
        <div className="notice error" role="alert">
          {error}
        </div>
      )}
      <div className="confirm-actions">
        <button type="button" className="button secondary" onClick={onCancel}>
          Cancel
        </button>
        <button
          type="button"
          className="button accent"
          disabled={busy || !listing}
          onClick={() => listing && void choose(listing.path)}
        >
          Use {place || "this folder"}
        </button>
      </div>
    </dialog>
  );
}
