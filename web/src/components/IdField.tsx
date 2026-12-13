import { Field } from './Field'

type Props = {
  value: string
  onChange: (id: string) => void
  placeholder: string
}

/** The ID of something new. It is used in URLs, so it has few characters. */
export function IdField({ value, onChange, placeholder }: Props) {
  return (
    <Field
      label="ID"
      hint="Small letters and digits. It cannot be changed later."
    >
      {(control) => (
        <input
          {...control}
          value={value}
          onChange={(e) => onChange(e.target.value.trim().toLowerCase())}
          placeholder={placeholder}
          required
          pattern="[a-z0-9]+"
          title="Small letters and digits only"
          maxLength={30}
          autoComplete="off"
          spellCheck={false}
        />
      )}
    </Field>
  )
}
