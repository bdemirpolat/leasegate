import type { ReactNode } from 'react'
import styles from './Choices.module.css'

type Props = {
  label: string
  options: { value: string; label: string }[]
  value: string[]
  onChange: (value: string[]) => void
  hint?: ReactNode
  /** Shown when there are no options. */
  empty?: string
}

/** Checkboxes to choose any number of options. */
export function Choices({
  label,
  options,
  value,
  onChange,
  hint,
  empty = 'Nothing to choose yet.',
}: Props) {
  return (
    <fieldset className={styles.choices}>
      <legend className={styles.legend}>{label}</legend>
      {options.length === 0 && <div className={styles.hint}>{empty}</div>}
      <div className={styles.options}>
        {options.map((o) => (
          <Checkbox
            key={o.value}
            label={o.label}
            checked={value.includes(o.value)}
            onChange={(checked) =>
              onChange(
                checked
                  ? [...value, o.value]
                  : value.filter((v) => v !== o.value),
              )
            }
          />
        ))}
      </div>
      {hint && <div className={styles.hint}>{hint}</div>}
    </fieldset>
  )
}

type CheckboxProps = {
  label: string
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
}

export function Checkbox({
  label,
  checked,
  onChange,
  disabled,
}: CheckboxProps) {
  return (
    <label className={styles.option}>
      <input
        type="checkbox"
        checked={checked}
        disabled={disabled}
        onChange={(e) => onChange(e.target.checked)}
      />
      {label}
    </label>
  )
}
