import type { ActivityAccess } from '../../api/history'

/** One box of the diagram: a person or agent, a database or a collection. */
export type Node = {
  key: string
  label: string
  detail: string
  weight: number
}

export type Link = {
  from: string
  to: string
  weight: number
  write: boolean
}

/** Most boxes per column. The rest is one box "N more". */
const shown = 10

/** The three columns and the lines between them, busiest first. */
export function graph(access: ActivityAccess[]) {
  const columns = [new Map<string, Node>(), new Map(), new Map()]
  const rows = access.map((a) => {
    const dot = a.resource.indexOf('.')
    const db = a.resource.slice(0, dot)
    const collection = a.resource.slice(dot + 1)
    const database = `${a.cluster_name}/${db}`
    const nodes = [
      {
        key: `${a.who.id}/${a.who.agent ?? ''}`,
        label: a.who.agent ? `Agent ${a.who.agent}` : a.who.email,
        detail: a.who.agent ? `of ${a.who.email}` : 'Person',
      },
      { key: database, label: db, detail: a.cluster_name },
      {
        key: `${database}.${collection}`,
        label: collection === '*' ? 'All collections' : collection,
        detail: db,
      },
    ]
    // Every access counts once, and each query leasegate ran for it.
    const weight = a.requests + a.queries
    nodes.forEach((n, i) => {
      const old = columns[i].get(n.key)
      columns[i].set(n.key, { ...n, weight: (old?.weight ?? 0) + weight })
    })
    return { keys: nodes.map((n) => n.key), weight, write: a.write }
  })

  const moved = new Map<string, string>()
  const top = columns.map((column, i) => {
    const all: Node[] = [...column.values()].sort((a, b) => b.weight - a.weight)
    if (all.length <= shown) return all
    const rest = all.slice(shown - 1)
    const more = {
      key: `more${i}`,
      label: `${rest.length} more`,
      detail: 'See the table below',
      weight: rest.reduce((sum, n) => sum + n.weight, 0),
    }
    rest.forEach((n) => moved.set(n.key, more.key))
    return [...all.slice(0, shown - 1), more]
  })
  // Collections stay near their database, so fewer lines cross.
  const databases = top[1].map((n) => n.detail + '/' + n.label)
  top[2].sort(
    (a, b) =>
      databases.findIndex((d) => a.key.startsWith(d + '.')) -
      databases.findIndex((d) => b.key.startsWith(d + '.')),
  )

  const links = new Map<string, Link>()
  for (const row of rows) {
    const keys = row.keys.map((k) => moved.get(k) ?? k)
    for (const i of [0, 1]) {
      // Read and write are two lines, so a write does not colour the reads.
      const id = `${keys[i]}>${keys[i + 1]}>${row.write}`
      const old = links.get(id)
      links.set(id, {
        from: keys[i],
        to: keys[i + 1],
        weight: (old?.weight ?? 0) + row.weight,
        write: row.write,
      })
    }
  }
  return { columns: top, links: [...links.values()] }
}
