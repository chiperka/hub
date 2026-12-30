import { computed, reactive } from 'vue'
import { api } from '../api'

const LAST_ORG = 'chiperka.organization'

export const project = reactive({ list: null })
export const orgs = reactive({ list: null })

/**
 * What the left menu belongs to: `home`, `org`, `project`, `admin` or `user`.
 * Runs and tests have addresses without their project, so their pages say it
 * with showRun() once they know; until then the menu stays as it was.
 */
export const nav = reactive({ kind: 'home', org: '', project: '' })

export const currentProject = computed(() => project.list?.find((p) => p.slug === nav.project))
export const currentOrg = computed(() => orgs.list?.find((o) => o.slug === (nav.org || currentProject.value?.organization)))

function show(kind, { org = '', project: slug = '' } = {}) {
  Object.assign(nav, { kind, org, project: slug })
  if (org) localStorage.setItem(LAST_ORG, org)
}

export function enterRoute(to) {
  if (to.meta.context) show(to.meta.context, { org: to.params.org, project: to.params.slug })
}

export function showRun(run) {
  if (run?.project) show('project', { org: run.organization, project: run.project })
  else if (run?.organization) show('org', { org: run.organization })
}

export async function loadProjects() {
  project.list = await api.get('/api/projects')
  return project.list
}

export async function loadOrgs() {
  orgs.list = await api.get('/api/orgs')
  return orgs.list
}

/** The organization opened last, else the first one. */
export async function lastOrg() {
  const list = orgs.list || (await loadOrgs())
  return list.find((o) => o.slug === localStorage.getItem(LAST_ORG)) || list[0]
}
