import * as Radix from '@radix-ui/react-dialog'
import type { ReactNode } from 'react'
import styles from './Dialog.module.css'

type Props = {
  title: string
  onClose: () => void
  /** False: only the buttons inside close it, not a click beside it. */
  easyClose?: boolean
  /** For two columns. */
  wide?: boolean
  children: ReactNode
}

/** A dialog that is open as long as it is rendered. */
export function Dialog({
  title,
  onClose,
  easyClose = true,
  wide = false,
  children,
}: Props) {
  const keep = (e: Event) => {
    if (!easyClose) e.preventDefault()
  }
  return (
    <Radix.Root open onOpenChange={(open) => !open && onClose()}>
      <Radix.Portal>
        <Radix.Overlay className={styles.overlay} />
        <Radix.Content
          className={`${styles.content} ${wide ? styles.wide : ''}`}
          aria-describedby={undefined}
          onInteractOutside={keep}
          onEscapeKeyDown={keep}
        >
          <Radix.Title className={styles.title}>{title}</Radix.Title>
          {children}
        </Radix.Content>
      </Radix.Portal>
    </Radix.Root>
  )
}
