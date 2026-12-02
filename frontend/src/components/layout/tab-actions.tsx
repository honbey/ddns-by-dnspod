import { createContext, useContext, type ReactNode } from 'react'
import { createPortal } from 'react-dom'

const TabActionsSlotContext = createContext<HTMLElement | null>(null)

/** A slot in the page heading, filled by whichever tab is mounted. */
export function TabActionsProvider({
  slot,
  children,
}: {
  slot: HTMLElement | null
  children: ReactNode
}) {
  return <TabActionsSlotContext.Provider value={slot}>{children}</TabActionsSlotContext.Provider>
}

/**
 * Buttons owned by a tab, rendered into the page heading's action slot so the
 * title row stays the single home for page-level controls.
 *
 * Only render this inside a TabActionsProvider; without one the buttons have
 * nowhere to go and are silently dropped.
 */
export function TabActions({ children }: { children: ReactNode }) {
  const slot = useContext(TabActionsSlotContext)
  return slot ? createPortal(children, slot) : null
}
