import Icon from "../Icon";
import { machineLabel, type Machine } from "../api";
import { LOCAL } from "../machine";

/** The value of the "Add a machine…" choice. */
const ADD = "add-machine";

/**
 * Which machine the window shows: This Mac or another one. Shown once there
 * is another machine; a window shows one machine at a time.
 */
export default function MachineSwitcher({
  machines,
  machine,
  onMachine,
  onManage,
  onExpand,
  compact = false,
}: {
  machines: Machine[];
  machine: string;
  onMachine: (id: string) => void;
  /** Opens Settings → Machines. */
  onManage: () => void;
  /** Widens the narrow sidebar, where the full switcher is. */
  onExpand?: () => void;
  /** The narrow sidebar: an icon that names the machine. */
  compact?: boolean;
}) {
  const label =
    machine === LOCAL
      ? "This Mac"
      : machineLabel(
          machines.find((m) => m.id === machine) || {
            id: machine,
            alias: "another machine",
          },
        );
  if (compact)
    return (
      <button
        className={`machine-switcher compact ${machine === LOCAL ? "" : "remote"}`}
        aria-label={`Machine: ${label}. Expand the sidebar to choose another`}
        title={`Machine: ${label}`}
        onClick={onExpand}
      >
        <Icon name="globe" size={18} />
      </button>
    );
  return (
    <label
      className={`machine-switcher ${machine === LOCAL ? "" : "remote"}`}
      title={`The window shows ${label}`}
    >
      <Icon name="globe" size={15} />
      <span className="sr-only">Machine</span>
      <select
        value={machine}
        onChange={(e) => {
          if (e.target.value === ADD) onManage();
          else onMachine(e.target.value);
        }}
      >
        <option value={LOCAL}>This Mac</option>
        {machines.map((m) => (
          <option key={m.id} value={m.id}>
            {machineLabel(m)}
          </option>
        ))}
        <option value={ADD}>Add a machine…</option>
      </select>
    </label>
  );
}
