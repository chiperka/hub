// Failures with the same cause belong together: one broken service fails many tests.

const what = (type) => ({ stdout: 'standard output', stderr: 'error output' }[type.replace(/^.*\./, '').toLowerCase()] || type)

/** What a message of the worker says, without the names that differ between tests. */
export function describe(message) {
  const text = (message || '').trim()
  let m
  if (!text) return 'Failed without a message'
  if ((m = /^Expected status code (\d+), got (\d+)/.exec(text))) return `Status ${m[2]} instead of ${m[1]}`
  if ((m = /^Expected exit code (-?\d+), got (-?\d+)/.exec(text))) return `Exit code ${m[2]} instead of ${m[1]}`
  if (/^Body does not match snapshot /.test(text)) return 'The response differs from its snapshot'
  if (/^Snapshot file .* not found/.test(text)) return 'The snapshot is missing'
  if ((m = /^Artifact "([^"]+)" does not match snapshot /.exec(text))) return `The file ${m[1]} differs from its snapshot`
  if ((m = /^(\S+) does not match snapshot /.exec(text))) return `The ${what(m[1])} differs from its snapshot`
  return text.split('\n')[0]
}

/** The same without values that change from test to test. */
const signature = (title) => title
  .replace(/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/gi, '…')
  .replace(/\b(?=[0-9a-f]*\d)[0-9a-f]{8,}\b/gi, '…')
  .replace(/\d{4}-\d\d-\d\d[T ]\d\d:\d\d(:\d\d)?\S*/g, '…')

const knownStatus = /^(Status|Exit code) /

/** Groups the failed tests by cause: the largest first, those with new failures before the rest. */
export function groupFailures(tests, baseline = {}) {
  const by = new Map()
  for (const t of tests) {
    const title = describe(t.error_message)
    const key = knownStatus.test(title) ? title : signature(title).replace(/\d+(\.\d+)?/g, '…')
    if (!by.has(key)) by.set(key, { key, title, tests: [], fresh: 0, known: 0 })
    const g = by.get(key)
    // Values that differ are left out of the heading; each test shows its own.
    if (g.title !== title) { g.title = key; g.varies = true }
    g.tests.push(t)
    const before = baseline[t.id]?.status
    if (before === 'passed') g.fresh++
    else if (before) g.known++
  }
  const rank = (t) => ({ passed: 0, undefined: 1 }[baseline[t.id]?.status] ?? 2)
  const groups = [...by.values()]
  for (const g of groups) g.tests.sort((a, b) => rank(a) - rank(b) || a.id - b.id)
  return groups.sort((a, b) => (b.fresh > 0) - (a.fresh > 0) || b.tests.length - a.tests.length || a.tests[0].id - b.tests[0].id)
}

/** Tests by folder: two levels below the one that all files share. */
export function byFolder(tests) {
  const dirs = tests.map((t) => (t.suite_file || '').split('/').slice(0, -1))
  let shared = dirs.length ? dirs[0].length : 0
  for (const d of dirs) {
    let i = 0
    while (i < shared && i < d.length && d[i] === dirs[0][i]) i++
    shared = i
  }
  const by = new Map()
  tests.forEach((t, i) => {
    const name = dirs[i].slice(shared, shared + 2).join(' / ') || dirs[i].at(-1) || t.suite
    if (!by.has(name)) by.set(name, { name, tests: [], ms: 0 })
    const f = by.get(name)
    f.tests.push(t)
    f.ms += t.duration_ms || 0
  })
  return [...by.values()].sort((a, b) => a.name.localeCompare(b.name))
}
