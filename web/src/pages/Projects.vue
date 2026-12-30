<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { FolderGit2, FolderKanban, Plus } from 'lucide-vue-next'
import { api } from '../api'
import { refreshOn } from '../live'
import { ago } from '../format'
import { loadOrgs, loadProjects, orgs } from '../lib/project'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import Spinner from '../components/Spinner.vue'
import RunProgress from '../components/RunProgress.vue'
import StatusBadge from '../components/StatusBadge.vue'
import Modal from '../components/Modal.vue'
import { toastError } from '../components/toast'

const props = defineProps({ org: String }) // without it, the projects of all organizations
const router = useRouter()
const all = ref(null)
const projects = computed(() => all.value?.filter((p) => !props.org || p.organization === props.org))
const adding = ref(false)
const form = ref({ slug: '', name: '', organization: '' })

const orgName = (slug) => orgs.list?.find((o) => o.slug === slug)?.name || slug

async function load() { all.value = await loadProjects() }
onMounted(load)
refreshOn('runs', load, 1000)

async function open() {
  const list = orgs.list || (await loadOrgs())
  form.value = { slug: '', name: '', organization: props.org || list[0]?.slug || '' }
  adding.value = true
}
async function create() {
  try {
    const p = await api.post('/api/projects', form.value)
    loadProjects()
    loadOrgs()
    router.push(`/projects/${p.slug}/settings`)
  } catch (e) { toastError(e) }
}
</script>

<template>
  <PageHeader title="Projects" :subtitle="org ? 'Each project has its tests, runs and connections.' : 'Projects of all your organizations.'">
    <button class="btn btn-primary" @click="open"><Plus class="h-4 w-4" />New project</button>
  </PageHeader>
  <Spinner v-if="!projects" />
  <div v-else-if="!projects.length" class="card"><EmptyState :icon="FolderKanban" title="No projects" text="Create one here, or set `cloud.project` in chiperka.yaml and the project appears on the first run." /></div>
  <div v-else class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
    <router-link v-for="p in projects" :key="p.id" :to="`/projects/${p.slug}`" class="card block p-4 transition hover:border-ink-500">
      <div class="flex items-start gap-3">
        <div class="grid h-10 w-10 shrink-0 place-items-center rounded-lg bg-indigo-500/15 text-indigo-300"><FolderGit2 v-if="p.connected" class="h-5 w-5" /><FolderKanban v-else class="h-5 w-5" /></div>
        <div class="min-w-0 flex-1">
          <div class="truncate font-medium text-ink-100"><span v-if="!org" class="font-normal text-ink-400">{{ orgName(p.organization) }} / </span>{{ p.name }}</div>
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
      <div v-if="!org"><label class="label" for="np-org">Organization</label><select id="np-org" v-model="form.organization" class="input"><option v-for="o in orgs.list" :key="o.id" :value="o.slug">{{ o.name }}</option></select></div>
      <div><label class="label">Slug (used by the CLI)</label><input v-model="form.slug" class="input font-mono" placeholder="my-api" autofocus /></div>
      <div><label class="label">Display name</label><input v-model="form.name" class="input" placeholder="My API" /></div>
    </div>
    <template #footer>
      <button class="btn" @click="adding = false">Cancel</button>
      <button class="btn btn-primary" @click="create">Create</button>
    </template>
  </Modal>
</template>
