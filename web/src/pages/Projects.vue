<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { FolderGit2, FolderKanban, Plus } from 'lucide-vue-next'
import { api } from '../api'
import { refreshOn } from '../live'
import { ago } from '../format'
import { loadProjects } from '../lib/project'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import Spinner from '../components/Spinner.vue'
import RunProgress from '../components/RunProgress.vue'
import StatusBadge from '../components/StatusBadge.vue'
import Modal from '../components/Modal.vue'
import { toastError } from '../components/toast'

const router = useRouter()
const projects = ref(null)
const adding = ref(false)
const form = ref({ slug: '', name: '' })

async function load() { projects.value = await loadProjects() }
onMounted(load)
refreshOn('runs', load, 1000)

async function create() {
  try {
    const p = await api.post('/api/projects', form.value)
    router.push(`/projects/${p.slug}/settings`)
  } catch (e) { toastError(e) }
}
</script>

<template>
  <PageHeader title="Projects" subtitle="Each project has its tests, runs and connections. Workers and cloud servers are shared.">
    <button class="btn btn-primary" @click="adding = true"><Plus class="h-4 w-4" />New project</button>
  </PageHeader>
  <Spinner v-if="!projects" />
  <div v-else-if="!projects.length" class="card"><EmptyState :icon="FolderKanban" title="No projects" text="Create one here, or set `cloud.project` in chiperka.yaml and the project appears on the first run." /></div>
  <div v-else class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
    <router-link v-for="p in projects" :key="p.id" :to="`/projects/${p.slug}`" class="card block p-4 transition hover:border-ink-500">
      <div class="flex items-start gap-3">
        <div class="grid h-10 w-10 shrink-0 place-items-center rounded-lg bg-indigo-500/15 text-indigo-300"><FolderGit2 v-if="p.connected" class="h-5 w-5" /><FolderKanban v-else class="h-5 w-5" /></div>
        <div class="min-w-0 flex-1">
          <div class="truncate font-medium text-ink-100">{{ p.name }}</div>
          <div class="truncate text-xs text-ink-400">{{ p.repository_url ? p.repository_url.replace(/^https?:\/\/[^/]+\//, '') : p.slug }}</div>
        </div>
        <StatusBadge v-if="p.last_run" :status="p.last_run.status" size="sm" />
      </div>
      <template v-if="p.last_run">
        <RunProgress :run="p.last_run" class="mt-4" />
        <div class="mt-2 flex gap-3 text-xs text-ink-400"><span class="truncate">{{ p.last_run.passed }}/{{ p.last_run.total }} passed<template v-if="p.last_run.origin.branch"> on {{ p.last_run.origin.branch }}</template></span><span class="ml-auto shrink-0">{{ ago(p.last_run_at) }}</span></div>
      </template>
      <div v-else class="mt-4 text-xs text-ink-400">No runs yet</div>
      <div class="mt-3 border-t border-ink-800 pt-3 text-xs text-ink-400">{{ p.run_count }} {{ p.run_count === 1 ? 'run' : 'runs' }} · {{ p.connected ? 'connected to GitLab' : 'not connected to a repository' }}</div>
    </router-link>
  </div>

  <Modal v-if="adding" title="New project" @close="adding = false">
    <div class="space-y-3">
      <div><label class="label">Slug (used by the CLI)</label><input v-model="form.slug" class="input font-mono" placeholder="my-api" autofocus /></div>
      <div><label class="label">Display name</label><input v-model="form.name" class="input" placeholder="My API" /></div>
    </div>
    <template #footer>
      <button class="btn" @click="adding = false">Cancel</button>
      <button class="btn btn-primary" @click="create">Create</button>
    </template>
  </Modal>
</template>
