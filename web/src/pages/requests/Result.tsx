import { useRequestResult, type AccessRequest } from '../../api/requests'
import { Button } from '../../components/Button'
import { CopyButton } from '../../components/CopyButton'
import { FormButtons } from '../../components/Form'
import { Loaded } from '../../components/Loaded'
import { Muted } from '../../components/Muted'
import { Panel } from '../../components/Page'
import { Countdown } from '../../components/Time'
import { plural } from '../../lib/plural'
import styles from './RequestPage.module.css'

/** What the approved query returned. Only the person who asked sees it. */
export function Result({ request: r }: { request: AccessRequest }) {
  return (
    <Panel>
      <h2>Result</h2>
      {r.result_until ? (
        <Kept id={r.id} until={r.result_until} write={r.access === 'write'} />
      ) : (
        <p>The result was deleted. Ask again if you still need it.</p>
      )}
    </Panel>
  )
}

function Kept({
  id,
  until,
  write,
}: {
  id: string
  until: string
  write: boolean
}) {
  const result = useRequestResult(id)
  return (
    <Loaded query={result}>
      {({ result: res, error }) => {
        const text = res?.documents
          ? JSON.stringify(res.documents, null, 2)
          : error
        return (
          <>
            <Muted>
              Only you see this. It is deleted in <Countdown iso={until} />.
            </Muted>
            {error && <p>The query failed. MongoDB answered:</p>}
            {res && !res.documents && (
              <p>
                <strong>{plural(res.count, 'document')}</strong>{' '}
                {write ? 'changed' : 'matched'}.
              </p>
            )}
            {res?.truncated && <p>There are more documents than shown.</p>}
            {text && (
              <>
                <pre className={styles.result}>{text}</pre>
                <FormButtons>
                  <CopyButton text={text} label="Copy the result" />
                  {res?.documents && (
                    <Button variant="secondary" onClick={() => download(text)}>
                      Download JSON
                    </Button>
                  )}
                </FormButtons>
              </>
            )}
          </>
        )
      }}
    </Loaded>
  )
}

function download(text: string) {
  const url = URL.createObjectURL(
    new Blob([text], { type: 'application/json' }),
  )
  const link = document.createElement('a')
  link.href = url
  link.download = 'result.json'
  link.click()
  URL.revokeObjectURL(url)
}
