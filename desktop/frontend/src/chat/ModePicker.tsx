import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { api, errorText, type ModeOption } from "../api";

/**
 * How much the agent may do without asking, from the next message on. Only
 * the modes the agent itself provides are listed.
 */
export default function ModePicker({
  chatId,
  mode,
  disabled,
  onSaved,
}: {
  chatId: string;
  mode: string;
  disabled: boolean;
  onSaved: () => void;
}) {
  const [modes, setModes] = useState<ModeOption[]>([]);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const operation = useRef(false);
  useEffect(() => {
    let active = true;
    api
      .ChatModes(chatId)
      .then((found) => active && setModes(found))
      // Without the list the agent keeps its normal behavior.
      .catch(() => active && setModes([]));
    return () => {
      active = false;
    };
  }, [chatId]);
  if (modes.length < 2) return null;
  const current = modes.find((option) => option.id === mode);
  async function choose(next: string) {
    if (operation.current) return;
    operation.current = true;
    setSaving(true);
    setError("");
    try {
      await api.SetChatMode(chatId, next);
      onSaved();
    } catch (e) {
      setError(errorText(e));
    } finally {
      operation.current = false;
      setSaving(false);
    }
  }
  // A segmented switch: the agent's few modes side by side. The arrow keys
  // move between them; Enter or Space picks one.
  function move(e: KeyboardEvent<HTMLButtonElement>) {
    if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
    e.preventDefault();
    const buttons = [
      ...(e.currentTarget.parentElement?.querySelectorAll<HTMLButtonElement>(
        "button",
      ) || []),
    ];
    const at = buttons.indexOf(document.activeElement as HTMLButtonElement);
    const step = e.key === "ArrowRight" ? 1 : -1;
    buttons[(at + step + buttons.length) % buttons.length]?.focus();
  }
  return (
    <span className="mode-picker">
      <span
        className="segmented"
        role="radiogroup"
        aria-label="Permission mode"
      >
        {modes.map((option) => (
          <button
            key={option.id}
            type="button"
            role="radio"
            aria-checked={option.id === mode}
            tabIndex={option.id === (current?.id ?? modes[0].id) ? 0 : -1}
            title={option.detail}
            disabled={disabled || saving}
            onKeyDown={move}
            onClick={() => option.id !== mode && void choose(option.id)}
          >
            {option.label}
          </button>
        ))}
      </span>
      {error && (
        <span className="mode-error" role="alert">
          {error}
        </span>
      )}
    </span>
  );
}
