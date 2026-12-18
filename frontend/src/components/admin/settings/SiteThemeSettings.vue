<template>
  <div class="card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.site.siteTheme.title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.site.siteTheme.description') }}
      </p>
    </div>
    <div class="space-y-6 p-6">
      <!-- Landscape background -->
      <div>
        <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.settings.site.siteTheme.backgroundImage') }}
        </label>
        <div class="flex flex-wrap items-center gap-2">
          <input
            v-model="draft.backgroundImage"
            type="text"
            class="input flex-1 font-mono text-sm"
            :placeholder="t('admin.settings.site.siteTheme.backgroundImagePlaceholder')"
            @input="preview"
          />
          <label class="btn btn-secondary btn-sm cursor-pointer">
            <input type="file" accept="image/png,image/jpeg,image/webp" class="hidden" @change="onPickFile('backgroundImage', $event)" />
            <Icon name="upload" size="sm" class="mr-1.5" :stroke-width="2" />
            {{ t('admin.settings.site.siteTheme.uploadImage') }}
          </label>
          <button type="button" class="btn btn-secondary btn-sm" @click="clearImage('backgroundImage')">
            {{ t('admin.settings.site.siteTheme.removeImage') }}
          </button>
        </div>
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.site.siteTheme.backgroundImageHint') }}
        </p>
      </div>

      <!-- Portrait background -->
      <div>
        <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.settings.site.siteTheme.portraitImage') }}
        </label>
        <div class="flex flex-wrap items-center gap-2">
          <input
            v-model="draft.portraitImage"
            type="text"
            class="input flex-1 font-mono text-sm"
            :placeholder="t('admin.settings.site.siteTheme.portraitImagePlaceholder')"
            @input="preview"
          />
          <label class="btn btn-secondary btn-sm cursor-pointer">
            <input type="file" accept="image/png,image/jpeg,image/webp" class="hidden" @change="onPickFile('portraitImage', $event)" />
            <Icon name="upload" size="sm" class="mr-1.5" :stroke-width="2" />
            {{ t('admin.settings.site.siteTheme.uploadImage') }}
          </label>
          <button type="button" class="btn btn-secondary btn-sm" @click="clearImage('portraitImage')">
            {{ t('admin.settings.site.siteTheme.removeImage') }}
          </button>
        </div>
        <p class="mt-1.5 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.site.siteTheme.portraitImageHint') }}
        </p>
      </div>

      <!-- Focus point -->
      <div>
        <div class="mb-2 text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.settings.site.siteTheme.backgroundPosition') }}
        </div>
        <div class="flex flex-wrap items-center gap-3">
          <div class="grid grid-cols-3 gap-1 rounded-lg border border-gray-200 p-1 dark:border-dark-600" role="group">
            <button
              v-for="pos in positions"
              :key="pos"
              type="button"
              class="flex h-9 w-9 items-center justify-center rounded-md border transition-colors"
              :class="draft.backgroundPosition === pos ? 'border-primary-500 bg-primary-50 dark:bg-primary-900/30' : 'border-transparent hover:bg-gray-100 dark:hover:bg-dark-700'"
              :aria-label="positionLabel(pos)"
              :aria-pressed="draft.backgroundPosition === pos"
              :disabled="!hasBackground"
              @click="setPosition(pos)"
            >
              <span class="h-2 w-2 rounded-full" :class="draft.backgroundPosition === pos ? 'bg-primary-500' : 'bg-gray-400 dark:bg-dark-500'" />
            </button>
          </div>
          <p class="max-w-xs text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.site.siteTheme.backgroundPositionHint') }}
          </p>
        </div>
      </div>

      <!-- Glass cards -->
      <div class="flex items-center justify-between border-t border-gray-100 pt-4 dark:border-dark-700">
        <div>
          <label class="font-medium text-gray-900 dark:text-white">
            {{ t('admin.settings.site.siteTheme.glassCards') }}
          </label>
          <p class="text-sm text-gray-500 dark:text-gray-400">
            {{ t('admin.settings.site.siteTheme.glassCardsHint') }}
          </p>
        </div>
        <Toggle :model-value="draft.glassCards" @update:model-value="setGlassCards" />
      </div>

      <!-- Card opacity -->
      <div class="space-y-2">
        <div class="flex items-center justify-between">
          <label for="site-theme-card-opacity" class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.settings.site.siteTheme.cardOpacity') }}
          </label>
          <span class="text-sm tabular-nums text-gray-500 dark:text-gray-400">{{ draft.cardOpacity }}%</span>
        </div>
        <input
          id="site-theme-card-opacity"
          v-model.number="draft.cardOpacity"
          type="range"
          min="0"
          max="100"
          step="1"
          class="w-full accent-primary-600"
          :disabled="!hasBackground || !draft.glassCards"
          @input="preview"
        />
        <p class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.site.siteTheme.cardOpacityHint') }}
        </p>
      </div>

      <!-- Actions -->
      <div class="flex flex-wrap items-center gap-2 border-t border-gray-100 pt-4 dark:border-dark-700">
        <button type="button" class="btn btn-primary btn-sm" @click="apply">
          {{ t('admin.settings.site.siteTheme.apply') }}
        </button>
        <button type="button" class="btn btn-secondary btn-sm" @click="resetDefault">
          {{ t('admin.settings.site.siteTheme.reset') }}
        </button>
        <span class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.settings.site.siteTheme.browserScopedHint') }}
        </span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Toggle from '@/components/common/Toggle.vue'
import {
  DEFAULT_SITE_THEME,
  SITE_THEME_BACKGROUND_POSITIONS,
  applySiteTheme,
  clearStoredSiteTheme,
  normalizeBackgroundPosition,
  normalizeCardOpacity,
  readStoredSiteTheme,
  sanitizeBackgroundImage,
  writeStoredSiteTheme,
  type SiteTheme,
  type SiteThemeBackgroundPosition
} from '@/utils/siteTheme'

const { t } = useI18n()

const positions = SITE_THEME_BACKGROUND_POSITIONS

const draft = reactive<SiteTheme>(readStoredSiteTheme())

const hasBackground = computed(() => Boolean(draft.backgroundImage || draft.portraitImage))

function normalizeDraft(): SiteTheme {
  return {
    backgroundImage: sanitizeBackgroundImage(draft.backgroundImage),
    portraitImage: sanitizeBackgroundImage(draft.portraitImage),
    backgroundPosition: normalizeBackgroundPosition(draft.backgroundPosition),
    glassCards: draft.glassCards,
    cardOpacity: normalizeCardOpacity(draft.cardOpacity)
  }
}

function preview(): void {
  applySiteTheme(normalizeDraft())
}

function setPosition(pos: SiteThemeBackgroundPosition): void {
  draft.backgroundPosition = pos
  preview()
}

function setGlassCards(value: boolean): void {
  draft.glassCards = value
  preview()
}

function clearImage(field: 'backgroundImage' | 'portraitImage'): void {
  draft[field] = ''
  preview()
}

function positionLabel(pos: string): string {
  return t(`admin.settings.site.siteTheme.positions.${pos.replace(/ /g, '_')}`)
}

function onPickFile(field: 'backgroundImage' | 'portraitImage', event: Event): void {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !file.type.startsWith('image/')) return
  const reader = new FileReader()
  reader.onload = () => {
    draft[field] = sanitizeBackgroundImage(String(reader.result ?? ''))
    preview()
  }
  reader.readAsDataURL(file)
}

function apply(): void {
  const theme = normalizeDraft()
  writeStoredSiteTheme(theme)
  applySiteTheme(theme)
}

function resetDefault(): void {
  clearStoredSiteTheme()
  Object.assign(draft, DEFAULT_SITE_THEME)
  applySiteTheme(DEFAULT_SITE_THEME)
}
</script>
