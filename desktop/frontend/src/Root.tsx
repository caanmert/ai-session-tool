import { useCallback, useEffect, useRef, useState } from "react";
import App from "./App";
import Icon from "./Icon";
import MachineSwitcher from "./shell/MachineSwitcher";
import SSHPrompt from "./shell/SSHPrompt";
import {
  type Attention,
  attentionChange,
  attentionNotices,
  wantedNotices,
} from "./shell/attention";
import {
  api,
  errorText,
  machineLabel,
  notifyAbout,
  onMachineChats,
  onMachinePrompt,
  onMachineState,
  type ChatState,
  type Machine,
  type MachinePrompt,
  type MachineStatus,
} from "./api";
import { LOCAL, showMachine } from "./machine";

/** The machine the window showed last, kept on this Mac. */
const chosenKey = "ais:machine:v1";

function remembered() {
  try {
    return window.localStorage.getItem(chosenKey) || LOCAL;
  } catch {
    return LOCAL;
  }
}

function remember(id: string) {
  try {
    if (id === LOCAL) window.localStorage.removeItem(chosenKey);
    else window.localStorage.setItem(chosenKey, id);
  } catch {
    // The window opens on This Mac next time.
  }
}

type Connection =
  | { state: "ready" }
  | { state: "connecting"; machine: string }
  | { state: "installing"; machine: string }
  | {
      state: "problem";
      machine: string;
      error: string;
      kind?: string;
      canInstall?: boolean;
    };

/** What another machine's open conversations last were, for its alerts. */
type Watched = {
  chats: ChatState[];
  seen: Map<string, string>;
  attention: Attention;
};

/**
 * The window around one machine's app: This Mac, or another machine reached
 * over SSH. The app is drawn anew for each machine, so nothing from one
 * machine shows on another.
 */
export default function Root() {
  const [machines, setMachines] = useState<Machine[]>([]);
  // The machine whose app is drawn: This Mac until another is connected.
  const [shown, setShown] = useState(() => {
    showMachine(LOCAL, "This Mac", null);
    return LOCAL;
  });
  const [connection, setConnection] = useState<Connection>({ state: "ready" });
  // A conversation to open once its machine is shown, from a clicked
  // notification.
  const [pendingChat, setPendingChat] = useState<{
    machine: string;
    chat: string;
  }>();
  // Settings → Machines, to open once the app is drawn.
  const [manage, setManage] = useState(0);
  // The shown machine's dropped connection, while the app reconnects.
  const [reconnecting, setReconnecting] = useState<MachineStatus>();
  // Questions ssh asks, answered one at a time.
  const [prompts, setPrompts] = useState<MachinePrompt[]>([]);
  const attempt = useRef(0);
  // Alerts and the Dock badge cover every machine: the shown one counts
  // itself, the others are read in the background.
  const shownWaiting = useRef(0);
  const watched = useRef(new Map<string, Watched>());

  const reload = useCallback(() => {
    api
      .Machines()
      .then((list) => setMachines(list || []))
      .catch(() => setMachines([]));
  }, []);
  useEffect(reload, [reload]);

  // Shows a problem, with the fix the app can make, if any.
  const showProblem = useCallback((id: string, error: string, seq: number) => {
    setConnection({ state: "problem", machine: id, error });
    api
      .MachineStatus(id)
      .then((status) => {
        if (seq !== attempt.current) return;
        setConnection({
          state: "problem",
          machine: id,
          error,
          kind: status.kind,
          canInstall: status.canInstall,
        });
      })
      .catch(() => {});
  }, []);
  const choose = useCallback(
    (id: string, install = false) => {
      const seq = ++attempt.current;
      remember(id);
      setReconnecting(undefined);
      if (id === LOCAL) {
        showMachine(LOCAL, "This Mac", null);
        setShown(LOCAL);
        setConnection({ state: "ready" });
        return;
      }
      setConnection({
        state: install ? "installing" : "connecting",
        machine: id,
      });
      (install ? api.InstallAIS(id) : api.ConnectMachine(id))
        .then((info) => {
          if (seq !== attempt.current) return;
          showMachine(id, machineLabel(info.machine), info.methods);
          setShown(id);
          setConnection({ state: "ready" });
        })
        .catch((e) => {
          if (seq !== attempt.current) return;
          showProblem(id, errorText(e), seq);
        });
    },
    [showProblem],
  );
  // Open on the machine shown last.
  useEffect(() => {
    const id = remembered();
    if (id !== LOCAL) choose(id);
  }, [choose]);
  const shownRef = useRef(shown);
  shownRef.current = shown;
  const machinesRef = useRef(machines);
  machinesRef.current = machines;
  // The app keeps the shown machine connected and reads the others.
  useEffect(() => {
    api.ShowingMachine(shown).catch(() => {});
    shownWaiting.current = 0;
    watched.current.delete(shown);
  }, [shown]);
  // A dropped connection to the shown machine: its app stays, read-only,
  // while the app reconnects; a problem that needs the user ends it.
  useEffect(
    () =>
      onMachineState((status) => {
        if (status.machine !== shownRef.current || status.machine === LOCAL)
          return;
        if (status.state === "reconnecting") setReconnecting(status);
        else if (status.state === "connected") setReconnecting(undefined);
        else if (status.state === "problem") {
          setReconnecting(undefined);
          attempt.current++;
          setConnection({
            state: "problem",
            machine: status.machine,
            error: status.error || "The connection ended.",
            kind: status.kind,
            canInstall: status.canInstall,
          });
        }
      }),
    [],
  );
  useEffect(
    () =>
      onMachinePrompt((prompt) =>
        setPrompts((list) =>
          prompt.done
            ? list.filter((p) => p.id !== prompt.id)
            : [...list.filter((p) => p.id !== prompt.id), prompt],
        ),
      ),
    [],
  );
  // A network that comes back, or the window shown again after sleep, tries
  // dropped connections at once.
  useEffect(() => {
    const now = () => void api.ReconnectMachines().catch(() => {});
    const visible = () => {
      if (document.visibilityState === "visible") now();
    };
    window.addEventListener("online", now);
    document.addEventListener("visibilitychange", visible);
    return () => {
      window.removeEventListener("online", now);
      document.removeEventListener("visibilitychange", visible);
    };
  }, []);
  // The Dock badge counts conversations waiting on every machine.
  const updateDock = useCallback((alert: boolean) => {
    let waiting = shownWaiting.current;
    for (const [machine, w] of watched.current)
      if (machine !== shownRef.current) waiting += w.attention.waiting;
    api.SetAttention(waiting, alert && !document.hasFocus()).catch(() => {});
  }, []);
  // Another machine's conversations changed: banners for what needs the
  // user there, whether or not the window has focus, since it shows
  // another machine.
  useEffect(
    () =>
      onMachineChats((machine, chats) => {
        if (machine === shownRef.current) return;
        const before = watched.current.get(machine);
        const { now: seen, notices } = attentionNotices(
          before?.seen ?? new Map(),
          chats,
        );
        const { now: attention, update } = attentionChange(
          before?.attention ?? { waiting: 0, busy: 0 },
          chats,
        );
        watched.current.set(machine, { chats, seen, attention });
        if (update) updateDock(update.alert);
        const known = machinesRef.current.find((m) => m.id === machine);
        const where =
          machine === LOCAL
            ? "This Mac"
            : known
              ? machineLabel(known)
              : "another machine";
        for (const notice of wantedNotices(notices).slice(0, 3))
          notifyAbout(
            machine,
            notice.title,
            `${notice.body} · on ${where}`,
            notice.chatId,
          ).catch(() => {});
      }),
    [updateDock],
  );

  const prompt = prompts[0] && (
    <SSHPrompt
      key={prompts[0].id}
      prompt={prompts[0]}
      onAnswer={(answer, ok) => {
        const id = prompts[0].id;
        setPrompts((list) => list.filter((p) => p.id !== id));
        api.AnswerPrompt(id, answer, ok).catch(() => {});
      }}
    />
  );
  if (connection.state !== "ready") {
    const machine = machines.find((m) => m.id === connection.machine);
    const label = machine ? machineLabel(machine) : "the machine";
    return (
      <div className="machine-status">
        {prompt}
        <MachineSwitcher
          machines={machines}
          machine={connection.machine}
          onMachine={choose}
          onManage={() => {
            choose(LOCAL);
            setManage(Date.now());
          }}
        />
        {connection.state === "connecting" ||
        connection.state === "installing" ? (
          <div className="machine-status-body" role="status">
            <span className="loader" />
            <h1>
              {connection.state === "installing"
                ? `Installing ais on ${label}…`
                : `Connecting to ${label}…`}
            </h1>
            <p>
              {connection.state === "installing"
                ? "Sending this app’s ais over SSH, then connecting."
                : machine
                  ? `Over SSH, as ssh ${machine.alias} does in Terminal.`
                  : "Over SSH."}
            </p>
          </div>
        ) : (
          <div className="machine-status-body">
            <Icon name="alert" size={28} />
            <h1>Can’t show {label}</h1>
            <p className="machine-status-error" role="alert">
              {connection.error}
            </p>
            <div className="machine-status-actions">
              {connection.canInstall && (
                <button
                  className="button primary"
                  onClick={() => choose(connection.machine, true)}
                >
                  {connection.kind === "not-found"
                    ? `Install ais on ${label}`
                    : `Update ais on ${label}`}
                </button>
              )}
              <button
                className={`button ${connection.canInstall ? "secondary" : "primary"}`}
                onClick={() => choose(connection.machine)}
              >
                <Icon name="refresh" size={15} />
                Try again
              </button>
              <button
                className="button secondary"
                onClick={() => choose(LOCAL)}
              >
                Back to This Mac
              </button>
              <button
                className="button secondary"
                onClick={() => {
                  choose(LOCAL);
                  setManage(Date.now());
                }}
              >
                Machine settings
              </button>
            </div>
          </div>
        )}
      </div>
    );
  }
  const shownMachine = machines.find((m) => m.id === shown);
  return (
    <>
      {prompt}
      {reconnecting && (
        <div className="machine-reconnecting" role="status">
          <span className="loader" />
          <span>
            <strong>
              Reconnecting to{" "}
              {shownMachine ? machineLabel(shownMachine) : "the machine"}…
            </strong>{" "}
            {reconnecting.attempt
              ? `Attempt ${reconnecting.attempt} failed; trying again in ${Math.max(1, Math.round((reconnecting.retryIn || 0) / 1000))} s. What you see is from before; work there goes on.`
              : "What you see is from before; work there goes on."}
          </span>
          <button
            className="button secondary small"
            onClick={() => void api.ReconnectMachines().catch(() => {})}
          >
            Try now
          </button>
          <button
            className="button secondary small"
            onClick={() => choose(LOCAL)}
          >
            Back to This Mac
          </button>
        </div>
      )}
      <div className="machine-frame" inert={!!reconnecting}>
        <App
          key={shown}
          machines={machines}
          machine={shown}
          onMachine={choose}
          onMachinesChanged={reload}
          openSettings={manage ? { id: "machines", at: manage } : undefined}
          openChat={pendingChat?.machine === shown ? pendingChat.chat : ""}
          onChatOpened={() => setPendingChat(undefined)}
          onChatElsewhere={(machine, chat) => {
            setPendingChat({ machine, chat });
            choose(machine);
          }}
          onAttention={(waiting, alert) => {
            shownWaiting.current = waiting;
            updateDock(alert);
          }}
        />
      </div>
    </>
  );
}
