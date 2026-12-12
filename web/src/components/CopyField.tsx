import type { ReactNode } from 'react'
import { CopyButton } from './CopyButton'
import styles from './CopyField.module.css'
import { Field } from './Field'

type Props = {
  label: string
  value: string
  hint?: ReactNode
  disabled?: boolean
}

/** A read-only value with a copy button. Long values wrap. */
export function CopyField({ label, value, hint, disabled }: Props) {
  return (
    <Field label={label} hint={hint}>
      {(control) => (
        <div className={styles.row}>
          <textarea
            {...control}
            className={`${control.className} ${styles.value}`}
            value={value}
            rows={1}
            readOnly
            onFocus={(e) => e.target.select()}
          />
          <CopyButton
            text={value}
            label={`Copy: ${label}`}
            disabled={disabled}
          />
        </div>
      )}
    </Field>
  )
}
