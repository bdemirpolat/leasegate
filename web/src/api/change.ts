import { useMutation, useQueryClient } from '@tanstack/react-query'

/**
 * A change on the server. One change can touch many lists (a revoke changes
 * requests, notifications and the audit log), so all of them are loaded again.
 */
export function useChange<In, Out = void>(
  mutationFn: (input: In) => Promise<Out>,
) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn,
    onSuccess: () => qc.invalidateQueries(),
  })
}
