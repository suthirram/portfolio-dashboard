import { api } from '../../lib/api/client'

// A shared id → username cache for admin screens. useAdminUsers fills it
// with every list it loads, so a page opened after /admin (the Logos page)
// usually finds its names already here; only an id nobody has seen costs one
// request, which includes hidden accounts so a suggestion from one still
// shows a name.
const names = new Map<string, string>()

export function rememberUserNames(users: Array<{ id: string; username: string }>) {
  for (const user of users) names.set(user.id, user.username)
}

export function cachedUserName(userId: string): string | undefined {
  return names.get(userId)
}

// resolveUserNames makes sure every id has a cached name, fetching the full
// list once when any is missing. A failed fetch leaves the ids unresolved
// (callers show the id) rather than breaking the page.
export async function resolveUserNames(userIds: string[]): Promise<void> {
  if (userIds.every(userId => names.has(userId))) return
  try {
    rememberUserNames(await api.adminListUsers(true))
  } catch {
    // Ids stay unresolved.
  }
}

// forgetUserNames empties the cache; tests use it to start clean.
export function forgetUserNames() {
  names.clear()
}
