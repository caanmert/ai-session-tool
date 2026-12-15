import { useCallback, useEffect, useRef, useState } from "react";
import App from "./App";
import Icon from "./Icon";
import MachineSwitcher from "./shell/MachineSwitcher";
import {
  api,
  errorText,
  machineLabel,
  onMachineLost,
  type Machine,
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
  | { state: "problem"; machine: string; error: string };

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
  const attempt = useRef(0);

  const reload = useCallback(() => {
    api
      .Machines()
      .then((list) => setMachines(list || []))
      .catch(() => setMachines([]));
  }, []);
  useEffect(reload, [reload]);

  const choose = useCallback((id: string) => {
    const seq = ++attempt.current;
    remember(id);
    if (id === LOCAL) {
      showMachine(LOCAL, "This Mac", null);
      setShown(LOCAL);
      setConnection({ state: "ready" });
      return;
    }
    setConnection({ state: "connecting", machine: id });
    api
      .ConnectMachine(id)
      .then((info) => {
        if (seq !== attempt.current) return;
        showMachine(id, machineLabel(info.machine), info.methods);
        setShown(id);
        setConnection({ state: "ready" });
      })
      .catch((e) => {
        if (seq !== attempt.current) return;
        setConnection({ state: "problem", machine: id, error: errorText(e) });
      });
  }, []);
  // Open on the machine shown last.
  useEffect(() => {
    const id = remembered();
    if (id !== LOCAL) choose(id);
  }, [choose]);
  // A lost connection ends that machine's app; Try again connects anew.
  const shownRef = useRef(shown);
  shownRef.current = shown;
  useEffect(
    () =>
      onMachineLost((id, error) => {
        if (id !== shownRef.current || id === LOCAL) return;
        attempt.current++;
        setConnection({
          state: "problem",
          machine: id,
          error: error || "The connection ended.",
        });
      }),
    [],
  );

  if (connection.state !== "ready") {
    const machine = machines.find((m) => m.id === connection.machine);
    const label = machine ? machineLabel(machine) : "the machine";
    return (
      <div className="machine-status">
        <MachineSwitcher
          machines={machines}
          machine={connection.machine}
          onMachine={choose}
          onManage={() => {
            choose(LOCAL);
            setManage(Date.now());
          }}
        />
        {connection.state === "connecting" ? (
          <div className="machine-status-body" role="status">
            <span className="loader" />
            <h1>Connecting to {label}…</h1>
            <p>
              {machine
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
              <button
                className="button primary"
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
  return (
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
    />
  );
}
