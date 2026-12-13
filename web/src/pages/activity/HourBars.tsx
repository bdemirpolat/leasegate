import type { ActivityHour } from '../../api/history'
import { formatHour } from '../../lib/time'
import styles from './ActivityPage.module.css'

const width = 480
const height = 120
const slot = width / 24

type Props = {
  title: string
  hours: ActivityHour[]
  value: 'requests' | 'queries'
}

/** One number per hour, as bars. */
export function HourBars({ title, hours, value }: Props) {
  const most = Math.max(1, ...hours.map((h) => h[value]))
  const total = hours.reduce((sum, h) => sum + h[value], 0)
  return (
    <figure className={styles.hours}>
      <figcaption>
        <strong>{title}</strong>
        <span>
          {total} in total, at most {total ? most : 0} in one hour
        </span>
      </figcaption>
      <svg
        viewBox={`0 0 ${width} ${height + 1}`}
        role="img"
        aria-label={`${title}: ${total} in total`}
      >
        <path className={styles.baseline} d={`M0 ${height}H${width}`} />
        {hours.map((h, i) => {
          const bar = (h[value] / most) * (height - 4)
          const x = i * slot + 1
          const round = Math.min(4, bar)
          return (
            <g key={h.start} className={styles.hour}>
              <title>{`${formatHour(h.start)}: ${h[value]}`}</title>
              <rect x={i * slot} y={0} width={slot} height={height} />
              {bar > 0 && (
                <path
                  d={`M${x} ${height}v${round - bar}q0 ${-round} ${round} ${-round}h${slot - 2 - 2 * round}q${round} 0 ${round} ${round}v${bar - round}z`}
                />
              )}
            </g>
          )
        })}
      </svg>
      <div className={styles.axis} aria-hidden="true">
        {[0, 8, 16, 23].map((i) => (
          <span key={i}>{hours[i] && formatHour(hours[i].start)}</span>
        ))}
      </div>
    </figure>
  )
}
