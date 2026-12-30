const order = { GET: 0, POST: 1, PUT: 2, PATCH: 3, DELETE: 4 }

/** "/v1/products/{id}/texts" belongs to products: the version and parameters name nothing. */
export function resourceOf(url) {
  return url.split('/').find((p) => p && !/^(api|v\d+)$/i.test(p) && !/^[{:]/.test(p))?.replace(/\?.*$/, '') || '/'
}

/** HTTP endpoints by what they work with, then the commands. */
export function groupEndpoints(list) {
  const by = new Map()
  for (const e of list) {
    const name = e.url ? resourceOf(e.url) : e.command ? 'Commands' : 'Other'
    const id = `${e.url ? 'http' : 'cli'}:${name}`
    if (!by.has(id)) by.set(id, { id, name, cli: !e.url, endpoints: [], tests: [] })
    by.get(id).endpoints.push(e)
    by.get(id).tests.push(...e.tests)
  }
  for (const g of by.values()) {
    g.endpoints.sort((a, b) => (a.url || a.command || a.name).localeCompare(b.url || b.command || b.name) || (order[a.method] ?? 9) - (order[b.method] ?? 9))
  }
  return [...by.values()].sort((a, b) => a.cli - b.cli || a.name.localeCompare(b.name))
}

/** Many descriptions only repeat the address or the command. */
export function ownDescription(e) {
  const text = (e.description || '').trim()
  return text === `${e.method} ${e.url}` || text === e.command || text === `CLI: ${e.command}` ? '' : text
}
