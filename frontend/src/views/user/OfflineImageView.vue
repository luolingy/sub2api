<template>
  <AppLayout>
  <div class="offline-image-page space-y-6">
    <header class="relative overflow-hidden rounded-2xl border border-gray-200 bg-white p-6 shadow-sm dark:border-dark-700 dark:bg-dark-800 sm:p-8">
      <div class="absolute -right-10 -top-16 h-56 w-56 rounded-full bg-fuchsia-300/20 blur-3xl dark:bg-fuchsia-500/10" />
      <div class="relative max-w-3xl">
        <p class="mb-3 flex items-center gap-2 text-sm font-medium text-fuchsia-700 dark:text-fuchsia-300"><Icon name="sparkles" size="sm" />{{ t('offlineImage.eyebrow') }}</p>
        <h1 class="text-3xl font-semibold tracking-tight text-gray-950 dark:text-white sm:text-4xl">{{ t('offlineImage.intro') }}</h1>
        <p class="mt-3 max-w-2xl text-sm leading-6 text-gray-600 dark:text-gray-300">{{ t('offlineImage.subtitle') }}</p>
      </div>
    </header>

    <div class="grid items-start gap-6 xl:grid-cols-[minmax(340px,0.82fr)_minmax(0,1.18fr)]">
      <section class="rounded-2xl border border-gray-200 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-800 sm:p-6">
        <div class="mb-5 flex items-center justify-between">
          <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('offlineImage.prompt') }}</h2>
          <span class="text-xs text-gray-500 dark:text-gray-400">{{ prompt.length }} / 4000</span>
        </div>
        <textarea
          ref="promptInput"
          v-model="prompt"
          maxlength="4000"
          rows="7"
          class="w-full resize-y rounded-xl border border-gray-200 bg-gray-50 px-4 py-3 text-sm leading-6 text-gray-900 outline-none transition focus:border-fuchsia-400 focus:ring-2 focus:ring-fuchsia-400/20 dark:border-dark-600 dark:bg-dark-900 dark:text-white"
          :placeholder="t('offlineImage.promptPlaceholder')"
          @keydown="handlePromptKeydown"
        />
        <div v-if="showMentionMenu && mentionMatches.length" class="mt-2 max-h-40 overflow-auto rounded-xl border border-gray-200 bg-white p-1 shadow-lg dark:border-dark-600 dark:bg-dark-800">
          <button v-for="(image, index) in mentionMatches" :key="image.id" type="button" class="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700" @click="insertMention(image)">
            <img :src="image.preview" class="h-8 w-8 rounded object-cover" :alt="image.file.name" />
            <span class="truncate">@{{ image.file.name }}</span>
            <span class="ml-auto text-xs text-gray-400">{{ index + 1 }}</span>
          </button>
        </div>

        <div class="mt-5">
          <div class="mb-2 flex items-center justify-between">
            <h3 class="text-sm font-semibold text-gray-800 dark:text-gray-100">{{ t('offlineImage.references') }} <span class="font-normal text-gray-400">{{ references.length }}/8</span></h3>
            <label class="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-gray-200 px-3 py-2 text-xs font-medium text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-200 dark:hover:bg-dark-700">
              <Icon name="upload" size="xs" />{{ t('offlineImage.upload') }}
              <input class="sr-only" type="file" accept="image/png,image/jpeg,image/webp" multiple :disabled="references.length >= 8" @change="addReferenceFiles" />
            </label>
          </div>
          <p class="mb-3 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('offlineImage.uploadHint') }}</p>
          <div v-if="references.length" class="grid grid-cols-4 gap-2">
            <div v-for="(image, index) in references" :key="image.id" class="group relative aspect-square overflow-hidden rounded-xl border border-gray-200 dark:border-dark-600">
              <img :src="image.preview" class="h-full w-full object-cover" :alt="image.file.name" />
              <span class="absolute bottom-1 left-1 max-w-[80%] truncate rounded bg-black/60 px-1.5 py-0.5 text-[10px] text-white">@{{ image.file.name }}</span>
              <button type="button" class="absolute right-1 top-1 rounded-full bg-black/65 p-1 text-white opacity-100 transition sm:opacity-0 sm:group-hover:opacity-100" :aria-label="t('offlineImage.remove')" @click="removeReference(index)"><Icon name="x" size="xs" /></button>
            </div>
          </div>
        </div>

        <div class="my-6 border-t border-gray-100 dark:border-dark-700" />
        <div class="space-y-4">
          <div>
            <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('offlineImage.selectKey') }}</label>
            <select v-model.number="selectedKeyId" class="input" :disabled="loadingKeys">
              <option :value="0">{{ loadingKeys ? '…' : t('offlineImage.selectKey') }}</option>
              <option v-for="key in apiKeys" :key="key.id" :value="key.id">{{ key.name }} · {{ key.group?.name || 'API' }}</option>
            </select>
          </div>
          <div>
            <label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('offlineImage.model') }}</label>
            <div class="flex gap-2">
              <input v-model="model" list="offline-image-models" class="input min-w-0 flex-1" :placeholder="t('offlineImage.selectModel')" @focus="loadModels" />
              <button type="button" class="btn btn-secondary shrink-0" :disabled="loadingModels || !selectedKey" :title="t('offlineImage.loadModels')" @click="loadModels"><Icon name="refresh" size="sm" /></button>
            </div>
            <datalist id="offline-image-models"><option v-for="item in models" :key="item" :value="item" /></datalist>
          </div>
          <label class="flex cursor-pointer items-start gap-3 rounded-xl border border-gray-200 p-3 dark:border-dark-600">
            <input v-model="serverTaskEnabled" type="checkbox" class="mt-1 h-4 w-4 rounded border-gray-300 text-fuchsia-600 focus:ring-fuchsia-500" />
            <span><span class="block text-sm font-medium text-gray-800 dark:text-gray-100">{{ t('offlineImage.serverTask') }}</span><span class="mt-1 block text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('offlineImage.serverTaskHint') }}</span></span>
          </label>
          <div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
            <div><label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('offlineImage.ratio') }}</label><select v-model="size" class="input"><option value="auto">{{ t('offlineImage.aspectAuto') }}</option><option value="1024x1024">1:1</option><option value="1536x1024">3:2</option><option value="1024x1536">2:3</option><option value="1792x1024">16:9</option><option value="1024x1792">9:16</option></select></div>
            <div><label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('offlineImage.quality') }}</label><select v-model="quality" class="input"><option value="auto">{{ t('offlineImage.qualityAuto') }}</option><option value="low">Low</option><option value="medium">Medium</option><option value="high">High</option></select></div>
            <div><label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('offlineImage.count') }}</label><input v-model.number="count" type="number" min="1" max="10" step="1" class="input" /></div>
          </div>
          <details class="rounded-xl border border-gray-200 dark:border-dark-600">
            <summary class="cursor-pointer px-3 py-2.5 text-sm font-medium text-gray-800 dark:text-gray-100">{{ t('offlineImage.advanced') }}</summary>
            <div class="grid gap-3 border-t border-gray-100 p-3 dark:border-dark-700 sm:grid-cols-2">
              <div><label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('offlineImage.outputFormat') }}</label><select v-model="outputFormat" class="input"><option value="png">PNG</option><option value="jpeg">JPEG</option><option value="webp">WebP</option><option value="svg">SVG</option><option value="gif">GIF</option></select></div>
              <div><label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('offlineImage.background') }}</label><select v-model="background" class="input"><option value="auto">{{ t('offlineImage.backgroundAuto') }}</option><option value="transparent">{{ t('offlineImage.backgroundTransparent') }}</option><option value="opaque">{{ t('offlineImage.backgroundOpaque') }}</option></select></div>
              <div><label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('offlineImage.moderation') }}</label><select v-model="moderation" class="input"><option value="auto">{{ t('offlineImage.moderationAuto') }}</option><option value="low">{{ t('offlineImage.moderationLow') }}</option></select></div>
              <div><label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('offlineImage.complexity') }}</label><select v-model="complexity" class="input"><option value="auto">{{ t('offlineImage.complexityAuto') }}</option><option value="low">Low</option><option value="medium">Medium</option><option value="high">High</option></select></div>
              <div class="sm:col-span-2"><label class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('offlineImage.compression') }} <span class="font-normal text-gray-400">0–100</span></label><input v-model.number="outputCompression" type="number" min="0" max="100" step="1" class="input" :disabled="!['jpeg', 'webp'].includes(outputFormat)" /></div>
              <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-200"><input v-model="watermark" type="checkbox" class="h-4 w-4 rounded border-gray-300 text-fuchsia-600" />{{ t('offlineImage.watermark') }}</label>
              <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-200"><input v-model="imageSearch" type="checkbox" class="h-4 w-4 rounded border-gray-300 text-fuchsia-600" />{{ t('offlineImage.imageSearch') }}</label>
              <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-200"><input v-model="googleSearch" type="checkbox" class="h-4 w-4 rounded border-gray-300 text-fuchsia-600" />{{ t('offlineImage.googleSearch') }}</label>
              <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-200"><input v-model="transparentOutput" type="checkbox" class="h-4 w-4 rounded border-gray-300 text-fuchsia-600" />{{ t('offlineImage.transparentOutput') }}</label>
            </div>
          </details>
          <p v-if="error" role="alert" class="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700 dark:bg-red-950/30 dark:text-red-300">{{ error }}</p>
          <p v-else-if="notice" role="status" class="rounded-lg bg-emerald-50 px-3 py-2 text-sm text-emerald-800 dark:bg-emerald-950/30 dark:text-emerald-200">{{ notice }}</p>
          <button type="button" class="flex w-full items-center justify-center gap-2 rounded-xl bg-gray-950 px-4 py-3 text-sm font-semibold text-white transition hover:bg-gray-800 focus:outline-none focus-visible:ring-2 focus-visible:ring-fuchsia-400 focus-visible:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-50 dark:bg-fuchsia-300 dark:text-gray-950 dark:hover:bg-fuchsia-200" :disabled="generating" @click="generate">
            <Icon name="sparkles" size="sm" />{{ generating ? t('offlineImage.generating') : t('offlineImage.generate') }}
          </button>
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('offlineImage.localNotice') }}</p>
        </div>
      </section>

      <section class="min-h-[540px] rounded-2xl border border-gray-200 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-800 sm:p-6">
        <div class="mb-5 flex items-center justify-between"><h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('offlineImage.results') }}</h2><span v-if="results.length" class="text-xs text-gray-500 dark:text-gray-400">{{ results.length }}</span></div>
        <div v-if="!results.length && !generating && !serverTasks.length" class="flex min-h-[440px] flex-col items-center justify-center text-center">
          <div class="mb-4 flex h-16 w-16 items-center justify-center rounded-2xl bg-fuchsia-50 text-fuchsia-700 dark:bg-fuchsia-400/10 dark:text-fuchsia-300"><Icon name="sparkles" size="lg" /></div>
          <p class="font-medium text-gray-800 dark:text-gray-100">{{ t('offlineImage.empty') }}</p><p class="mt-1 max-w-xs text-sm text-gray-500 dark:text-gray-400">{{ t('offlineImage.emptyHint') }}</p>
        </div>
        <div v-else class="space-y-4">
          <div v-if="serverTasks.length" class="space-y-3">
            <div v-for="task in serverTasks" :key="task.id" class="rounded-xl border border-gray-200 p-3 dark:border-dark-600">
              <div class="flex items-start justify-between gap-3"><div class="min-w-0"><p class="truncate text-sm font-medium text-gray-800 dark:text-gray-100">{{ task.prompt }}</p><p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ task.model }} · {{ task.count }} · {{ t(task.status === 'failed' ? 'offlineImage.taskFailed' : task.status === 'completed' ? 'offlineImage.generated' : task.status === 'running' ? 'offlineImage.taskRunning' : 'offlineImage.taskQueued') }}</p></div><span class="shrink-0 text-xs text-gray-500">{{ t('offlineImage.expiresAt') }} {{ formatExpiry(task.expires_at) }}</span></div>
              <p v-if="task.error" class="mt-2 text-sm text-red-600 dark:text-red-300">{{ task.error }}</p>
              <div v-if="task.images?.length" class="mt-3 grid grid-cols-2 gap-3">
                <div v-for="(url, index) in task.images" :key="url" class="relative aspect-square overflow-hidden rounded-lg bg-gray-100 dark:bg-dark-900"><img :src="task.imagePreviews?.[index] || ''" class="h-full w-full object-contain" :alt="task.prompt" /><a v-if="task.imagePreviews?.[index]" :href="task.imagePreviews[index]" :download="`image-task-${task.id}-${index + 1}.png`" class="absolute bottom-2 right-2 rounded-lg bg-white/95 px-3 py-2 text-xs font-semibold text-gray-800 shadow">{{ t('offlineImage.download') }}</a></div>
              </div>
            </div>
          </div>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div v-for="image in results" :key="image.id" class="group overflow-hidden rounded-xl border border-gray-200 bg-gray-50 dark:border-dark-600 dark:bg-dark-900">
            <div class="relative aspect-square"><img :src="image.src" class="h-full w-full object-contain" :alt="image.prompt" /><a :href="image.src" :download="image.filename" class="absolute bottom-3 right-3 inline-flex items-center gap-1.5 rounded-lg bg-white/95 px-3 py-2 text-xs font-semibold text-gray-800 opacity-100 shadow-sm transition sm:opacity-0 sm:group-hover:opacity-100"><Icon name="download" size="xs" />{{ t('offlineImage.download') }}</a></div>
            <p class="line-clamp-2 px-3 py-2 text-xs leading-5 text-gray-600 dark:text-gray-300">{{ image.prompt }}</p>
          </div>
          <div v-for="n in (generating ? count : 0)" :key="`pending-${n}`" class="flex aspect-square animate-pulse items-center justify-center rounded-xl bg-gray-100 dark:bg-dark-900"><Icon name="sparkles" size="lg" class="text-gray-400" /></div>
          </div>
        </div>
      </section>
    </div>
  </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { keysAPI } from '@/api'
import type { ApiKey } from '@/types'
import { fetchOfflineImageTaskImage, generateOfflineImages, listOfflineImageTasks, submitOfflineImageTask, type OfflineImageTask } from '@/api/offlineImage'
import { buildGatewayUrl } from '@/api/client'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'

const { t } = useI18n()
const prompt = ref('')
const promptInput = ref<HTMLTextAreaElement | null>(null)
const apiKeys = ref<ApiKey[]>([])
const selectedKeyId = ref(0)
const model = ref('gpt-image-1')
const models = ref<string[]>([])
const loadingKeys = ref(false)
const loadingModels = ref(false)
const generating = ref(false)
const error = ref('')
const notice = ref('')
const size = ref('auto')
const quality = ref('auto')
const count = ref(1)
const outputFormat = ref('png')
const background = ref('auto')
const moderation = ref('auto')
const complexity = ref('auto')
const outputCompression = ref<number | null>(null)
const watermark = ref(false)
const imageSearch = ref(false)
const googleSearch = ref(false)
const transparentOutput = ref(false)
const serverTaskEnabled = ref(false)
const serverTasks = ref<OfflineImageTask[]>([])
const showMentionMenu = ref(false)
const references = ref<Array<{ id: string; file: File; preview: string }>>([])
const results = ref<Array<{ id: string; src: string; filename: string; prompt: string }>>([])
let requestController: AbortController | null = null
let referenceSequence = 0
const taskImagePreviews = new Map<string, string>()
let loadingTaskList = false

const selectedKey = computed(() => apiKeys.value.find((key) => key.id === selectedKeyId.value))
const mentionMatches = computed(() => {
  const beforeCursor = prompt.value.slice(0, promptInput.value?.selectionStart ?? prompt.value.length)
  const match = beforeCursor.match(/@([^\s@]*)$/)
  const filter = match?.[1]?.toLowerCase() || ''
  return references.value.filter((item) => item.file.name.toLowerCase().includes(filter))
})

onMounted(async () => {
  loadingKeys.value = true
  try {
    const response = await keysAPI.list(1, 100, { status: 'active', sort_by: 'created_at', sort_order: 'desc' })
    apiKeys.value = response.items || []
    if (apiKeys.value.length) selectedKeyId.value = apiKeys.value[0]!.id
    if (apiKeys.value.length) void loadServerTasks()
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
  } finally {
    loadingKeys.value = false
  }
})

watch(selectedKeyId, () => { models.value = [] })
watch(selectedKeyId, () => { void loadServerTasks() })
let taskPollTimer: ReturnType<typeof setInterval> | undefined
watch(serverTaskEnabled, (enabled) => {
  if (enabled) {
    void loadServerTasks()
    taskPollTimer = setInterval(() => { void loadServerTasks() }, 4000)
  } else if (taskPollTimer) {
    clearInterval(taskPollTimer)
    taskPollTimer = undefined
  }
})
onBeforeUnmount(() => {
  requestController?.abort()
  if (taskPollTimer) clearInterval(taskPollTimer)
  requestController?.abort()
  references.value.forEach((item) => URL.revokeObjectURL(item.preview))
  results.value.forEach((item) => { if (item.src.startsWith('blob:')) URL.revokeObjectURL(item.src) })
  taskImagePreviews.forEach((url) => URL.revokeObjectURL(url))
  taskImagePreviews.clear()
})

function formatExpiry(value: string) {
  return new Date(value).toLocaleString()
}

async function loadServerTasks() {
  const key = selectedKey.value
  if (!key) { serverTasks.value = []; return }
  if (loadingTaskList) return
  loadingTaskList = true
  try {
    const tasks = await listOfflineImageTasks(key.key)
    for (const task of tasks) {
      if (task.status !== 'completed' || !task.images?.length) continue
      const urls: string[] = []
      for (let i = 0; i < task.images.length; i++) {
        const cacheKey = `${task.id}:${i}`
        let preview = taskImagePreviews.get(cacheKey)
        if (!preview) {
          try {
            preview = await fetchOfflineImageTaskImage(key.key, task.images[i]!)
            taskImagePreviews.set(cacheKey, preview)
          } catch { continue }
        }
        urls.push(preview)
      }
      task.imagePreviews = urls
    }
    serverTasks.value = tasks.sort((a, b) => b.created_at.localeCompare(a.created_at))
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err)
    if (serverTaskEnabled.value && /404|not found/i.test(message)) error.value = t('offlineImage.taskUnavailable')
  } finally {
    loadingTaskList = false
  }
}

async function loadModels() {
  if (!selectedKey.value || loadingModels.value) return
  loadingModels.value = true
  try {
    const response = await fetch(buildGatewayUrl('/v1/models'), { headers: { Authorization: `Bearer ${selectedKey.value.key}` } })
    if (!response.ok) throw new Error(`Model list request failed (${response.status})`)
    const payload = await response.json()
    models.value = [...new Set<string>((payload.data || []).map((item: { id?: string }) => String(item.id || '')).filter(Boolean))]
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
  } finally {
    loadingModels.value = false
  }
}

function addReferenceFiles(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  for (const file of files) {
    if (references.value.length >= 8) break
    if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) { error.value = t('offlineImage.imageOnly'); continue }
    if (file.size > 10 * 1024 * 1024) { error.value = t('offlineImage.imageTooLarge'); continue }
    references.value.push({ id: `${Date.now()}-${referenceSequence++}`, file, preview: URL.createObjectURL(file) })
    error.value = ''
  }
}

function removeReference(index: number) {
  const [removed] = references.value.splice(index, 1)
  if (removed) URL.revokeObjectURL(removed.preview)
}

function insertMention(image: { file: File }) {
  const textarea = promptInput.value
  if (!textarea) return
  const cursor = textarea.selectionStart
  const before = prompt.value.slice(0, cursor)
  const match = before.match(/@([^\s@]*)$/)
  const start = match ? cursor - match[0].length : cursor
  const insert = `@${image.file.name} `
  prompt.value = prompt.value.slice(0, start) + insert + prompt.value.slice(cursor)
  showMentionMenu.value = false
  requestAnimationFrame(() => { textarea.focus(); textarea.setSelectionRange(start + insert.length, start + insert.length) })
}

function handlePromptKeydown(event: KeyboardEvent) {
  if (event.key === '@' || event.key === ' ') {
    setTimeout(() => {
      const textarea = promptInput.value
      if (!textarea) return
      const cursor = textarea.selectionStart
      showMentionMenu.value = /@[^\s@]*$/.test(prompt.value.slice(0, cursor)) && references.value.length > 0
    })
  }
  if (event.key === 'Escape') showMentionMenu.value = false
  if (event.key === 'Enter' && showMentionMenu.value && mentionMatches.value[0]) { event.preventDefault(); insertMention(mentionMatches.value[0]) }
}

async function generate() {
  error.value = ''
  notice.value = ''
  if (!selectedKey.value) { error.value = t('offlineImage.keyRequired'); return }
  if (!model.value.trim()) { error.value = t('offlineImage.modelRequired'); return }
  if (!prompt.value.trim()) { error.value = t('offlineImage.promptRequired'); return }
  count.value = Math.max(1, Math.min(10, Math.floor(Number(count.value) || 1)))
  if (outputFormat.value === 'jpeg' && (background.value === 'transparent' || transparentOutput.value)) {
    error.value = t('offlineImage.jpegTransparencyConflict')
    return
  }
  if (generating.value) return
  generating.value = true
  requestController = new AbortController()
  try {
    const options = {
      apiKey: selectedKey.value.key,
      model: model.value.trim(),
      prompt: prompt.value.trim(),
      size: size.value,
      quality: quality.value,
      count: count.value,
      outputFormat: outputFormat.value,
      background: background.value,
      moderation: moderation.value,
      complexity: complexity.value,
      outputCompression: ['jpeg', 'webp'].includes(outputFormat.value) ? outputCompression.value : null,
      watermark: watermark.value,
      imageSearch: imageSearch.value,
      googleSearch: googleSearch.value,
      transparentOutput: transparentOutput.value,
      references: references.value.map((item) => item.file),
      signal: requestController.signal,
    }
    if (serverTaskEnabled.value) {
      const task = await submitOfflineImageTask(options)
      serverTasks.value = [task, ...serverTasks.value.filter((item) => item.id !== task.id)]
      notice.value = t('offlineImage.taskQueued')
    } else {
      const response = await generateOfflineImages(options)
      const newResults = (response.data || []).map((item, index) => {
        const src = item.url || (item.b64_json ? `data:image/png;base64,${item.b64_json}` : '')
        return src ? { id: `${Date.now()}-${index}`, src, filename: `generated-${Date.now()}-${index + 1}.png`, prompt: item.revised_prompt || prompt.value.trim() } : null
      }).filter((item): item is NonNullable<typeof item> => Boolean(item))
      results.value = [...newResults, ...results.value]
    }
  } catch (err) {
    if (!(err instanceof DOMException && err.name === 'AbortError')) error.value = err instanceof Error ? err.message : String(err)
  } finally {
    generating.value = false
    requestController = null
  }
}
</script>

<style scoped>
.offline-image-page :deep(.input) { min-height: 2.65rem; width: 100%; border-radius: 0.65rem; border: 1px solid rgb(229 231 235); background: rgb(249 250 251); padding: 0.55rem 0.75rem; color: rgb(17 24 39); font-size: 0.875rem; outline: none; }
.offline-image-page :deep(.input:focus) { border-color: rgb(217 70 239); box-shadow: 0 0 0 2px rgb(217 70 239 / 15%); }
:global(.dark) .offline-image-page :deep(.input) { border-color: rgb(75 85 99); background: rgb(17 24 39); color: white; }
@media (prefers-reduced-motion: reduce) { .offline-image-page *, .offline-image-page *::before, .offline-image-page *::after { animation-duration: 0.01ms !important; transition-duration: 0.01ms !important; } }
</style>
