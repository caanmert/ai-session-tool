import { useEffect, useState } from "react";
import AgentMark from "../AgentMark";
import { api, errorText, toolLabel, type SpendingLimits } from "../api";

export const SPENDING_STOPS = [0, 50, 75, 90, 95];

/**
 * Stops for the turns ais starts on its own: scheduled tasks, failed checks
 * sent back and the waiting parts of a parallel run are held when an agent reports a plan limit used
 * up to its stop. They rest on the usage each agent reports; what you start
 * yourself is never held.
 */
export default function SpendingSection() {
  const [limits, setLimits] = useState<SpendingLimits>();
  const [error, setError] = useState("");
  const [saved, setSaved] = useState("");
  useEffect(() => {
    api
      .SpendingLimits()
      .then(setLimits)
      .catch((e) => {
        setLimits({ claude: 0, codex: 0 });
        setError(errorText(e));
      });
  }, []);
  async function change(tool: keyof SpendingLimits, stop: number) {
    if (!limits) return;
    const next = { ...limits, [tool]: stop };
    setError("");
    setSaved("");
    try {
      await api.SetSpendingLimits(next);
      setLimits(next);
      setSaved(
        stop
          ? `${toolLabel(tool)} stops at ${stop}%.`
          : `${toolLabel(tool)} has no stop.`,
      );
    } catch (e) {
      setError(errorText(e));
    }
  }
  return (
    <section aria-labelledby="settings-spending">
      <h2 id="settings-spending">Spending limits</h2>
      <p className="setting-note">
        ais holds the turns it would start on its own, scheduled tasks, failed
        checks sent back and the waiting parts of a parallel run, when an agent
        reports that any plan limit, session or week, is used up to its stop.
        What you start yourself is never held. If an agent can&apos;t report its
        usage, as with an API key, nothing is held.
      </p>
      <div className="setting-group spending-stops">
        {(["claude", "codex"] as const).map((tool) => (
          <label key={tool} className="spending-stop">
            <AgentMark tool={tool} dot />
            <span>{toolLabel(tool)}: stop at</span>
            <select
              className="field"
              value={limits?.[tool] ?? 0}
              disabled={!limits}
              onChange={(e) => void change(tool, Number(e.target.value))}
            >
              {SPENDING_STOPS.map((stop) => (
                <option key={stop} value={stop}>
                  {stop ? `${stop}% of a limit` : "Off"}
                </option>
              ))}
            </select>
          </label>
        ))}
      </div>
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
    </section>
  );
}
