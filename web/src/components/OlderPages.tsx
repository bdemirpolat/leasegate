import type {
  UseInfiniteQueryResult,
  InfiniteData,
} from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { Alert } from './Alert'
import { Button } from './Button'
import { FormButtons } from './Form'
import { Muted } from './Muted'

type Props<T> = {
  query: UseInfiniteQueryResult<InfiniteData<T[]>>
  empty: string
  /** The text of the button that loads the next page. */
  more: string
  children: (list: T[]) => ReactNode
}

/** A list that is read page by page, newest first. */
export function OlderPages<T>({ query, empty, more, children }: Props<T>) {
  const list = query.data?.pages.flat() ?? []
  return (
    <>
      {query.isPending && <Muted>Loading…</Muted>}
      {query.data && list.length === 0 && <Muted>{empty}</Muted>}
      {list.length > 0 && children(list)}
      {query.error && <Alert>{query.error.message}</Alert>}
      {(query.hasNextPage || query.isError) && (
        <FormButtons>
          <Button
            variant="secondary"
            disabled={query.isFetching}
            onClick={() =>
              void (query.data ? query.fetchNextPage() : query.refetch())
            }
          >
            {query.isError ? 'Try again' : more}
          </Button>
        </FormButtons>
      )}
    </>
  )
}
