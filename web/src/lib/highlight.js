import hljs from 'highlight.js/lib/core'
import bash from 'highlight.js/lib/languages/bash'
import css from 'highlight.js/lib/languages/css'
import ini from 'highlight.js/lib/languages/ini'
import javascript from 'highlight.js/lib/languages/javascript'
import json from 'highlight.js/lib/languages/json'
import markdown from 'highlight.js/lib/languages/markdown'
import php from 'highlight.js/lib/languages/php'
import sql from 'highlight.js/lib/languages/sql'
import xml from 'highlight.js/lib/languages/xml'
import yaml from 'highlight.js/lib/languages/yaml'

for (const [name, lang] of Object.entries({ bash, css, ini, javascript, json, markdown, php, sql, xml, yaml })) hljs.registerLanguage(name, lang)

// Highlighting a larger text would block the page.
const LIMIT = 400_000

const byExtension = {
  json: 'json', map: 'json', xml: 'xml', html: 'xml', htm: 'xml', svg: 'xml', yaml: 'yaml', yml: 'yaml', chiperka: 'yaml',
  sql: 'sql', sh: 'bash', js: 'javascript', css: 'css', php: 'php', ini: 'ini', env: 'ini', conf: 'ini', md: 'markdown',
}

export const extension = (name = '') => (/\.([a-z0-9]+)$/i.exec(name)?.[1] || '').toLowerCase()

export function languageOf({ name, contentType, text } = {}) {
  const ct = (contentType || '').toLowerCase()
  if (/json/.test(ct)) return 'json'
  if (/xml|html/.test(ct)) return 'xml'
  if (/yaml/.test(ct)) return 'yaml'
  if (/javascript/.test(ct)) return 'javascript'
  if (/css/.test(ct)) return 'css'
  const lang = byExtension[extension(name)]
  if (lang || extension(name)) return lang || ''
  const start = (text || '').trimStart()
  if (/^[[{]/.test(start) && isJSON(start)) return 'json'
  if (/^<(\?xml|!doctype|[a-z])/i.test(start)) return 'xml'
  return ''
}

function isJSON(s) {
  try { JSON.parse(s); return true } catch { return false }
}

export const escapeHTML = (s) => s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]))

/** Returns safe HTML: highlight.js escapes the text it marks up. */
export function highlight(text, lang) {
  if (!lang || text.length > LIMIT) return escapeHTML(text)
  try { return hljs.highlight(text, { language: lang, ignoreIllegals: true }).value } catch { return escapeHTML(text) }
}

/** Splits highlighted HTML into lines, closing and reopening the marks that span them. */
export function htmlLines(html) {
  const open = []
  return html.split('\n').map((line) => {
    const start = open.join('')
    for (const m of line.matchAll(/<span[^>]*>|<\/span>/g)) m[0] === '</span>' ? open.pop() : open.push(m[0])
    return start + line + '</span>'.repeat(open.length)
  })
}

/** Formats JSON and XML; returns null when there is nothing to format. */
export function prettyPrint(text, lang) {
  if (!text) return null
  if (lang === 'json') return prettyJSON(text)
  if (lang === 'xml') return prettyXML(text)
  return null
}

// Reindents the source instead of parsing it: JSON.parse would round long numbers,
// drop repeated keys and turn 1.0 into 1, and the view would then show another response.
function prettyJSON(text) {
  if (!isJSON(text)) return null
  const tokens = text.match(/"(?:\\.|[^"\\])*"|[[\]{},:]|[^\s[\]{},:"]+/g) || []
  let out = ''
  let depth = 0
  const nl = () => '\n' + '  '.repeat(depth)
  for (let i = 0; i < tokens.length; i++) {
    const t = tokens[i]
    if (t === '{' || t === '[') {
      const close = tokens[i + 1]
      if (close === '}' || close === ']') { out += t + close; i++; continue }
      depth++
      out += t + nl()
    } else if (t === '}' || t === ']') {
      depth--
      out += nl() + t
    } else if (t === ',') out += t + nl()
    else if (t === ':') out += ': '
    else out += t
  }
  return out
}

function prettyXML(text) {
  if (/<(pre|textarea|script|style)\b|<!\[CDATA\[/i.test(text)) return null
  const parts = text.replace(/>\s+</g, '><').match(/<[^>]+>|[^<]+/g)
  if (!parts) return null
  let depth = 0
  const lines = []
  for (let i = 0; i < parts.length; i++) {
    const p = parts[i]
    const pad = () => '  '.repeat(Math.max(0, depth))
    if (/^<\//.test(p)) { depth--; lines.push(pad() + p); continue }
    const opens = /^<[a-z_]/i.test(p) && !/\/>$/.test(p) && !/^<(br|img|hr|input|meta|link|col|area|base|source|wbr)\b/i.test(p)
    if (opens && parts[i + 1] && !parts[i + 1].startsWith('<') && /^<\//.test(parts[i + 2] || '')) {
      lines.push(pad() + p + parts[i + 1] + parts[i + 2]); i += 2; continue
    }
    if (opens && /^<\//.test(parts[i + 1] || '')) { lines.push(pad() + p + parts[i + 1]); i++; continue }
    lines.push(pad() + p)
    if (opens) depth++
  }
  return lines.join('\n')
}

/** Line ranges that can be folded, by indentation: Map of first line → last line. */
export function foldRanges(lines) {
  const out = new Map()
  const stack = []
  lines.forEach((l, i) => {
    const t = l.trimEnd()
    if (/^\s*[}\]],?$/.test(t)) {
      const start = stack.pop()
      if (start != null && i - start > 1) out.set(start, i)
    }
    if (/[{[]$/.test(t)) stack.push(i)
  })
  return out
}
