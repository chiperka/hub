import { escapeHTML } from './highlight'

const colors = ['ansi-black', 'ansi-red', 'ansi-green', 'ansi-yellow', 'ansi-blue', 'ansi-magenta', 'ansi-cyan', 'ansi-white']

/** Turns terminal colours into HTML, drops the other escape sequences and escapes the rest. */
export function ansiToHTML(text) {
  let fg = ''
  let bg = ''
  let bold = false
  let out = ''
  // eslint-disable-next-line no-control-regex
  const re = /\x1b\[([0-9;]*)m|\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07]*\x07/g
  let last = 0
  const put = (s) => {
    if (!s) return
    const cls = [fg, bg && bg.replace('ansi-', 'ansi-bg-'), bold && 'ansi-bold'].filter(Boolean).join(' ')
    out += cls ? `<span class="${cls}">${escapeHTML(s)}</span>` : escapeHTML(s)
  }
  for (const m of text.matchAll(re)) {
    put(text.slice(last, m.index))
    last = m.index + m[0].length
    if (m[1] == null) continue
    const codes = m[1].split(';').map(Number)
    for (let i = 0; i < codes.length; i++) {
      const c = codes[i]
      if (c === 0) { fg = ''; bg = ''; bold = false }
      else if (c === 1) bold = true
      else if (c === 22) bold = false
      else if (c >= 30 && c <= 37) fg = colors[c - 30]
      else if (c >= 90 && c <= 97) fg = colors[c - 90]
      else if (c === 39) fg = ''
      else if (c >= 40 && c <= 47) bg = colors[c - 40]
      else if (c === 49) bg = ''
      else if (c === 38 || c === 48) i += codes[i + 1] === 5 ? 2 : 4 // 256 and true colours
    }
  }
  put(text.slice(last))
  return out
}

// eslint-disable-next-line no-control-regex
export const stripANSI = (s) => s.replace(/\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07]*\x07/g, '')
