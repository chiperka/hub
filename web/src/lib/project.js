import { reactive } from 'vue'
import { api } from '../api'

const KEY = 'chiperka.project'

/** The project the menu belongs to: the opened one, or the last one opened. */
export const project = reactive({ slug: localStorage.getItem(KEY) || '', list: null })

export function selectProject(slug) {
  if (!slug || slug === project.slug) return
  project.slug = slug
  localStorage.setItem(KEY, slug)
}

export async function loadProjects() {
  project.list = await api.get('/api/projects')
  if (!project.list.some((p) => p.slug === project.slug)) {
    const latest = [...project.list].sort((a, b) => b.last_run_at - a.last_run_at)[0]
    project.slug = latest?.slug || ''
  }
  return project.list
}
