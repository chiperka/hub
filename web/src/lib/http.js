/** Header objects of requests and responses as [name, value] pairs. */
export function headerList(h) {
  if (!h || typeof h !== 'object') return []
  return Object.entries(h).flatMap(([k, v]) => (Array.isArray(v) ? v : [v]).map((x) => [k, String(x)]))
}

export const header = (h, name) => headerList(h).find(([k]) => k.toLowerCase() === name.toLowerCase())?.[1] || ''

export const isSecret = (name) => /^(authorization|proxy-authorization|cookie|set-cookie)$|token|secret|api-?key|password/i.test(name)

/** Hides a secret value but keeps its scheme: "Bearer ••••••". */
export const mask = (value) => (/^(Bearer|Basic|Digest) /i.exec(value)?.[0] || '') + '••••••'

export function queryParams(url) {
  const q = (url || '').split('#')[0].split('?').slice(1).join('?')
  return q ? [...new URLSearchParams(q)] : []
}

/** Path with its query, without the address of the tested service. */
export const shortURL = (url) => (url || '').replace(/^[a-z]+:\/\/[^/]+/i, '') || '/'

const quote = (s) => `'${String(s).replace(/'/g, `'\\''`)}'`

export function toCurl(x, { hideSecrets = false } = {}) {
  const parts = [`curl -X ${x.method || 'GET'} ${quote(x.url)}`]
  for (const [k, v] of headerList(x.request_headers)) parts.push(`-H ${quote(`${k}: ${hideSecrets && isSecret(k) ? mask(v) : v}`)}`)
  if (x.request_body) parts.push(`--data-raw ${quote(x.request_body)}`)
  return parts.join(' \\\n  ')
}

const texts = {
  200: 'OK', 201: 'Created', 202: 'Accepted', 204: 'No Content', 301: 'Moved Permanently', 302: 'Found', 303: 'See Other', 304: 'Not Modified',
  307: 'Temporary Redirect', 308: 'Permanent Redirect', 400: 'Bad Request', 401: 'Unauthorized', 403: 'Forbidden', 404: 'Not Found',
  405: 'Method Not Allowed', 409: 'Conflict', 410: 'Gone', 413: 'Content Too Large', 415: 'Unsupported Media Type', 422: 'Unprocessable Content',
  429: 'Too Many Requests', 500: 'Internal Server Error', 501: 'Not Implemented', 502: 'Bad Gateway', 503: 'Service Unavailable', 504: 'Gateway Timeout',
}
export const statusText = (code) => texts[code] || ''

export const statusClass = (c) => (!c ? 'badge-neutral' : c >= 500 ? 'badge-red' : c >= 400 ? 'badge-amber' : c >= 300 ? 'badge-sky' : 'badge-green')
export const methodClass = (m) => ({ GET: 'badge-green', POST: 'badge-amber', PUT: 'badge-sky', PATCH: 'badge-violet', DELETE: 'badge-red' }[(m || 'GET').toUpperCase()] || 'badge-neutral')
