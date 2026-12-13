import type { ReactNode } from 'react'
import { Muted } from './Muted'

/** What a change did, when the form stays open. Read by screen readers. */
export function Status({ children }: { children?: ReactNode }) {
  return <div role="status">{children && <Muted>{children}</Muted>}</div>
}
