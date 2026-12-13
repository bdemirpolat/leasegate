import { Field } from '../../components/Field'

type Props = {
  value: string
  onChange: (reason: string) => void
  /** Says who reads it. */
  hint: string
}

export function ReasonField({ value, onChange, hint }: Props) {
  return (
    <Field label="Reason" hint={hint}>
      {(control) => (
        <textarea
          {...control}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          rows={3}
          maxLength={500}
          required
        />
      )}
    </Field>
  )
}
