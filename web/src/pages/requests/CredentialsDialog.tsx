import type { Credentials } from '../../api/requests'
import { Button } from '../../components/Button'
import { CopyField } from '../../components/CopyField'
import { Dialog } from '../../components/Dialog'
import { FormButtons } from '../../components/Form'
import { Countdown } from '../../components/Time'

type Props = { credentials: Credentials; onClose: () => void }

/** Shows the temporary user. The password cannot be shown again. */
export function CredentialsDialog({ credentials: c, onClose }: Props) {
  return (
    <Dialog title="Your temporary access" onClose={onClose} easyClose={false}>
      <p>
        Copy it now: the password is <strong>shown only once</strong>. The user
        is removed in <Countdown iso={c.expires_at} />.
      </p>
      <CopyField label="Connection string" value={c.uri} />
      <CopyField label="User name" value={c.username} />
      <CopyField label="Password" value={c.password} />
      <FormButtons>
        <Button onClick={onClose}>I copied it</Button>
      </FormButtons>
    </Dialog>
  )
}
