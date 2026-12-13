import { useState } from 'react'
import { useChangePassword } from '../../api/auth'
import { Alert } from '../../components/Alert'
import { Button } from '../../components/Button'
import { Form, FormButtons } from '../../components/Form'
import { PasswordField } from '../../components/PasswordField'
import { Status } from '../../components/Status'

export function ChangePassword() {
  const change = useChangePassword()
  const [oldPassword, setOld] = useState('')
  const [newPassword, setNew] = useState('')
  return (
    <>
      <h2>Password</h2>
      <Form
        onSubmit={() =>
          change.mutate(
            { old_password: oldPassword, new_password: newPassword },
            {
              onSuccess: () => {
                setOld('')
                setNew('')
              },
            },
          )
        }
      >
        <PasswordField
          label="Old password"
          value={oldPassword}
          onChange={setOld}
          autoComplete="current-password"
        />
        <PasswordField
          label="New password"
          value={newPassword}
          onChange={setNew}
          autoComplete="new-password"
        />
        {change.error && <Alert>{change.error.message}</Alert>}
        <Status>
          {change.isSuccess &&
            'Password changed. Your other sessions are logged out.'}
        </Status>
        <FormButtons>
          <Button type="submit" disabled={change.isPending}>
            Change password
          </Button>
        </FormButtons>
      </Form>
    </>
  )
}
