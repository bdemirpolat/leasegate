import { useState } from 'react'
import type { ActivityAccess } from '../../api/history'
import styles from './ActivityPage.module.css'
import { graph } from './graph'

// The drawing has its own units: it scales with the page.
const width = 900
const nodeWidth = 220
const nodeHeight = 40
const row = 52
const columnX = [0, (width - nodeWidth) / 2, width - nodeWidth]
const titles = ['Who', 'Database', 'Collection']

const cut = (text: string) =>
  text.length > 28 ? `${text.slice(0, 27)}…` : text

/** Who had access to which database and collection, as a diagram. */
export function AccessFlow({ access }: { access: ActivityAccess[] }) {
  const [active, setActive] = useState<string>()
  const { columns, links } = graph(access)
  const height = Math.max(...columns.map((c) => c.length)) * row
  const places = new Map(
    columns.flatMap((column, i) => {
      const top = (height - column.length * row) / 2 + (row - nodeHeight) / 2
      return column.map((n, j) => [n.key, { x: columnX[i], y: top + j * row }])
    }),
  )
  const most = Math.max(...links.map((l) => l.weight))
  return (
    <div className={styles.scroll}>
      <div className={styles.titles} aria-hidden="true">
        {titles.map((t) => (
          <span key={t}>{t}</span>
        ))}
      </div>
      <svg
        className={styles.flow}
        viewBox={`-2 -2 ${width + 4} ${height + 4}`}
        role="group"
        aria-label="Diagram of access. The table below has the same data."
      >
        {links.map((l) => {
          const a = places.get(l.from)
          const b = places.get(l.to)
          if (!a || !b) return null
          const x1 = a.x + nodeWidth
          // Two lines between the same boxes run side by side.
          const both = links.some(
            (o) => o.from === l.from && o.to === l.to && o.write !== l.write,
          )
          const shift = both ? (l.write ? 7 : -7) : 0
          const y1 = a.y + nodeHeight / 2 + shift
          const y2 = b.y + nodeHeight / 2 + shift
          const middle = (x1 + b.x) / 2
          const faded = active && l.from !== active && l.to !== active
          return (
            <path
              key={`${l.from}>${l.to}>${l.write}`}
              className={`${l.write ? styles.write : styles.read} ${faded ? styles.faded : ''}`}
              d={`M${x1} ${y1}C${middle} ${y1} ${middle} ${y2} ${b.x} ${y2}`}
              strokeWidth={2 + (8 * l.weight) / most}
            />
          )
        })}
        {columns.flat().map((n) => {
          const p = places.get(n.key)
          if (!p) return null
          return (
            <g
              key={n.key}
              className={styles.node}
              tabIndex={0}
              onMouseEnter={() => setActive(n.key)}
              onMouseLeave={() => setActive(undefined)}
              onFocus={() => setActive(n.key)}
              onBlur={() => setActive(undefined)}
            >
              <title>{`${n.label}, ${n.detail}`}</title>
              <rect
                x={p.x}
                y={p.y}
                width={nodeWidth}
                height={nodeHeight}
                rx={6}
              />
              <text className={styles.label} x={p.x + 10} y={p.y + 17}>
                {cut(n.label)}
              </text>
              <text className={styles.detail} x={p.x + 10} y={p.y + 32}>
                {cut(n.detail)}
              </text>
            </g>
          )
        })}
      </svg>
      <ul className={styles.legend}>
        <li>
          <svg className={styles.key} viewBox="0 0 32 8" aria-hidden="true">
            <path className={styles.read} d="M0 4H32" strokeWidth={4} />
          </svg>
          Read
        </li>
        <li>
          <svg className={styles.key} viewBox="0 0 32 8" aria-hidden="true">
            <path className={styles.write} d="M0 4H32" strokeWidth={4} />
          </svg>
          Write (dashed)
        </li>
        <li>A thicker line: more requests and queries.</li>
      </ul>
    </div>
  )
}
