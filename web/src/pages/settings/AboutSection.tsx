import type { SystemSettings } from '../../api/settings'
import { Panel } from '../../components/Page'

/** Values that are set where the server starts. */
export function AboutSection({ settings }: { settings: SystemSettings }) {
  return (
    <Panel>
      <h2>About</h2>
      <p>Version: {settings.version}</p>
      <p>Public URL: {settings.public_url}</p>
      <p>Listen address: {settings.listen}</p>
    </Panel>
  )
}
