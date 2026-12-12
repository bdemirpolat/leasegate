import { useEffect, useState } from 'react'
import { formatTime, timeAgo, timeLeft } from '../lib/time'

/** The current time, updated every few milliseconds given. */
function useNow(every: number): number {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), every)
    return () => clearInterval(timer)
  }, [every])
  return now
}

/** A time like "5 minutes ago", with the exact time in a tooltip. */
export function TimeAgo({ iso }: { iso: string }) {
  const now = useNow(30_000)
  return (
    <time dateTime={iso} title={formatTime(iso)}>
      {timeAgo(iso, now)}
    </time>
  )
}

/** A live countdown like "12:05". */
export function Countdown({ iso }: { iso: string }) {
  const now = useNow(1000)
  return (
    <time dateTime={iso} title={formatTime(iso)}>
      {timeLeft(iso, now)}
    </time>
  )
}
