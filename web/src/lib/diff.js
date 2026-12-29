import { diffWordsWithSpace, parsePatch, structuredPatch } from 'diff'
import { escapeHTML, languageOf, prettyPrint } from './highlight'

const MAX = 1_000_000

/** Compares two texts; formats them first when that does not hide the difference. */
export function compare(before, after, name) {
  if (before === after) return { hunks: [], note: 'The contents are the same.' }
  if (before.length + after.length > MAX) return { hunks: [], note: 'The files are too large to compare here. Download them instead.' }
  const lang = languageOf({ name, text: before })
  const a = prettyPrint(before, lang)
  const b = prettyPrint(after, lang)
  if (a != null && b != null) {
    if (a !== b) return { hunks: hunksOf(a, b) }
    return { hunks: hunksOf(before, after), note: 'The values are the same, only the formatting differs.' }
  }
  return { hunks: hunksOf(before, after) }
}

const hunksOf = (a, b) => structuredPatch('', '', a, b, '', '', { context: 3 }).hunks

export function parse(patch) {
  try { return parsePatch(patch).flatMap((f) => f.hunks) } catch { return null }
}

/** Rows of a hunk: context lines, and removed lines paired with the added ones. */
export function rowsOf(hunk) {
  let o = hunk.oldStart
  let n = hunk.newStart
  const rows = []
  let removed = []
  let added = []
  const flush = () => {
    for (let i = 0; i < Math.max(removed.length, added.length); i++) {
      const l = removed[i]
      const r = added[i]
      if (l && r) [l.html, r.html] = words(l.text, r.text)
      rows.push({ left: l, right: r })
    }
    removed = []
    added = []
  }
  for (const line of hunk.lines) {
    const text = line.slice(1)
    if (line[0] === '-') removed.push({ no: o++, text, html: escapeHTML(text) })
    else if (line[0] === '+') added.push({ no: n++, text, html: escapeHTML(text) })
    else if (line[0] === ' ') {
      flush()
      const html = escapeHTML(text)
      rows.push({ same: true, left: { no: o++, text, html }, right: { no: n++, text, html } })
    }
  }
  flush()
  return rows
}

function words(a, b) {
  if (a.length + b.length > 4000) return [escapeHTML(a), escapeHTML(b)]
  let l = ''
  let r = ''
  for (const p of diffWordsWithSpace(a, b)) {
    const s = escapeHTML(p.value)
    if (p.removed) l += `<mark class="diff-del">${s}</mark>`
    else if (p.added) r += `<mark class="diff-add">${s}</mark>`
    else { l += s; r += s }
  }
  return [l, r]
}
