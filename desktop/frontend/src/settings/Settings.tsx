import { useEffect, useState } from "react";
import AgentMark from "../AgentMark";
import {
  notificationsEnabled,
  notifyOnlyWhenNeeded,
  setNotificationsEnabled,
  setNotifyOnlyWhenNeeded,
} from "../shell/attention";
import { AppearanceSetting, type AppearanceControl } from "../Appearance";
import Icon from "../Icon";
import SkillsSection from "./SkillsSection";
import SavedPromptsSection from "./SavedPromptsSection";
import WorkCopiesSection from "./WorkCopiesSection";
import AutonomySection from "./AutonomySection";
import BacklogSection from "./BacklogSection";
import SchedulesSection from "./SchedulesSection";
import SpendingSection from "./SpendingSection";
import WarmupSection from "./WarmupSection";
import MachinesSection from "./MachinesSection";
import { can, currentMachine, onThisMac } from "../machine";
import { type Project, toolLabel, type AgentHealth, type Tool } from "../api";

const install: Record<string, string> = {
  claude: "npm install -g @anthropic-ai/claude-code",
  codex: "npm install -g @openai/codex",
};

const shortcuts: [string, string][] = [
  ["⌘N", "New task"],
  ["⌘K", "Search conversations, projects and actions"],
  ["⌘1 – ⌘9", "Switch to an open conversation by its place in the sidebar"],
  ["⌘,", "Open Settings"],
  ["⌘F", "Find in the open conversation"],
  ["⌘B", "Narrow or expand the sidebar"],
  ["⌘\\", "Show or hide changed files and session details"],
  ["Enter", "Send the message"],
  ["Shift Enter", "New line in the message"],
  ["@", "Find a file in the project and add its path to the message"],
  ["/", "Find a saved prompt or one of the agent's skills"],
  ["↑", "Recall your earlier messages (in an empty message box)"],
  ["↑ ↓", "Move through lists and open conversations"],
  ["Esc", "Close a dialog, or deny a request while its card has focus"],
];

export default function Settings({
  appearance,
  tools,
  health,
  checking,
  onCheck,
  projects = [],
  project = "",
  onOpenChat,
  focusSection,
  onMachinesChanged,
}: {
  appearance: AppearanceControl;
  tools: Tool[];
  health: AgentHealth[];
  checking: boolean;
  onCheck: () => void;
  /** For the Skills section: which project's skills to list. */
  projects?: Project[];
  project?: string;
  /** Opens a conversation, such as one a scheduled task started. */
  onOpenChat?: (chatId: string) => void;
  /** A section to scroll to, such as "schedules", with a changing key. */
  focusSection?: { id: string; at: number };
  /** Machines were added, changed or removed. */
  onMachinesChanged?: () => void;
}) {
  const [page, setPage] = useState(SETTINGS_PAGES[0].id);
  const local = onThisMac();
  // ⌘K opens a section: show the page it is on and bring it into view.
  useEffect(() => {
    if (!focusSection) return;
    setPage(pageOf(focusSection.id));
    requestAnimationFrame(() =>
      sectionElement(focusSection.id)?.scrollIntoView?.({ block: "start" }),
    );
  }, [focusSection]);
  const on = (id: string) => pageOf(id) === page && sectionShown(id);
  const [notify, setNotify] = useState(notificationsEnabled);
  const [needsOnly, setNeedsOnly] = useState(notifyOnlyWhenNeeded);
  const [notifyError, setNotifyError] = useState("");
  return (
    <div className="settings" role="region" aria-label="Settings">
      <SettingsNav
        page={page}
        onPage={(id) => {
          setPage(id);
          document.querySelector(".settings-page")?.scrollTo?.({ top: 0 });
        }}
        tools={tools}
      />
      <div className="settings-page" key={page}>
        <section aria-labelledby="settings-look" hidden={!on("look")}>
          {/* The control below carries the "Appearance" label. */}
          <h2 id="settings-look">Look</h2>
          <div className="setting-group">
            <AppearanceSetting {...appearance} />
            <p className="setting-note">
              System follows your Mac and changes with it.
            </p>
          </div>
        </section>

        <section
          aria-labelledby="settings-notifications"
          hidden={!on("notifications")}
        >
          <h2 id="settings-notifications">Notifications</h2>
          <div className="setting-group">
            <label className="setting-check">
              <input
                type="checkbox"
                role="switch"
                checked={notify}
                onChange={(e) => {
                  setNotify(e.target.checked);
                  setNotifyError(
                    setNotificationsEnabled(e.target.checked)
                      ? ""
                      : "This choice could not be saved and applies until you quit.",
                  );
                }}
              />
              <span>
                Notify me when an agent needs me or finishes
                <small>
                  Only while ais is in the background; clicking one opens its
                  conversation. macOS asks for permission the first time. The
                  Dock icon shows the count either way.
                </small>
              </span>
            </label>
            <label className="setting-check nested">
              <input
                type="checkbox"
                role="switch"
                checked={needsOnly}
                disabled={!notify}
                onChange={(e) => {
                  setNeedsOnly(e.target.checked);
                  setNotifyError(
                    setNotifyOnlyWhenNeeded(e.target.checked)
                      ? ""
                      : "This choice could not be saved and applies until you quit.",
                  );
                }}
              />
              <span>
                Only when an agent needs me
                <small>
                  An approval, a question or an error; not when a response just
                  finishes.
                </small>
              </span>
            </label>
            {notifyError && (
              <p className="setting-note" role="status">
                {notifyError}
              </p>
            )}
          </div>
        </section>

        <section aria-labelledby="settings-agents" hidden={!on("agents")}>
          <div className="settings-heading">
            <h2 id="settings-agents">Agents</h2>
            <button
              className="button secondary"
              disabled={checking}
              onClick={onCheck}
            >
              <Icon name="refresh" size={14} />
              {checking ? "Checking…" : "Check again"}
            </button>
          </div>
          <p className="setting-note">
            {local
              ? "ais uses the agents installed on this Mac and their own sign-in."
              : `ais uses the agents installed on ${currentMachine().label} and their own sign-in there.`}{" "}
            It looks in your PATH, ~/.local/bin, /opt/homebrew/bin and
            /usr/local/bin.
          </p>
          {tools.map((tool) => {
            const state = health.find((item) => item.tool === tool.name);
            return (
              <div
                className={`setting-group agent-card ${tool.available && !state?.problem && !state?.signIn ? "" : "missing"}`}
                key={tool.name}
              >
                <AgentMark tool={tool.name} />
                <div>
                  <strong>{toolLabel(tool.name)}</strong>
                  <code>{tool.available ? tool.path : install[tool.name]}</code>
                  {!tool.available && (
                    <small>
                      Install it with the command above, sign in from its
                      command line, then check again.
                    </small>
                  )}
                  {tool.available && state?.version && (
                    <small>Version {state.version}</small>
                  )}
                  {state?.problem && (
                    <small className="problem" role="alert">
                      {state.problem} Updating ais, or installing version{" "}
                      {state.tested} of this agent, should fix it.
                    </small>
                  )}
                  {tool.available && state?.signIn && (
                    <small className="problem">{state.signIn}</small>
                  )}
                </div>
                {tool.available && state?.problem ? (
                  <span className="chip status error">
                    <Icon name="alert" size={12} /> Not compatible
                  </span>
                ) : tool.available && state?.signIn ? (
                  <span className="chip status error">
                    <Icon name="alert" size={12} /> Not signed in
                  </span>
                ) : tool.available ? (
                  <span className="chip status found">
                    <Icon name="check" size={12} /> Installed
                  </span>
                ) : (
                  <span className="chip status error">
                    <Icon name="alert" size={12} /> Not installed
                  </span>
                )}
              </div>
            );
          })}
          <p className="setting-note">
            Checking asks each agent for its version, its options and whether it
            is signed in. It does not contact a model.
          </p>
        </section>

        {on("autonomy") && <AutonomySection projects={projects} />}

        {on("spending") && <SpendingSection />}

        {on("warmup") && <WarmupSection />}

        {on("skills") && (
          <SkillsSection tools={tools} projects={projects} project={project} />
        )}

        {on("prompts") && <SavedPromptsSection />}

        {on("schedules") && (
          <SchedulesSection
            tools={tools}
            projects={projects}
            onOpenChat={onOpenChat}
          />
        )}

        {on("backlog") && (
          <BacklogSection
            tools={tools}
            projects={projects}
            onOpenChat={onOpenChat}
          />
        )}

        {on("copies") && <WorkCopiesSection onOpenChat={onOpenChat} />}

        {on("machines") && <MachinesSection onChanged={onMachinesChanged} />}

        <section aria-labelledby="settings-shortcuts" hidden={!on("shortcuts")}>
          <h2 id="settings-shortcuts">Keyboard shortcuts</h2>
          <dl className="setting-group shortcut-list">
            {shortcuts.map(([keys, action]) => (
              <div key={keys}>
                <dt>{action}</dt>
                <dd>
                  <kbd>{keys}</kbd>
                </dd>
              </div>
            ))}
          </dl>
        </section>

        <section aria-labelledby="settings-data" hidden={!on("data")}>
          <h2 id="settings-data">Your data</h2>
          <p className="setting-note">
            Conversations opened here, drafts and review snapshots are stored on
            this Mac in the ais data folder. Each agent keeps its own
            transcripts in its own store. Nothing is sent to an agent until you
            start a task.
          </p>
        </section>
      </div>
    </div>
  );
}

/** Settings' sections, in order, for ⌘K. */
export const SETTINGS_SECTIONS: [string, string][] = [
  ["look", "Look"],
  ["notifications", "Notifications"],
  ["data", "Your data"],
  ["agents", "Agents"],
  ["autonomy", "Without asking"],
  ["spending", "Spending limits"],
  ["warmup", "Start a usage window before work"],
  ["skills", "Skills"],
  ["prompts", "Saved prompts"],
  ["schedules", "Scheduled tasks"],
  ["backlog", "Leftover usage"],
  ["copies", "Work copies"],
  ["machines", "Machines"],
  ["shortcuts", "Keyboard shortcuts"],
];

/**
 * Sections about a machine's own workspace, each with the method it needs:
 * shown for another machine only when that machine offers it.
 */
const SECTION_NEEDS: Record<string, string> = {
  autonomy: "Autonomy",
  spending: "SpendingLimits",
  warmup: "UsageWarmup",
  skills: "AgentSkills",
  prompts: "SavedPrompts",
  schedules: "Schedules",
  backlog: "Backlog",
  copies: "WorkCopies",
};

/** Whether a Settings section applies to the machine the window shows. */
export const sectionShown = (id: string) =>
  !SECTION_NEEDS[id] || can(SECTION_NEEDS[id]);

/** The Settings sections for the machine the window shows. */
export const settingsSections = () =>
  SETTINGS_SECTIONS.filter(([id]) => sectionShown(id));

/** The pages of Settings, one shown at a time, and the sections on each. */
export const SETTINGS_PAGES: {
  id: string;
  label: string;
  sections: string[];
}[] = [
  {
    id: "general",
    label: "General",
    sections: ["look", "notifications", "data"],
  },
  {
    id: "agents",
    label: "Agents",
    sections: ["agents", "spending", "warmup"],
  },
  { id: "autonomy", label: "Without asking", sections: ["autonomy"] },
  { id: "skills", label: "Skills", sections: ["skills"] },
  { id: "prompts", label: "Saved prompts", sections: ["prompts"] },
  { id: "schedules", label: "Scheduled tasks", sections: ["schedules"] },
  { id: "backlog", label: "Leftover usage", sections: ["backlog"] },
  { id: "copies", label: "Work copies", sections: ["copies"] },
  { id: "machines", label: "Machines", sections: ["machines"] },
  { id: "shortcuts", label: "Keyboard shortcuts", sections: ["shortcuts"] },
];

function pageOf(section: string) {
  return (
    SETTINGS_PAGES.find((page) => page.sections.includes(section))?.id ||
    SETTINGS_PAGES[0].id
  );
}

function sectionElement(id: string) {
  return document.getElementById(`settings-${id}`)?.closest("section");
}

/**
 * Settings' pages, down the side: one page shows at a time, so Settings
 * never becomes one long scroll. An agent that is missing is flagged here.
 */
function SettingsNav({
  page,
  onPage,
  tools,
}: {
  page: string;
  onPage: (id: string) => void;
  tools: Tool[];
}) {
  const missing = tools.filter((tool) => !tool.available).length;
  const pages = SETTINGS_PAGES.filter((p) => p.sections.some(sectionShown));
  return (
    <nav className="settings-nav" aria-label="Settings sections">
      {pages.map(({ id, label }) => (
        <button
          key={id}
          type="button"
          aria-current={page === id ? "page" : undefined}
          onClick={() => onPage(id)}
        >
          {label}
          {id === "agents" && missing > 0 && (
            <small className="settings-nav-note">{missing} not installed</small>
          )}
        </button>
      ))}
    </nav>
  );
}
