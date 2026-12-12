import { useState } from 'react'
import { Button } from './Button'
import styles from './CopyButton.module.css'

type Props = {
  text: string
  /** Says what is copied, when a page has more than one copy button. */
  label?: string
  disabled?: boolean
}

export function CopyButton({ text, label, disabled }: Props) {
  const [copied, setCopied] = useState<string>()
  return (
    <Button
      variant="secondary"
      className={styles.button}
      disabled={disabled}
      aria-label={copied === text ? undefined : label}
      onClick={() => {
        void navigator.clipboard.writeText(text).then(() => setCopied(text))
      }}
    >
      {copied === text ? 'Copied' : 'Copy'}
    </Button>
  )
}
