import type { UseMutationResult } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { Alert } from './Alert'
import { Button } from './Button'
import { Dialog } from './Dialog'
import { Form, FormButtons } from './Form'

type Props<In> = {
  title: string
  /** Names the exact thing and what happens. */
  children: ReactNode
  confirmLabel: string
  cancelLabel?: string
  change: UseMutationResult<unknown, Error, In>
  input: In
  onClose: () => void
}

/** Asks before a change that is hard to take back. Closes when it worked. */
export function ConfirmDialog<In>({
  title,
  children,
  confirmLabel,
  cancelLabel = 'Cancel',
  change,
  input,
  onClose,
}: Props<In>) {
  return (
    <Dialog title={title} onClose={onClose}>
      <Form onSubmit={() => change.mutate(input, { onSuccess: onClose })}>
        {change.error && <Alert>{change.error.message}</Alert>}
        {children}
        <FormButtons>
          <Button type="submit" variant="danger" disabled={change.isPending}>
            {confirmLabel}
          </Button>
          <Button variant="secondary" onClick={onClose}>
            {cancelLabel}
          </Button>
        </FormButtons>
      </Form>
    </Dialog>
  )
}
