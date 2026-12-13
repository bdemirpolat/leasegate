import { accessLabels, type Access } from '../api/policies'
import { Field } from './Field'

type Props = {
  value: Access
  onChange: (access: Access) => void
  /** False for a database that only lets leasegate read. */
  canWrite?: boolean
}

export function AccessField({ value, onChange, canWrite = true }: Props) {
  return (
    <Field label="Access">
      {(control) => (
        <select
          {...control}
          value={value}
          onChange={(e) =>
            onChange(e.target.value === 'write' ? 'write' : 'read')
          }
        >
          <option value="read">{accessLabels.read}</option>
          <option value="write" disabled={!canWrite}>
            {accessLabels.write}
          </option>
        </select>
      )}
    </Field>
  )
}
