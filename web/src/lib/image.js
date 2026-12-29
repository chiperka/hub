/** Splits a Docker image reference the way Docker does. */
export function parseImage(image) {
  let [rest, digest] = image.split('@')
  let tag = ''
  const colon = rest.lastIndexOf(':')
  if (colon > rest.lastIndexOf('/')) { tag = rest.slice(colon + 1); rest = rest.slice(0, colon) }
  const first = rest.split('/')[0]
  const hasRegistry = rest.includes('/') && (/[.:]/.test(first) || first === 'localhost')
  return { image, registry: hasRegistry ? first : 'Docker Hub', repository: hasRegistry ? rest.slice(first.length + 1) : rest, tag: tag || (digest ? digest : 'latest') }
}
