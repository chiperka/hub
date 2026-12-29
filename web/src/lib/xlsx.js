import { strFromU8, unzipSync } from 'fflate'

const MAX_ROWS = 500

/** Reads the sheets of an .xlsx file as rows of texts, enough for a preview. */
export function readXLSX(bytes) {
  let size = 0
  const files = unzipSync(bytes, {
    filter: (f) => {
      if (!/^xl\/(workbook\.xml|sharedStrings\.xml|_rels\/workbook\.xml\.rels|worksheets\/[^/]+\.xml)$/.test(f.name)) return false
      size += f.originalSize
      if (size > 100 * 1024 * 1024) throw new Error('The workbook is too large to preview.')
      return true
    },
  })
  const xml = (name) => (files[name] ? new DOMParser().parseFromString(strFromU8(files[name]), 'application/xml') : null)
  const all = (node, tag) => (node ? [...node.getElementsByTagNameNS('*', tag)] : [])
  const textOf = (node) => all(node, 't').filter((t) => t.parentNode.localName !== 'rPh').map((t) => t.textContent).join('')

  const shared = all(xml('xl/sharedStrings.xml'), 'si').map(textOf)
  const targets = Object.fromEntries(all(xml('xl/_rels/workbook.xml.rels'), 'Relationship').map((r) => [r.getAttribute('Id'), r.getAttribute('Target')]))
  return all(xml('xl/workbook.xml'), 'sheet').map((s) => {
    const rid = [...s.attributes].find((a) => a.localName === 'id' && a.name !== 'id')?.value
    const target = (targets[rid] || '').replace(/^\/?(xl\/)?/, 'xl/')
    const rowNodes = all(xml(target), 'row')
    const rows = rowNodes.slice(0, MAX_ROWS).map((row) => {
      const cells = []
      for (const c of all(row, 'c')) {
        const col = columnIndex(c.getAttribute('r')) ?? cells.length
        const v = all(c, 'v')[0]?.textContent ?? ''
        const type = c.getAttribute('t')
        if (col < 200) cells[col] = type === 's' ? shared[Number(v)] ?? '' : type === 'inlineStr' ? textOf(c) : type === 'b' ? (v === '1' ? 'TRUE' : 'FALSE') : v
      }
      return Array.from(cells, (x) => x ?? '')
    })
    return { name: s.getAttribute('name'), rows, total: rowNodes.length }
  })
}

function columnIndex(ref) {
  const letters = /^[A-Z]+/.exec(ref || '')?.[0]
  if (!letters) return null
  return [...letters].reduce((n, l) => n * 26 + l.charCodeAt(0) - 64, 0) - 1
}

/** Reads CSV or TSV with quoted values; the separator is guessed from the first line. */
export function readCSV(text, separator) {
  const first = text.slice(0, text.indexOf('\n') + 1 || undefined)
  const sep = separator || [';', '\t', ','].map((s) => [s, first.split(s).length]).sort((a, b) => b[1] - a[1])[0][0]
  const rows = []
  let row = []
  let cell = ''
  let quoted = false
  let total = 0
  const endRow = () => { row.push(cell); cell = ''; if (rows.length < MAX_ROWS) rows.push(row); row = []; total++ }
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (quoted) {
      if (ch !== '"') cell += ch
      else if (text[i + 1] === '"') { cell += '"'; i++ } else quoted = false
    } else if (ch === '"' && cell === '') quoted = true
    else if (ch === sep) { row.push(cell); cell = '' }
    else if (ch === '\n') endRow()
    else if (ch !== '\r') cell += ch
  }
  if (cell || row.length) endRow()
  return { name: '', rows, total }
}
