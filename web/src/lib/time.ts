const short = new Intl.DateTimeFormat(undefined, {
  dateStyle: 'medium',
  timeStyle: 'short',
})

/** A date and time in the user's time zone. */
export function formatTime(iso: string): string {
  return short.format(new Date(iso))
}

const hour = new Intl.DateTimeFormat(undefined, {
  hour: '2-digit',
  minute: '2-digit',
})

/** Only the time of day, in the user's time zone. */
export function formatHour(iso: string): string {
  return hour.format(new Date(iso))
}

/** The time left until iso, like "12:05" or "1:02:05". Never below 0:00. */
export function timeLeft(iso: string, now: number): string {
  const total = Math.max(0, Math.ceil((Date.parse(iso) - now) / 1000))
  const two = (n: number) => String(n).padStart(2, '0')
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = two(total % 60)
  return hours > 0
    ? `${hours}:${two(minutes)}:${seconds}`
    : `${minutes}:${seconds}`
}

const relative = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' })

/** Like "5 minutes ago". Older than a week: the date and time. */
export function timeAgo(iso: string, now: number): string {
  const minutes = Math.round((Date.parse(iso) - now) / 60_000)
  if (Math.abs(minutes) < 60) return relative.format(minutes, 'minute')
  const hours = Math.round(minutes / 60)
  if (Math.abs(hours) < 24) return relative.format(hours, 'hour')
  const days = Math.round(hours / 24)
  return Math.abs(days) <= 7 ? relative.format(days, 'day') : formatTime(iso)
}
