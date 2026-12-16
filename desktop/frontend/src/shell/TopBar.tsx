import Icon from "../Icon";
import { toolLabel, type AgentUsage, type Snapshot } from "../api";
import { tightest } from "../usage/limits";

export default function TopBar({
  snapshot,
  project,
  busy,
  onProject,
  onAddProject,
  onSearch,
  rail = false,
  onToggleSidebar,
  usage,
  onUsage,
  needs = 0,
  onNeeds,
  onSettings,
  page,
}: {
  snapshot?: Snapshot;
  project: string;
  busy: boolean;
  onProject: (path: string) => void;
  /** Adds a project folder; absent where that is not possible. */
  onAddProject?: () => void;
  onSearch: () => void;
  /** The sidebar is narrowed to icons. */
  rail?: boolean;
  onToggleSidebar?: () => void;
  /** Each agent's plan limits, once read. */
  usage?: AgentUsage[];
  /** Opens Usage; absent where usage is not read. */
  onUsage?: () => void;
  /** How many conversations wait for you, and where they are shown. */
  needs?: number;
  onNeeds?: () => void;
  onSettings: () => void;
  /** The page on screen, to mark Usage or Settings as current. */
  page?: string;
}) {
  // Each agent's tightest limit, as a percentage.
  const glance = (usage || []).flatMap((agent) => {
    const worst = tightest(agent);
    return worst ? [{ agent, worst }] : [];
  });
  const usageText = glance
    .map(
      ({ agent, worst }) =>
        `${toolLabel(agent.tool)} ${worst.label} ${Math.round(worst.percent)}%`,
    )
    .join(", ");
  return (
    <header className="top-bar">
      <div className="top-brand">
        {!rail && (
          <>
            <span className="brand-symbol" aria-hidden="true">
              <Icon name="terminal" size={15} />
            </span>
            <strong>ais</strong>
          </>
        )}
        {onToggleSidebar && (
          <button
            className="icon-button sidebar-toggle"
            aria-label={rail ? "Expand sidebar" : "Narrow sidebar"}
            aria-controls="app-sidebar"
            aria-expanded={!rail}
            title={`${rail ? "Expand" : "Narrow"} the sidebar (⌘B)`}
            onClick={onToggleSidebar}
          >
            <Icon name="sidebar" size={17} />
          </button>
        )}
      </div>
      <div className="project-switcher">
        <Icon name="folder" size={15} />
        <select
          aria-label="Project"
          value={project}
          onChange={(e) => onProject(e.target.value)}
        >
          <option value="">All projects</option>
          {snapshot?.projects.map((p) => (
            <option key={p.path} value={p.path} title={p.path}>
              {p.name || p.path}
              {p.available ? "" : " (folder unavailable)"}
            </option>
          ))}
        </select>
        {onAddProject && (
          <button
            className="icon-button"
            aria-label="Add project folder"
            title="Add project folder"
            onClick={onAddProject}
            disabled={busy}
          >
            <Icon name="plus" size={15} />
          </button>
        )}
      </div>
      <button className="search" aria-haspopup="dialog" onClick={onSearch}>
        <Icon name="search" size={15} />
        <span>Search or run a command</span>
        <kbd>⌘K</kbd>
      </button>
      <div className="top-actions">
        {!!needs && onNeeds && (
          <button
            className="need-pill"
            aria-label={`${needs} need you`}
            title={`${needs} need you. Open the board`}
            onClick={onNeeds}
          >
            <Icon name="alert" size={12} />
            {needs}
            <span className="need-words"> need you</span>
          </button>
        )}
        {onUsage && (
          <button
            className="usage-glance"
            aria-label="Usage"
            aria-current={page === "usage" ? "page" : undefined}
            title={usageText ? `${usageText}. Open Usage` : "Usage"}
            onClick={onUsage}
          >
            {glance.length ? (
              glance.map(({ agent, worst }) => (
                <span key={agent.tool} className={`glance ${worst.level}`}>
                  <span className="glance-bar" aria-hidden="true">
                    <i
                      className={agent.tool}
                      style={{ width: `${Math.min(100, worst.percent)}%` }}
                    />
                  </span>
                  {Math.round(worst.percent)}%
                </span>
              ))
            ) : (
              <Icon name="gauge" size={17} />
            )}
          </button>
        )}
        <button
          className="icon-button"
          aria-label="Settings"
          aria-current={page === "settings" ? "page" : undefined}
          title="Settings (⌘,)"
          onClick={onSettings}
        >
          <Icon name="settings" size={17} />
        </button>
      </div>
    </header>
  );
}
