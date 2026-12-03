/**
 * Keep a form dialog open after a failed save so what was typed can be retried.
 * The mutation's global error handler has already told the user what happened;
 * swallowing here only prevents the dialog from closing.
 */
export async function submitAndKeepOpen(submit: () => Promise<unknown>): Promise<void> {
  try {
    await submit()
  } catch {
    // The dialog stays open on purpose.
  }
}

/** Refresh the list and close the removal dialog, including after a partial failure. */
export async function finishRemoval(
  invalidate: () => Promise<unknown>,
  close: () => void
): Promise<void> {
  await invalidate()
  close()
}
