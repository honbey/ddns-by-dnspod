/**
 * The limits that name a request before it is made.
 *
 * Generated TypeScript types cannot carry a numeric bound, so the UI needs a
 * constant for each list cap instead of learning it from a 400. Both are 100
 * today because both are rows or hosts written one at a time; limits.test.ts
 * ties them to the contract and the server.
 */
export const MAX_BATCH_ITEMS = 100

/** How many hosts one DDNS task may carry (TaskInput.hosts.maxItems). */
export const MAX_TASK_HOSTS = 100

/** Whether this many records fit in one batch call. */
export function fitsOneBatch(count: number): boolean {
  return count <= MAX_BATCH_ITEMS
}

/** Whether this many hosts fit in one task. */
export function fitsTaskHosts(count: number): boolean {
  return count <= MAX_TASK_HOSTS
}
