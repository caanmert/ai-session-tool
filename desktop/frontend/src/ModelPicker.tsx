import { useEffect, useRef, useState } from "react";
import Icon from "./Icon";
import Popover from "./ui/Popover";
import { api, errorText, type ModelCatalog, type ModelSettings } from "./api";

export const defaultModelSettings: ModelSettings = {
  model: "",
  effort: "",
  configured: false,
};
type Props = {
  id: string;
  settings?: ModelSettings;
  reviewer?: boolean;
  /** In the message box: one pill that opens the choices in a small panel. */
  compact?: boolean;
  active?: boolean;
  disabled: boolean;
  onPending: (pending: boolean) => void;
  onSaved: () => void;
};
export default function ModelPicker({
  id,
  settings = defaultModelSettings,
  reviewer = false,
  compact = false,
  active = true,
  disabled,
  onPending,
  onSaved,
}: Props) {
  const [catalog, setCatalog] = useState<ModelCatalog>();
  const [choice, setChoice] = useState(settings);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [revision, setRevision] = useState(0);
  const operation = useRef(false);
  useEffect(() => {
    setChoice(settings);
  }, [settings.model, settings.effort, settings.configured]);
  useEffect(() => {
    if (!active) return;
    let disposed = false;
    setLoading(true);
    setError("");
    api
      .ChatModels(id, reviewer, revision > 0)
      .then((result) => {
        if (!disposed) setCatalog(result);
      })
      .catch((e) => {
        if (!disposed) setError(errorText(e));
      })
      .finally(() => {
        if (!disposed) setLoading(false);
      });
    return () => {
      disposed = true;
    };
  }, [id, reviewer, active, revision]);
  const options = catalog?.models || [];
  const selected =
    options.find((option) => option.id === choice.model) ||
    (!choice.model
      ? options.find((option) => option.id === catalog?.defaultModel)
      : undefined);
  const unavailable =
    !!choice.model && !options.some((option) => option.id === choice.model);
  async function save(next: ModelSettings) {
    if (operation.current || disabled) return;
    operation.current = true;
    setSaving(true);
    onPending(true);
    setError("");
    const previous = choice;
    setChoice(next);
    try {
      await api.SetChatSettings(id, { ...next, configured: true }, reviewer);
      onSaved();
    } catch (e) {
      setChoice(previous);
      setError(errorText(e));
    } finally {
      operation.current = false;
      setSaving(false);
      onPending(false);
    }
  }
  const prefix = reviewer ? "Reviewer " : "";
  const fields = (
    <div
      className="model-settings"
      title={
        disabled ? "The model can be changed after this response" : undefined
      }
      aria-label={reviewer ? "Reviewer settings" : "Conversation settings"}
    >
      <div className="model-settings-fields">
        <label>
          <span>{prefix}Model</span>
          <select
            aria-label={reviewer ? "Reviewer model" : "Model"}
            disabled={disabled || saving || loading}
            value={choice.model}
            onChange={(e) =>
              void save({ model: e.target.value, effort: "", configured: true })
            }
          >
            <option value="">
              Agent default
              {catalog?.defaultModel ? ` · ${catalog.defaultModel}` : ""}
            </option>
            {unavailable && (
              <option value={choice.model} disabled>
                {choice.model} · {loading ? "Loading" : "Unavailable"}
              </option>
            )}
            {options
              .filter((option) => option.id)
              .map((option) => (
                <option
                  key={option.id}
                  value={option.id}
                  title={option.description}
                >
                  {option.name || option.id}
                </option>
              ))}
          </select>
        </label>
        <label>
          <span>Reasoning</span>
          <select
            aria-label={
              reviewer ? "Reviewer reasoning effort" : "Reasoning effort"
            }
            value={choice.effort}
            disabled={
              disabled ||
              saving ||
              loading ||
              !selected?.efforts.length ||
              unavailable
            }
            onChange={(e) =>
              void save({ ...choice, effort: e.target.value, configured: true })
            }
          >
            <option value="">Agent default</option>
            {choice.effort && !selected?.efforts.includes(choice.effort) && (
              <option value={choice.effort} disabled>
                {choice.effort} · Unavailable
              </option>
            )}
            {selected?.efforts.map((effort) => (
              <option key={effort} value={effort}>
                {effort[0].toUpperCase() + effort.slice(1)}
              </option>
            ))}
          </select>
        </label>
        <button
          type="button"
          className={`icon-button ${loading ? "spinning" : ""}`}
          disabled={loading || saving || disabled}
          onClick={() => setRevision((n) => n + 1)}
          aria-label={reviewer ? "Refresh reviewer models" : "Refresh models"}
          title={loading ? "Loading models…" : "Refresh the model list"}
        >
          <Icon name="refresh" size={14} />
        </button>
        {(saving || reviewer) && (
          <span className="model-settings-note" role="status">
            {saving ? "Saving…" : "Saved separately for reviews"}
          </span>
        )}
      </div>
      {error && (
        <p className="model-settings-error" role="alert">
          {error} {!catalog && "Agent default remains available."}
        </p>
      )}
      {!loading && unavailable && !error && (
        <p className="model-settings-error">
          This saved model is not in the current catalog. Refresh or choose
          another model.
        </p>
      )}
    </div>
  );
  if (!compact) return fields;
  const modelName = choice.model
    ? selected?.name || choice.model
    : selected?.name || catalog?.defaultModel || "Agent default";
  const effortName = choice.effort
    ? choice.effort[0].toUpperCase() + choice.effort.slice(1)
    : "";
  const summary =
    loading && !catalog
      ? "Loading models…"
      : effortName
        ? `${modelName} · ${effortName}`
        : modelName;
  const busy = disabled || saving || loading;
  const efforts = selected?.efforts || [];
  const capital = (word: string) => word[0].toUpperCase() + word.slice(1);
  return (
    <Popover
      className="model-pill"
      label={`Model: ${summary}`}
      title={
        disabled
          ? "The model can be changed after this response"
          : "Model and reasoning, from the next message"
      }
      panelLabel="Model and reasoning"
      role="menu"
      button={
        <>
          <span>{summary}</span>
          <Icon name="chevron" size={11} />
        </>
      }
    >
      {() => (
        <>
          <div className="popover-title" role="presentation">
            {prefix}Model
          </div>
          <button
            type="button"
            role="menuitemradio"
            aria-checked={!choice.model}
            className="popover-item choice"
            disabled={busy}
            onClick={() =>
              void save({ model: "", effort: "", configured: true })
            }
          >
            <span className="choice-check" aria-hidden="true">
              <Icon name="check" size={13} />
            </span>
            <span>
              <strong>Agent default</strong>
              {catalog?.defaultModel && <small>{catalog.defaultModel}</small>}
            </span>
          </button>
          {unavailable && (
            <button
              type="button"
              role="menuitemradio"
              aria-checked
              className="popover-item choice"
              disabled
            >
              <span className="choice-check" aria-hidden="true">
                <Icon name="check" size={13} />
              </span>
              <span>
                <strong>{choice.model}</strong>
                <small>
                  {loading ? "Loading" : "Not in the current list of models"}
                </small>
              </span>
            </button>
          )}
          {options
            .filter((option) => option.id)
            .map((option) => (
              <button
                key={option.id}
                type="button"
                role="menuitemradio"
                aria-checked={choice.model === option.id}
                className="popover-item choice"
                disabled={busy}
                onClick={() =>
                  void save({
                    model: option.id,
                    effort: "",
                    configured: true,
                  })
                }
              >
                <span className="choice-check" aria-hidden="true">
                  <Icon name="check" size={13} />
                </span>
                <span>
                  <strong>{option.name || option.id}</strong>
                  {option.description && <small>{option.description}</small>}
                </span>
              </button>
            ))}
          <div className="popover-title" role="presentation">
            Reasoning
          </div>
          {["", ...efforts].map((effort) => (
            <button
              key={effort || "default"}
              type="button"
              role="menuitemradio"
              aria-checked={choice.effort === effort}
              className="popover-item choice"
              disabled={busy || unavailable || !efforts.length}
              onClick={() => void save({ ...choice, effort, configured: true })}
            >
              <span className="choice-check" aria-hidden="true">
                <Icon name="check" size={13} />
              </span>
              <span>
                <strong>{effort ? capital(effort) : "Agent default"}</strong>
              </span>
            </button>
          ))}
          <div className="popover-footer">
            <button
              type="button"
              role="menuitem"
              className="text-button"
              disabled={loading || saving || disabled}
              onClick={() => setRevision((n) => n + 1)}
            >
              {loading ? "Loading models…" : "Refresh the list"}
            </button>
            {(saving || reviewer || disabled) && (
              <span role="status">
                {saving
                  ? "Saving…"
                  : disabled
                    ? "Changes after this response"
                    : "Saved separately for reviews"}
              </span>
            )}
          </div>
          {error && (
            <p className="model-settings-error" role="alert">
              {error} {!catalog && "Agent default remains available."}
            </p>
          )}
        </>
      )}
    </Popover>
  );
}
