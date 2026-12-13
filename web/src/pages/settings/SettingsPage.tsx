import { useSystemSettings } from '../../api/settings'
import { Loaded } from '../../components/Loaded'
import { Page } from '../../components/Page'
import { AboutSection } from './AboutSection'
import { EmailSection } from './EmailSection'
import { LogsSection } from './LogsSection'
import { MonitoringSection } from './MonitoringSection'
import { OTelSection } from './OTelSection'
import { ResultsSection } from './ResultsSection'

/** What admins manage, except the things that have their own pages. */
export function SettingsPage({ address }: { address: string }) {
  const system = useSystemSettings()
  return (
    <Page title="Settings" narrow>
      <EmailSection address={address} />
      <ResultsSection />
      <MonitoringSection />
      <OTelSection />
      <Loaded query={system}>
        {(data) => (
          <>
            <LogsSection settings={data} />
            <AboutSection settings={data} />
          </>
        )}
      </Loaded>
    </Page>
  )
}
