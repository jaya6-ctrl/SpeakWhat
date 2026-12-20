export type DirectMessage = { id: string; sender_id: string; receiver_id: string; client_id: string; content: string; created_at: string }
export function mergeMessages(a: DirectMessage[], b: DirectMessage[]) {
  return [...new Map([...a, ...b].map((m) => [m.id, m])).values()].sort((x, y) => BigInt(x.id) < BigInt(y.id) ? -1 : BigInt(x.id) > BigInt(y.id) ? 1 : 0)
}
// If a background tab missed more than a page, restart from the newest page.
// Keeping the older disconnected window would make the missing gap unpageable.
export function hasHistoryGap(old: DirectMessage[], latest: DirectMessage[], hasMore: boolean) {
  return hasMore && old.length > 0 && latest.length > 0 && BigInt(old[old.length - 1].id) < BigInt(latest[0].id)
}
