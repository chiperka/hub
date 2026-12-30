<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ChevronRight, ExternalLink, FolderGit2, GitBranch, Library, PlayCircle, Settings } from 'lucide-vue-next'
import { api } from '../api'
import { refreshOn } from '../live'
import { ago, duration, runDuration } from '../format'
import PageHeader from '../components/PageHeader.vue'
import RunOrigin from '../components/RunOrigin.vue'
import RunProgress from '../components/RunProgress.vue'
import Spinner from '../components/Spinner.vue'
import StatusBadge from '../components/StatusBadge.vue'
import StatusIcon from '../components/StatusIcon.vue'
import EmptyState from '../components/EmptyState.vue'

const props = defineProps({ slug: String })
const router = useRouter()
const data = ref(null)
async function load() {
  try { data.value = await api.get(`/api/projects/${props.slug}`) } catch (e) { if (e.status === 404) router.replace('/projects') }
}
onMounted(load)
refreshOn('runs', load, 800)
const p = computed(() => data.value?.project)
const last = computed(() => p.value?.last_run)
const base = computed(() => `/projects/${props.slug}`)
</script>

<template>
  <Spinner v-if="!p" />
  <template v-else>
    <PageHeader :title="p.name">
      <template #eyebrow>
        <div class="mb-1 flex items-center gap-1 text-xs text-ink-400"><router-link :to="`/orgs/${p.organization}`" class="hover:text-ink-200">{{ p.organization }}</router-link><ChevronRight class="h-3 w-3" />{{ p.slug }}</div>
      </template>
      <template #meta>
        <a v-if="p.repository_url" :href="p.repository_url" target="_blank" rel="noopener noreferrer" class="mt-1 inline-flex items-center gap-1 text-sm text-ink-300 hover:text-white hover:underline">{{ p.repository_url.replace(/^https?:\/\//, '') }}<ExternalLink class="h-3.5 w-3.5" /></a>
      </template>
      <router-link v-if="p.connected" class="btn btn-primary" :to="`${base}/collection`"><Library class="h-4 w-4" />Open collection</router-link>
    </PageHeader>

    <div v-if="!p.connected" class="card mb-4 flex flex-wrap items-center gap-4 p-4">
      <div class="grid h-10 w-10 shrink-0 place-items-center rounded-lg bg-indigo-500/15 text-indigo-300"><FolderGit2 class="h-5 w-5" /></div>
      <div class="min-w-0 flex-1 basis-64">
        <div class="font-medium text-ink-100">Connect the repository</div>
        <p class="text-sm text-ink-400">Then you can browse the tests of any branch here and run them without CI.</p>
      </div>
      <router-link class="btn btn-primary" :to="`${base}/settings`"><Settings class="h-4 w-4" />Connect</router-link>
    </div>

    <router-link v-if="last" :to="`/runs/${last.id}`" class="card mb-4 block p-4 transition hover:border-ink-500">
      <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
        <h2 class="text-sm font-medium text-ink-300">Last run<template v-if="p.default_branch"> of {{ p.default_branch }}</template></h2>
        <StatusBadge :status="last.status" />
        <span class="ml-auto text-xs text-ink-400">{{ ago(last.started_at) }} · {{ duration(runDuration(last)) }}</span>
      </div>
      <div class="mt-3 flex flex-wrap items-baseline gap-x-6 gap-y-1">
        <span class="text-2xl font-semibold text-emerald-300">{{ last.passed }}<span class="ml-1.5 text-sm font-normal text-ink-400">passed</span></span>
        <span class="text-2xl font-semibold" :class="last.failed + last.errored ? 'text-red-300' : 'text-ink-400'">{{ last.failed + last.errored }}<span class="ml-1.5 text-sm font-normal text-ink-400">failed</span></span>
        <span class="text-2xl font-semibold text-ink-200">{{ last.total }}<span class="ml-1.5 text-sm font-normal text-ink-400">total</span></span>
      </div>
      <RunProgress :run="last" height="h-2" class="mt-3" />
      <div class="mt-3 text-xs text-ink-400"><RunOrigin :origin="last.origin" :links="false" title /></div>
    </router-link>

    <div class="grid items-start gap-4 xl:grid-cols-2">
      <section class="card overflow-hidden">
        <div class="card-header"><h2 class="card-title">Branches</h2></div>
        <EmptyState v-if="!data.branches.length" :icon="GitBranch" title="No branches yet" text="A branch appears here after its first run from CI or from the collection." />
        <ul v-else class="divide-y divide-ink-800">
          <li v-for="b in data.branches" :key="b.name" class="flex items-center gap-3 px-4 py-2.5 hover:bg-ink-850">
            <StatusIcon :status="b.last?.status" />
            <router-link :to="{ path: `${base}/runs`, query: { branch: b.name } }" class="min-w-0 flex-1">
              <span class="block truncate text-sm text-ink-100">{{ b.name }}</span>
              <span class="block truncate text-xs text-ink-400">{{ b.last?.origin.commit_title || `${b.runs} ${b.runs === 1 ? 'run' : 'runs'}` }}</span>
            </router-link>
            <span v-if="b.last" class="shrink-0 text-right text-xs text-ink-400"><span :class="b.last.failed + b.last.errored ? 'text-red-300' : 'text-emerald-300'">{{ b.last.passed }}/{{ b.last.total }}</span><br>{{ ago(b.last.started_at) }}</span>
          </li>
        </ul>
      </section>
      <section class="card overflow-hidden">
        <div class="card-header"><h2 class="card-title">Recent runs</h2><router-link :to="`${base}/runs`" class="link text-xs">View all</router-link></div>
        <EmptyState v-if="!data.runs.length" :icon="PlayCircle" title="No runs yet" text="Run the tests with `chiperka test --cloud`, or from the collection." />
        <ul v-else class="divide-y divide-ink-800">
          <li v-for="r in data.runs" :key="r.id">
            <router-link :to="`/runs/${r.id}`" class="flex items-center gap-3 px-4 py-2.5 hover:bg-ink-850">
              <StatusIcon :status="r.status" />
              <span class="min-w-0 flex-1 text-xs text-ink-400"><RunOrigin v-if="r.origin.commit" :origin="r.origin" :links="false" class="text-ink-200" /><span v-else class="font-mono text-ink-200">{{ r.id }}</span><span class="block">{{ r.source === 'ui' ? 'from the hub' : 'from the CLI' }} · {{ r.total }} {{ r.total === 1 ? 'test' : 'tests' }} · {{ duration(runDuration(r)) }}</span></span>
              <span class="shrink-0 text-xs text-ink-400">{{ ago(r.started_at) }}</span>
            </router-link>
          </li>
        </ul>
      </section>
    </div>
  </template>
</template>
