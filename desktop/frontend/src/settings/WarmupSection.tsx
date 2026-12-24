import { useEffect, useState } from "react";
import AgentMark from "../AgentMark";
import ConfirmDialog from "../ui/ConfirmDialog";
import { when } from "../ui/format";
import { DAYS } from "./SchedulesSection";
import {
  api,
  errorText,
  toolLabel,
  type ToolName,
  type UsageWarmup,
  type WarmupAgent,
} from "../api";

/** How long before the usual start the message goes; warmupLead in Go. */
export const WARMUP_LEAD_MINUTES = 150;
const WINDOW_MINUTES = 300;

/** "06:30" for a start of "09:00" and an offset of -150 minutes. */
export function shiftClock(time: string, minutes: number) {
  const [hours, mins] = time.split(":").map(Number);
  if (Number.isNaN(hours) || Number.isNaN(mins)) return "";
  const total = (((hours * 60 + mins + minutes) % 1440) + 1440) % 1440;
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(Math.floor(total / 60))}:${pad(total % 60)}`;
}

/** When the message goes and when the window it starts resets. */
export function warmupTimes(start: string) {
  return {
    send: shiftClock(start, -WARMUP_LEAD_MINUTES),
    resets: shiftClock(start, WINDOW_MINUTES - WARMUP_LEAD_MINUTES),
  };
}

function daysText(days: string) {
  return (DAYS.find(([id]) => id === days)?.[1] || days).toLowerCase();
}

/** What came of the latest time, in words. */
export function warmupLastText(agent: WarmupAgent) {
  if (!agent.lastAt || !agent.lastResult) return "";
  const at = when(agent.lastAt, { inline: true });
  const note = agent.lastNote ? `: ${agent.lastNote}` : "";
  switch (agent.lastResult) {
    case "sent":
      return `Sent ${at}`;
    case "missed":
      return `Missed ${at}${note}`;
    case "held":
      return `Held ${at}${note.replace(/^: Held: /, ": ")}`;
    case "failed":
      return `Failed ${at}${note.replace(/^: Not sent: /, ": ")}`;
    default:
      return `Skipped ${at}${note}`;
  }
}

const TOOLS: ToolName[] = ["claude", "codex"];

/**
 * Starting a usage window before work: one small message to each agent a
 * set time before you usually start, sent by the machine ais runs on, so the
 * 5-hour window resets partway through your session.
 */
export default function WarmupSection() {
  const [settings, setSettings] = useState<UsageWarmup>();
  const [error, setError] = useState("");
  const [saved, setSaved] = useState("");
  const [busy, setBusy] = useState<ToolName>();
  const [enabling, setEnabling] = useState<ToolName>();
  function load() {
    return api
      .UsageWarmup()
      .then(setSettings)
      .catch((e) => setError(errorText(e)));
  }
  useEffect(() => {
    void load();
    // Keep "next" and "last" fresh while the page is open.
    const timer = window.setInterval(() => void load(), 30_000);
    return () => window.clearInterval(timer);
  }, []);
  async function save(tool: ToolName, change: Partial<WarmupAgent>) {
    if (!settings) return;
    const next = { ...settings[tool], ...change };
    setError("");
    setSaved("");
    setBusy(tool);
    try {
      await api.SaveUsageWarmup(tool, next);
      await load();
      const { send } = warmupTimes(next.start);
      setSaved(
        next.enabled
          ? `${toolLabel(tool)}: sends ${daysText(next.days)} at ${send}.`
          : `${toolLabel(tool)}: off.`,
      );
      return true;
    } catch (e) {
      setError(errorText(e));
      return false;
    } finally {
      setBusy(undefined);
    }
  }
  async function sendNow(tool: ToolName) {
    setError("");
    setSaved("");
    setBusy(tool);
    try {
      await api.SendUsageWarmup(tool);
      setSaved(`${toolLabel(tool)}: sent. A 5-hour window is running.`);
    } catch (e) {
      setError(`${toolLabel(tool)}: ${errorText(e)}`);
    } finally {
      await load();
      setBusy(undefined);
    }
  }
  const confirming = enabling && settings?.[enabling];
  return (
    <section aria-labelledby="settings-warmup">
      <h2 id="settings-warmup">Start a usage window before work</h2>
      <p className="setting-note">
        A plan&apos;s 5-hour window starts with its first message. ais can send
        each agent one short message {WARMUP_LEAD_MINUTES / 60} hours before you
        usually start, so the window resets partway through your session and one
        sitting gets close to two windows. It goes to the smallest model, with
        no tools and no project, and only when no window is running then. It
        opens no conversation. Spending limits hold it, and times are on the
        clock of the machine ais runs on, which must be on.
      </p>
      <div className="setting-group">
        {!settings && !error && <p className="setting-note">Reading…</p>}
        {settings && (
          <ul className="prompt-list warmup-list">
            {TOOLS.map((tool) => {
              const agent = settings[tool];
              const { send, resets } = warmupTimes(agent.start);
              const last = warmupLastText(agent);
              const label = toolLabel(tool);
              return (
                <li key={tool}>
                  <label
                    className="schedule-switch"
                    title={agent.enabled ? "Turn off" : "Turn on"}
                  >
                    <input
                      type="checkbox"
                      role="switch"
                      aria-label={`Start a ${label} usage window before work`}
                      checked={agent.enabled}
                      disabled={!!busy}
                      onChange={() =>
                        agent.enabled
                          ? void save(tool, { enabled: false })
                          : setEnabling(tool)
                      }
                    />
                  </label>
                  <div>
                    <strong>
                      <AgentMark tool={tool} dot /> {label}
                    </strong>
                    <div className="warmup-fields">
                      <label>
                        I usually start at
                        <input
                          type="time"
                          className="field"
                          aria-label={`${label}: I usually start at`}
                          value={agent.start}
                          required
                          disabled={!!busy}
                          onChange={(e) =>
                            /^\d\d:\d\d$/.test(e.target.value) &&
                            void save(tool, { start: e.target.value })
                          }
                        />
                      </label>
                      <select
                        className="field"
                        aria-label={`${label}: days`}
                        value={agent.days}
                        disabled={!!busy}
                        onChange={(e) =>
                          void save(tool, { days: e.target.value })
                        }
                      >
                        {DAYS.map(([id, text]) => (
                          <option key={id} value={id}>
                            {text}
                          </option>
                        ))}
                      </select>
                    </div>
                    <span>
                      Sends at {send}; the window resets at {resets}.
                    </span>
                    {agent.sending && <span>Sending…</span>}
                    {!agent.sending && agent.enabled && agent.next && (
                      <span>Next: {when(agent.next)}</span>
                    )}
                    {last && (
                      <span
                        className={
                          agent.lastResult === "sent" ? "" : "schedule-miss"
                        }
                      >
                        {last}
                      </span>
                    )}
                  </div>
                  <button
                    className="text-button"
                    aria-label={`Send ${label} a message now`}
                    title="Send the message now, whether or not a window is running"
                    disabled={!!busy || agent.sending}
                    onClick={() => void sendNow(tool)}
                  >
                    {busy === tool ? "Sending…" : "Send now"}
                  </button>
                </li>
              );
            })}
          </ul>
        )}
        {saved && (
          <p className="setting-note" role="status">
            {saved}
          </p>
        )}
        {error && (
          <p className="setting-note problem" role="alert">
            {error}
          </p>
        )}
      </div>
      {enabling && confirming && (
        <ConfirmDialog
          title={`Start a ${toolLabel(enabling)} usage window before work?`}
          confirmLabel="Turn on"
          cancelLabel="Cancel"
          busy={busy === enabling}
          onCancel={() => setEnabling(undefined)}
          onConfirm={() =>
            void save(enabling, { enabled: true }).then(() =>
              setEnabling(undefined),
            )
          }
        >
          <p>
            {DAYS.find(([id]) => id === confirming.days)?.[1]} at{" "}
            {warmupTimes(confirming.start).send}, if no 5-hour window is running
            then, ais will send {toolLabel(enabling)} one short message on its
            own. The window it starts resets at{" "}
            {warmupTimes(confirming.start).resets}. This uses a little of your{" "}
            {toolLabel(enabling)} plan.
          </p>
        </ConfirmDialog>
      )}
    </section>
  );
}
