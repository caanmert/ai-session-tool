/** How long ago, in the fewest characters: "now", "6m", "2h", "3d". */
export function since(at: string | undefined, now = Date.now()) {
  const then = at ? Date.parse(at) : NaN;
  if (Number.isNaN(then)) return "";
  const minutes = Math.max(0, Math.floor((now - then) / 60_000));
  if (minutes < 1) return "now";
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h`;
  return `${Math.floor(hours / 24)}d`;
}
