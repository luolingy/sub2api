import { buildGatewayUrl } from './client'

export interface OfflineImageResult {
  url?: string
  b64_json?: string
  revised_prompt?: string
}

export interface OfflineImageResponse {
  data?: OfflineImageResult[]
  error?: { message?: string }
}

export interface OfflineImageTask {
  id: string
  status: 'queued' | 'running' | 'completed' | 'failed'
  created_at: string
  expires_at: string
  model: string
  prompt: string
  count: number
  error?: string
  images?: string[]
  imagePreviews?: string[]
}

export interface GenerateOfflineImageOptions {
  apiKey: string
  model: string
  prompt: string
  size: string
  quality: string
  count: number
  outputFormat?: string
  background?: string
  moderation?: string
  complexity?: string
  outputCompression?: number | null
  watermark?: boolean
  imageSearch?: boolean
  googleSearch?: boolean
  transparentOutput?: boolean
  references: File[]
  signal?: AbortSignal
}

function buildImageRequest(options: GenerateOfflineImageOptions): { body: BodyInit; contentType?: string } {
  const { model, prompt, size, quality, count, references, outputFormat, background, moderation, complexity, outputCompression, watermark, imageSearch, googleSearch, transparentOutput } = options
  const advanced = {
    ...(outputFormat && outputFormat !== 'png' ? { output_format: outputFormat } : {}),
    ...(background && background !== 'auto' ? { background } : {}),
    ...(moderation && moderation !== 'auto' ? { moderation } : {}),
    ...(complexity && complexity !== 'auto' ? { complexity } : {}),
    ...(outputCompression != null ? { output_compression: outputCompression } : {}),
    ...(watermark ? { watermark: true } : {}),
    ...(imageSearch ? { image_search: true } : {}),
    ...(googleSearch ? { google_search: true } : {}),
    ...(transparentOutput ? { transparent_output: true } : {}),
  }
  if (references.length) {
    const form = new FormData()
    form.set('model', model)
    form.set('prompt', prompt)
    if (size !== 'auto') form.set('size', size)
    if (quality !== 'auto') form.set('quality', quality)
    form.set('n', String(count))
    form.set('response_format', 'b64_json')
    Object.entries(advanced).forEach(([key, value]) => form.set(key, String(value)))
    references.forEach((file) => form.append('image[]', file, file.name))
    return { body: form }
  }
  return {
    contentType: 'application/json',
    body: JSON.stringify({ model, prompt, ...(size !== 'auto' ? { size } : {}), ...(quality !== 'auto' ? { quality } : {}), n: count, response_format: 'b64_json', ...advanced }),
  }
}

async function readError(response: Response): Promise<Error> {
  const payload = await response.json().catch(() => ({}))
  return new Error(payload?.error?.message || `Image request failed (${response.status})`)
}

export async function generateOfflineImages(options: GenerateOfflineImageOptions): Promise<OfflineImageResponse> {
  const payload = buildImageRequest(options)
  const headers = new Headers({ Authorization: `Bearer ${options.apiKey}` })
  if (payload.contentType) headers.set('Content-Type', payload.contentType)
  const endpoint = options.references.length ? '/v1/images/edits' : '/v1/images/generations'
  const response = await fetch(buildGatewayUrl(endpoint), { method: 'POST', headers, body: payload.body, signal: options.signal })
  if (!response.ok) throw await readError(response)
  return response.json()
}

export async function submitOfflineImageTask(options: GenerateOfflineImageOptions): Promise<OfflineImageTask> {
  const payload = buildImageRequest(options)
  const headers = new Headers({ Authorization: `Bearer ${options.apiKey}` })
  if (payload.contentType) headers.set('Content-Type', payload.contentType)
  const response = await fetch(buildGatewayUrl('/_gateway/image-tasks'), { method: 'POST', headers, body: payload.body, signal: options.signal })
  if (!response.ok) throw await readError(response)
  return response.json()
}

export async function listOfflineImageTasks(apiKey: string, signal?: AbortSignal): Promise<OfflineImageTask[]> {
  const response = await fetch(buildGatewayUrl('/_gateway/image-tasks'), { headers: { Authorization: `Bearer ${apiKey}` }, signal, cache: 'no-store' })
  if (!response.ok) throw await readError(response)
  const payload = await response.json() as { data?: OfflineImageTask[] }
  return payload.data || []
}

export async function getOfflineImageTask(apiKey: string, id: string, signal?: AbortSignal): Promise<OfflineImageTask> {
  const response = await fetch(buildGatewayUrl(`/_gateway/image-tasks/${encodeURIComponent(id)}`), { headers: { Authorization: `Bearer ${apiKey}` }, signal, cache: 'no-store' })
  if (!response.ok) throw await readError(response)
  return response.json()
}

export function resolveOfflineImageTaskImage(path: string): string {
  return buildGatewayUrl(path)
}

export async function fetchOfflineImageTaskImage(apiKey: string, path: string): Promise<string> {
  const response = await fetch(buildGatewayUrl(path), {
    headers: { Authorization: `Bearer ${apiKey}` },
    cache: 'no-store',
  })
  if (!response.ok) throw await readError(response)
  return URL.createObjectURL(await response.blob())
}
