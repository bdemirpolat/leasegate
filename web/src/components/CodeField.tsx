import { Field } from './Field'

type Props = {
  value: string
  onChange: (code: string) => void
  hint?: string
  /** For a login: the code may be empty, and the form starts elsewhere. */
  optional?: boolean
}

/** A 6-digit code from an authenticator app. */
export function CodeField({ value, onChange, hint, optional }: Props) {
  return (
    <Field label="6-digit code" hint={hint}>
      {(control) => (
        <input
          {...control}
          value={value}
          onChange={(e) => onChange(e.target.value.replace(/\D/g, ''))}
          inputMode="numeric"
          autoComplete="one-time-code"
          pattern="[0-9]{6}"
          title="6 digits"
          maxLength={6}
          required={!optional}
          autoFocus={!optional}
        />
      )}
    </Field>
  )
}
