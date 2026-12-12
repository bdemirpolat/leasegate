import type { UseQueryResult } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { Alert } from './Alert'
import { Button } from './Button'
import { Muted } from './Muted'

type Props<T> = {
  query: UseQueryResult<T>
  /** Shown for an empty list. */
  empty?: ReactNode
  children: (data: T) => ReactNode
}

/** Shows the loading, error and empty state of a query, else its data. */
export function Loaded<T>({ query, empty, children }: Props<T>) {
  if (query.data !== undefined) {
    const isEmpty = Array.isArray(query.data) && query.data.length === 0
    return isEmpty && empty ? <Muted>{empty}</Muted> : children(query.data)
  }
  if (query.isError) {
    return (
      <Alert>
        {query.error.message}
        <Button variant="secondary" onClick={() => void query.refetch()}>
          Try again
        </Button>
      </Alert>
    )
  }
  return <Muted>Loading…</Muted>
}
