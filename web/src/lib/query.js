import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'

let pending = null // changes made before the router has applied the previous ones

/**
 * A ref kept in the address, so that a reload or a link opens the same view. The
 * default value stays out of it. With `push` the Back button returns to the
 * previous value; use it for places, not for filters and small switches.
 */
export function useQuery(key, initial = '', { push = false } = {}) {
  const route = useRoute()
  const router = useRouter()
  return computed({
    get: () => route.query[key] ?? initial,
    set(value) {
      const query = { ...(pending ?? route.query), [key]: value === initial || value === '' ? undefined : String(value) }
      pending = query
      router[push ? 'push' : 'replace']({ query }).finally(() => { if (pending === query) pending = null })
    },
  })
}

/** The same for a set of values: ?service=php,nginx. */
export function useQueryList(key) {
  const value = useQuery(key)
  return computed({
    get: () => (value.value ? value.value.split(',') : []),
    set: (list) => { value.value = list.join(',') },
  })
}
