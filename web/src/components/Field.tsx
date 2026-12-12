import { useId, type ReactNode } from 'react'
import styles from './Field.module.css'

/** Props to spread on the control, so it is styled and linked to its label and hint. */
type ControlProps = {
  id: string
  className: string
  'aria-describedby'?: string
}

type Props = {
  label: string
  hint?: ReactNode
  children: (control: ControlProps) => ReactNode
}

/** A form control with its label and an optional hint below it. */
export function Field({ label, hint, children }: Props) {
  const id = useId()
  const hintId = hint === undefined ? undefined : `${id}-hint`
  return (
    <div className={styles.field}>
      <label className={styles.label} htmlFor={id}>
        {label}
      </label>
      {children({ id, className: styles.control, 'aria-describedby': hintId })}
      {hint !== undefined && (
        <div id={hintId} className={styles.hint}>
          {hint}
        </div>
      )}
    </div>
  )
}
