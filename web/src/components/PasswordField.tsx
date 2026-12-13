import { Field } from './Field'

type Props = {
  label: string
  value: string
  onChange: (password: string) => void
  /** 'new-password' asks for the 12 characters that the server wants. */
  autoComplete: 'current-password' | 'new-password'
  autoFocus?: boolean
}

export function PasswordField({
  label,
  value,
  onChange,
  autoComplete,
  autoFocus,
}: Props) {
  const isNew = autoComplete === 'new-password'
  return (
    <Field label={label} hint={isNew ? 'At least 12 characters.' : undefined}>
      {(control) => (
        <input
          {...control}
          type="password"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          autoComplete={autoComplete}
          autoFocus={autoFocus}
          minLength={isNew ? 12 : undefined}
          maxLength={128}
          required
        />
      )}
    </Field>
  )
}
