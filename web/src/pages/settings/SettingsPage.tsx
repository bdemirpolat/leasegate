import { useSystemSettings } from '../../api/settings'
import { Loaded } from '../../components/Loaded'
import { Page } from '../../components/Page'
import { AboutSection } from './AboutSection'
import { EmailSection } from './EmailSection'
import { HistorySection } from './HistorySection'
import { LogsSection } from './LogsSection'
import { MonitoringSection } from './MonitoringSection'
import { OTelSection } from './OTelSection'
import { ResultsSection } from './ResultsSection'
import { TimeZoneSection } from './TimeZoneSection'

/** What admins manage, except the things that have their own pages. */
export function SettingsPage({ address }: { address: string }) {
  const system = useSystemSettings()
  return (
    <Page title="Settings" narrow>
      <EmailSection address={address} />
      <ResultsSection />
      <HistorySection />
      <MonitoringSection />
      <OTelSection />
      <Loaded query={system}>
        {(data) => (
          <>
            <TimeZoneSection saved={data.time_zone} />
            <LogsSection settings={data} />
            <AboutSection settings={data} />
          </>
        )}
      </Loaded>
    </Page>
  )
}
