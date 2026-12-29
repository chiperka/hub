import { Braces, Database, File, FileArchive, FileCode2, FileDiff, FileImage, FileSpreadsheet, FileText, ScrollText } from 'lucide-vue-next'
import { extension } from './highlight'

const kinds = {
  json: ['json', Braces, 'text-amber-300'],
  xml: ['code', FileCode2, 'text-orange-300'], yaml: ['code', FileCode2, 'text-orange-300'], yml: ['code', FileCode2, 'text-orange-300'],
  html: ['html', FileCode2, 'text-orange-300'], htm: ['html', FileCode2, 'text-orange-300'], css: ['code', FileCode2, 'text-sky-300'],
  js: ['code', FileCode2, 'text-amber-300'], php: ['code', FileCode2, 'text-violet-300'], sh: ['code', FileCode2, 'text-emerald-300'],
  sql: ['code', Database, 'text-sky-300'],
  diff: ['diff', FileDiff, 'text-violet-300'], patch: ['diff', FileDiff, 'text-violet-300'],
  log: ['log', ScrollText, 'text-ink-300'], txt: ['text', FileText, 'text-ink-300'], md: ['code', FileText, 'text-ink-300'],
  pdf: ['pdf', FileText, 'text-red-300'],
  csv: ['csv', FileSpreadsheet, 'text-emerald-300'], tsv: ['csv', FileSpreadsheet, 'text-emerald-300'], xlsx: ['xlsx', FileSpreadsheet, 'text-emerald-300'],
  png: ['image', FileImage, 'text-pink-300'], jpg: ['image', FileImage, 'text-pink-300'], jpeg: ['image', FileImage, 'text-pink-300'],
  gif: ['image', FileImage, 'text-pink-300'], webp: ['image', FileImage, 'text-pink-300'], svg: ['image', FileImage, 'text-pink-300'], ico: ['image', FileImage, 'text-pink-300'],
  zip: ['binary', FileArchive, 'text-amber-300'], gz: ['binary', FileArchive, 'text-amber-300'], tar: ['binary', FileArchive, 'text-amber-300'],
  xls: ['binary', FileSpreadsheet, 'text-emerald-300'], docx: ['binary', FileText, 'text-sky-300'],
}

const byType = [
  [/pdf/, 'pdf'], [/spreadsheetml/, 'xlsx'], [/^image\/svg/, 'svg'], [/^image\//, 'png'], [/html/, 'html'], [/json/, 'json'],
  [/csv/, 'csv'], [/xml/, 'xml'], [/zip/, 'zip'], [/^text\//, 'txt'],
]

/** What a file is, by its content type or name: { kind, icon, color }. */
export function fileKind(name, contentType) {
  const ext = contentType ? byType.find(([re]) => re.test(contentType.toLowerCase()))?.[1] : extension(name)
  const [kind, icon, color] = kinds[ext] || [ext || contentType ? 'unknown' : 'text', File, 'text-ink-400']
  return { kind, icon, color }
}

export const baseName = (name) => name.split('/').pop()

const isState = (name) => /_state(_before|_after)?\.(json|diff)$/.test(name)

/** Artifacts in the groups people look for: database changes, outputs of the test, service logs. */
export function groupArtifacts(artifacts, services) {
  const logs = new Set(services.map((s) => `${s.name}.log`))
  const groups = [
    { key: 'db', title: 'Database changes', files: artifacts.filter((a) => isState(a.name)) },
    { key: 'out', title: 'Test outputs', files: artifacts.filter((a) => !isState(a.name) && !logs.has(a.name)) },
    { key: 'logs', title: 'Service logs', files: artifacts.filter((a) => logs.has(a.name)) },
  ]
  for (const g of groups) g.files.sort((a, b) => /\.diff$/.test(b.name) - /\.diff$/.test(a.name) || a.name.localeCompare(b.name))
  return groups.filter((g) => g.files.length)
}
