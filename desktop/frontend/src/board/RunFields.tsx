import type { RunLimits } from "../api";
import Icon from "../Icon";

export const MAX_TASKS = 8;

/**
 * The limits offered, with 0 for none. Three turns are the task and two
 * follow-ups, such as a failed check sent back.
 */
export const DEFAULT_LIMITS: RunLimits = { agents: 0, minutes: 30, turns: 3 };
const AGENTS = [0, 1, 2, 3, 4];
const MINUTES = [10, 20, 30, 60, 120, 0];
const TURNS = [1, 2, 3, 5, 10, 0];

/** The tasks of a parallel run: one text box each, up to eight. */
export function TaskFields({
  tasks,
  onChange,
  disabled,
}: {
  tasks: string[];
  onChange: (tasks: string[]) => void;
  disabled?: boolean;
}) {
  return (
    <fieldset className="new-run-tasks" disabled={disabled}>
      <legend>Tasks</legend>
      {tasks.map((task, index) => (
        <div className="new-run-task" key={index}>
          <textarea
            aria-label={`Task ${index + 1}`}
            value={task}
            rows={2}
            placeholder={
              index === 0
                ? "Add retries with backoff to the webhook sender"
                : "Another task, done in its own copy"
            }
            onChange={(e) =>
              onChange(
                tasks.map((item, i) => (i === index ? e.target.value : item)),
              )
            }
          />
          {tasks.length > 1 && (
            <button
              type="button"
              className="icon-button"
              aria-label={`Remove task ${index + 1}`}
              onClick={() => onChange(tasks.filter((_, i) => i !== index))}
            >
              <Icon name="close" size={14} />
            </button>
          )}
        </div>
      ))}
      {tasks.length < MAX_TASKS && (
        <button
          type="button"
          className="button secondary"
          onClick={() => onChange([...tasks, ""])}
        >
          Add task
        </button>
      )}
    </fieldset>
  );
}

/**
 * The limits of a parallel run. A run nobody watches needs a limit on time and
 * turns, so `bounded` leaves out "No limit".
 */
export function LimitFields({
  limits,
  onChange,
  disabled,
  bounded,
}: {
  limits: RunLimits;
  onChange: (limits: RunLimits) => void;
  disabled?: boolean;
  bounded?: boolean;
}) {
  const field = (
    key: keyof RunLimits,
    label: string,
    choices: number[],
    words: (n: number) => string,
  ) => (
    <label>
      <span>{label}</span>
      <select
        className="field"
        value={limits[key]}
        onChange={(e) => onChange({ ...limits, [key]: Number(e.target.value) })}
      >
        {choices.map((n) => (
          <option key={n} value={n}>
            {words(n)}
          </option>
        ))}
      </select>
    </label>
  );
  const offered = (choices: number[]) =>
    bounded ? choices.filter(Boolean) : choices;
  return (
    <fieldset className="new-run-limits" disabled={disabled}>
      <legend>Limits</legend>
      {field("agents", "Agents at once", AGENTS, (n) =>
        n ? String(n) : "All",
      )}
      {field("minutes", "Time per part", offered(MINUTES), (n) =>
        !n ? "No limit" : n < 60 ? `${n} min` : `${n / 60} h`,
      )}
      {field("turns", "Turns per part", offered(TURNS), (n) =>
        n ? String(n) : "No limit",
      )}
    </fieldset>
  );
}
