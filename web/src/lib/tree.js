/** Sorts tests into folders by their file. Folders with a single subfolder are joined into one row, folders with a single test give way to it. */
export function buildTree(tests) {
  const root = { id: '', name: '', folders: new Map(), tests: [] }
  for (const t of tests) {
    let node = root
    for (const part of t.file.split('/').slice(0, -1)) {
      if (!node.folders.has(part)) node.folders.set(part, { id: node.id ? `${node.id}/${part}` : part, name: part, folders: new Map(), tests: [] })
      node = node.folders.get(part)
    }
    node.tests.push(t)
  }
  const finish = (node) => {
    while (node.folders.size === 1 && !node.tests.length && node !== root) {
      const [only] = node.folders.values()
      node = { ...only, name: `${node.name}/${only.name}` }
    }
    const folders = [...node.folders.values()].map(finish)
    node.folders = folders.filter((f) => f.all.length > 1).sort((a, b) => a.name.localeCompare(b.name))
    node.tests = [...folders.filter((f) => f.all.length === 1).flatMap((f) => f.all), ...node.tests].sort((a, b) => a.name.localeCompare(b.name))
    node.all = [...node.folders.flatMap((f) => f.all), ...node.tests]
    return node
  }
  let top = finish(root)
  // What every test shares says nothing.
  while (top.folders.length === 1 && !top.tests.length) top = top.folders[0]
  return top
}

/** The rows to draw, given which folders are open. */
export function visibleRows(tree, isOpen) {
  const rows = []
  const walk = (node, depth) => {
    for (const f of node.folders) {
      const open = isOpen(f.id)
      rows.push({ folder: f, depth, open, key: `f:${f.id}` })
      if (open) walk(f, depth + 1)
    }
    for (const t of node.tests) rows.push({ test: t, depth, key: `t:${t.key}` })
  }
  walk(tree, 0)
  return rows
}
