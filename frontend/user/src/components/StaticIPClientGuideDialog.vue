<template>
  <dialog
    ref="dialogRef"
    closedby="any"
    aria-labelledby="static-ip-client-guide-title"
    data-testid="static-ip-client-guide-dialog"
    class="static-ip-guide-dialog m-auto w-[calc(100vw-2rem)] max-w-2xl rounded-2xl border bg-card p-5 sm:p-6 text-foreground shadow-2xl max-h-[90vh] overflow-y-auto"
    @close="handleDialogClose"
    @pointerdown="handlePointerDown"
    @pointerup="handlePointerUp"
  >
    <div v-if="targetInstance && snippets" class="space-y-4">
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <h1 id="static-ip-client-guide-title" class="text-lg font-bold text-foreground">
            {{ t('staticIp.clientGuide.title') }}
          </h1>
          <p class="mt-1 text-xs text-muted-foreground">
            {{ t('staticIp.clientGuide.subtitle') }}
          </p>
        </div>

        <div class="flex items-center gap-1.5 shrink-0">
          <Button
            v-if="snippets.hasPassword"
            type="button"
            variant="outline"
            size="sm"
            class="h-8 px-2.5 text-xs"
            data-testid="static-ip-guide-toggle-password"
            @click="showPassword = !showPassword"
          >
            <EyeOff v-if="showPassword" class="h-3.5 w-3.5" aria-hidden="true" />
            <Eye v-else class="h-3.5 w-3.5" aria-hidden="true" />
            <span>{{ showPassword ? t('staticIp.actions.hidePassword') : t('staticIp.actions.showPassword') }}</span>
          </Button>

          <Button
            type="button"
            variant="ghost"
            size="icon"
            class="h-8 w-8 shrink-0"
            :aria-label="t('staticIp.clientGuide.close')"
            data-testid="static-ip-guide-close-icon"
            @click="close"
          >
            <X class="h-4 w-4" aria-hidden="true" />
          </Button>
        </div>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border bg-secondary/40 px-3.5 py-2.5 text-xs">
        <div class="flex flex-wrap items-center gap-2 min-w-0">
          <span class="font-mono font-semibold text-foreground break-all">
            {{ targetInstance.exit_ip || targetInstance.host || targetInstance.external_instance_id }}
          </span>
          <Badge variant="neutral" size="xs" class="font-mono uppercase">
            {{ snippets.protocolLabel }}
          </Badge>
          <Badge
            v-if="targetInstance.isp_name"
            variant="neutral"
            size="xs"
            data-testid="static-ip-guide-isp"
          >
            {{ targetInstance.isp_name }}
          </Badge>
          <Badge
            v-for="entry in guidePorts"
            :key="entry.protocol"
            variant="info"
            size="xs"
            class="font-mono tabular-nums"
          >
            {{ entry.label }}:{{ entry.port }}
          </Badge>
          <span class="text-muted-foreground">
            {{ targetRegion }}
          </span>
        </div>
        <span v-if="targetInstance.user_note" class="truncate text-muted-foreground max-w-52">
          {{ targetInstance.user_note }}
        </span>
      </div>

      <Alert v-if="copyError" variant="destructive" role="alert">
        <AlertDescription>{{ copyError }}</AlertDescription>
      </Alert>

      <div
        class="grid grid-cols-2 gap-1.5 rounded-xl border bg-secondary/45 p-1 sm:grid-cols-4"
        role="tablist"
        :aria-label="t('staticIp.clientGuide.title')"
        @keydown="handleTabKeydown"
      >
        <button
          v-for="(tab, index) in GUIDE_TABS"
          :key="tab.id"
          type="button"
          role="tab"
          :autofocus="index === 0 ? true : undefined"
          :aria-selected="activeCategory === tab.id"
          :tabindex="activeCategory === tab.id ? 0 : -1"
          :data-testid="`static-ip-guide-tab-${tab.id}`"
          class="rounded-lg px-2.5 py-2 text-xs font-medium transition-colors cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          :class="activeCategory === tab.id
            ? 'bg-primary text-primary-foreground shadow-xs font-semibold'
            : 'text-muted-foreground hover:text-foreground'"
          @click="activeCategory = tab.id"
        >
          {{ t(tab.labelKey) }}
        </button>
      </div>

      <div v-if="activeCategory === 'fingerprint'" role="tabpanel" class="space-y-3">
        <p class="text-xs text-muted-foreground">
          {{ t('staticIp.clientGuide.fingerprint.desc') }}
        </p>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ t('staticIp.clientGuide.fingerprint.quickPasteTitle') }}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'fingerprint-colon' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-fingerprint-colon"
              @click="handleCopySnippet('fingerprint-colon', snippets.fingerprint.colonLine.value, t('staticIp.clientGuide.fingerprint.quickPasteTitle'))"
            >
              <Check v-if="copiedSnippetKey === 'fingerprint-colon'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'fingerprint-colon' ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
            </Button>
          </div>
          <code class="block break-all rounded-lg border bg-background px-3 py-2 font-mono text-xs text-foreground select-all">
            {{ renderSnippet(snippets.fingerprint.colonLine) }}
          </code>
        </div>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ t('staticIp.clientGuide.fingerprint.fieldsTitle') }}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'fingerprint-fields' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-fingerprint-fields"
              @click="handleCopySnippet('fingerprint-fields', snippets.fingerprint.fieldsBlock.value, t('staticIp.clientGuide.fingerprint.fieldsTitle'))"
            >
              <Check v-if="copiedSnippetKey === 'fingerprint-fields'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'fingerprint-fields' ? t('staticIp.actions.copied') : t('staticIp.clientGuide.fingerprint.copyFields') }}</span>
            </Button>
          </div>
          <pre class="overflow-x-auto rounded-lg border bg-background p-3 font-mono text-xs text-foreground select-all"><code>{{ renderSnippet(snippets.fingerprint.fieldsBlock) }}</code></pre>
        </div>
      </div>

      <div v-else-if="activeCategory === 'extension'" role="tabpanel" class="space-y-3">
        <p class="text-xs text-muted-foreground">
          {{ t('staticIp.clientGuide.extension.desc') }}
        </p>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ t('staticIp.clientGuide.extension.fieldsTitle') }}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'extension-fields' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-extension-fields"
              @click="handleCopySnippet('extension-fields', snippets.extension.fieldsBlock.value, t('staticIp.clientGuide.extension.fieldsTitle'))"
            >
              <Check v-if="copiedSnippetKey === 'extension-fields'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'extension-fields' ? t('staticIp.actions.copied') : t('staticIp.clientGuide.extension.copyFields') }}</span>
            </Button>
          </div>
          <pre class="overflow-x-auto rounded-lg border bg-background p-3 font-mono text-xs text-foreground select-all"><code>{{ renderSnippet(snippets.extension.fieldsBlock) }}</code></pre>
        </div>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ t('staticIp.clientGuide.extension.httpUrlTitle') }}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'extension-http' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-extension-http"
              @click="handleCopySnippet('extension-http', snippets.extension.httpUrl.value, t('staticIp.clientGuide.extension.httpUrlTitle'))"
            >
              <Check v-if="copiedSnippetKey === 'extension-http'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'extension-http' ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
            </Button>
          </div>
          <code class="block break-all rounded-lg border bg-background px-3 py-2 font-mono text-xs text-foreground select-all">
            {{ renderSnippet(snippets.extension.httpUrl) }}
          </code>
        </div>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ t('staticIp.clientGuide.extension.socks5UrlTitle') }}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'extension-socks5' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-extension-socks5"
              @click="handleCopySnippet('extension-socks5', snippets.extension.socks5Url.value, t('staticIp.clientGuide.extension.socks5UrlTitle'))"
            >
              <Check v-if="copiedSnippetKey === 'extension-socks5'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'extension-socks5' ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
            </Button>
          </div>
          <code class="block break-all rounded-lg border bg-background px-3 py-2 font-mono text-xs text-foreground select-all">
            {{ renderSnippet(snippets.extension.socks5Url) }}
          </code>
        </div>
      </div>

      <div v-else-if="activeCategory === 'client'" role="tabpanel" class="space-y-3">
        <p class="text-xs text-muted-foreground">
          {{ t('staticIp.clientGuide.client.desc') }}
        </p>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ t('staticIp.clientGuide.client.shadowrocketTitle') }}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'client-shadowrocket' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-client-shadowrocket"
              @click="handleCopySnippet('client-shadowrocket', snippets.client.shadowrocketUri.value, t('staticIp.clientGuide.client.shadowrocketTitle'))"
            >
              <Check v-if="copiedSnippetKey === 'client-shadowrocket'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'client-shadowrocket' ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
            </Button>
          </div>
          <code class="block break-all rounded-lg border bg-background px-3 py-2 font-mono text-xs text-foreground select-all">
            {{ renderSnippet(snippets.client.shadowrocketUri) }}
          </code>
        </div>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ t('staticIp.clientGuide.client.clashTitle') }}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'client-clash' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-client-clash"
              @click="handleCopySnippet('client-clash', snippets.client.clashYaml.value, t('staticIp.clientGuide.client.clashTitle'))"
            >
              <Check v-if="copiedSnippetKey === 'client-clash'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'client-clash' ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
            </Button>
          </div>
          <pre class="overflow-x-auto rounded-lg border bg-background p-3 font-mono text-xs text-foreground select-all"><code>{{ renderSnippet(snippets.client.clashYaml) }}</code></pre>
        </div>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ t('staticIp.clientGuide.client.v2raynTitle') }}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'client-v2rayn' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-client-v2rayn"
              @click="handleCopySnippet('client-v2rayn', snippets.client.v2raynUri.value, t('staticIp.clientGuide.client.v2raynTitle'))"
            >
              <Check v-if="copiedSnippetKey === 'client-v2rayn'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'client-v2rayn' ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
            </Button>
          </div>
          <code class="block break-all rounded-lg border bg-background px-3 py-2 font-mono text-xs text-foreground select-all">
            {{ renderSnippet(snippets.client.v2raynUri) }}
          </code>
        </div>
      </div>

      <div v-else role="tabpanel" class="space-y-3">
        <p class="text-xs text-muted-foreground">
          {{ t('staticIp.clientGuide.cli.desc') }}
        </p>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
              <span>{{ t('staticIp.clientGuide.cli.curlHttpTitle') }}</span>
              <Badge v-if="snippets.protocol === 'http'" variant="info" size="xs">
                {{ t('staticIp.clientGuide.recommended') }}
              </Badge>
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'cli-curl-http' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-cli-curl-http"
              @click="handleCopySnippet('cli-curl-http', snippets.cli.curlHttp.value, t('staticIp.clientGuide.cli.curlHttpTitle'))"
            >
              <Check v-if="copiedSnippetKey === 'cli-curl-http'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'cli-curl-http' ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
            </Button>
          </div>
          <code class="block break-all rounded-lg border bg-background px-3 py-2 font-mono text-xs text-foreground select-all">
            {{ renderSnippet(snippets.cli.curlHttp) }}
          </code>
        </div>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
              <span>{{ t('staticIp.clientGuide.cli.curlSocks5Title') }}</span>
              <Badge v-if="snippets.protocol === 'socks5'" variant="info" size="xs">
                {{ t('staticIp.clientGuide.recommended') }}
              </Badge>
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'cli-curl-socks5' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-cli-curl-socks5"
              @click="handleCopySnippet('cli-curl-socks5', snippets.cli.curlSocks5.value, t('staticIp.clientGuide.cli.curlSocks5Title'))"
            >
              <Check v-if="copiedSnippetKey === 'cli-curl-socks5'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'cli-curl-socks5' ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
            </Button>
          </div>
          <code class="block break-all rounded-lg border bg-background px-3 py-2 font-mono text-xs text-foreground select-all">
            {{ renderSnippet(snippets.cli.curlSocks5) }}
          </code>
        </div>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ t('staticIp.clientGuide.cli.pythonHttpTitle') }}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'cli-python-http' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-cli-python-http"
              @click="handleCopySnippet('cli-python-http', snippets.cli.pythonHttp.value, t('staticIp.clientGuide.cli.pythonHttpTitle'))"
            >
              <Check v-if="copiedSnippetKey === 'cli-python-http'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'cli-python-http' ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
            </Button>
          </div>
          <pre class="overflow-x-auto rounded-lg border bg-background p-3 font-mono text-xs text-foreground select-all"><code>{{ renderSnippet(snippets.cli.pythonHttp) }}</code></pre>
        </div>

        <div class="rounded-xl border bg-secondary/35 p-3 space-y-2">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ t('staticIp.clientGuide.cli.pythonSocks5Title') }}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="min-h-7 h-7 px-2.5 text-xs"
              :class="copiedSnippetKey === 'cli-python-socks5' ? 'border-success/50 text-success' : ''"
              data-testid="static-ip-guide-copy-cli-python-socks5"
              @click="handleCopySnippet('cli-python-socks5', snippets.cli.pythonSocks5.value, t('staticIp.clientGuide.cli.pythonSocks5Title'))"
            >
              <Check v-if="copiedSnippetKey === 'cli-python-socks5'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ copiedSnippetKey === 'cli-python-socks5' ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
            </Button>
          </div>
          <pre class="overflow-x-auto rounded-lg border bg-background p-3 font-mono text-xs text-foreground select-all"><code>{{ renderSnippet(snippets.cli.pythonSocks5) }}</code></pre>
        </div>
      </div>

      <span class="sr-only" role="status" aria-live="polite">{{ liveAnnouncement }}</span>

      <div class="flex justify-end pt-1">
        <Button
          type="button"
          variant="outline"
          size="sm"
          data-testid="static-ip-guide-close-btn"
          @click="close"
        >
          {{ t('staticIp.clientGuide.close') }}
        </Button>
      </div>
    </div>
  </dialog>
</template>

<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Copy, Eye, EyeOff, X } from 'lucide-vue-next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import type { StaticIPInstanceViewData } from '../api/staticIp'
import { copyText } from '../utils/clipboard'
import {
  buildProxyClientGuideSnippets,
  formatStaticIPRegion,
  getAvailableStaticIPPorts,
  type ProxyClientGuideCategory,
  type ProxyGuideSnippetText,
} from '../utils/staticIp'

interface GuideTabDescriptor {
  id: ProxyClientGuideCategory
  labelKey: string
}

const GUIDE_TABS: readonly GuideTabDescriptor[] = [
  { id: 'fingerprint', labelKey: 'staticIp.clientGuide.tabs.fingerprint' },
  { id: 'extension', labelKey: 'staticIp.clientGuide.tabs.extension' },
  { id: 'client', labelKey: 'staticIp.clientGuide.tabs.client' },
  { id: 'cli', labelKey: 'staticIp.clientGuide.tabs.cli' },
]

const { t, locale } = useI18n()

const dialogRef = ref<HTMLDialogElement | null>(null)
const targetInstance = ref<StaticIPInstanceViewData | null>(null)
const activeCategory = ref<ProxyClientGuideCategory>('fingerprint')
const showPassword = ref(false)
const copiedSnippetKey = ref<string | null>(null)
const copyError = ref('')
const liveAnnouncement = ref('')

let lastAnnouncement = ''
let copyTimer: ReturnType<typeof setTimeout> | null = null
let pressedOutside = false

const targetRegion = computed(() =>
  targetInstance.value ? formatStaticIPRegion(targetInstance.value, locale.value) : '-',
)
const snippets = computed(() => buildProxyClientGuideSnippets(targetInstance.value, locale.value))
const guidePorts = computed(() => {
  const entries = getAvailableStaticIPPorts(targetInstance.value?.ports)
  return entries.length > 1 ? entries : []
})

const renderSnippet = (snippet: ProxyGuideSnippetText) =>
  showPassword.value ? snippet.value : snippet.maskedValue

const announceStatus = (message: string) => {
  const next = message === lastAnnouncement ? `${message}\u00A0` : message
  lastAnnouncement = next
  liveAnnouncement.value = next
}

const clearCopyFeedback = () => {
  if (copyTimer) {
    clearTimeout(copyTimer)
    copyTimer = null
  }
  copiedSnippetKey.value = null
  copyError.value = ''
  liveAnnouncement.value = ''
}

const isPointerOutsideDialog = (event: PointerEvent, dialog: HTMLDialogElement) => {
  const rect = dialog.getBoundingClientRect()
  return (
    event.clientX < rect.left
    || event.clientX > rect.right
    || event.clientY < rect.top
    || event.clientY > rect.bottom
  )
}

const open = async (instance: StaticIPInstanceViewData) => {
  if (!buildProxyClientGuideSnippets(instance)) return
  targetInstance.value = instance
  activeCategory.value = 'fingerprint'
  showPassword.value = false
  clearCopyFeedback()
  await nextTick()
  const dialog = dialogRef.value
  if (dialog && !dialog.open) {
    dialog.showModal()
  }
}

const close = () => {
  const dialog = dialogRef.value
  if (dialog?.open) {
    dialog.close()
  } else {
    handleDialogClose()
  }
}

const handleDialogClose = () => {
  const dialog = dialogRef.value
  if (dialog) {
    dialog.returnValue = ''
  }
  pressedOutside = false
  targetInstance.value = null
  showPassword.value = false
  clearCopyFeedback()
}

const handlePointerDown = (event: PointerEvent) => {
  if ('closedBy' in HTMLDialogElement.prototype) return
  const dialog = dialogRef.value
  if (!dialog) return
  pressedOutside = isPointerOutsideDialog(event, dialog)
}

const handlePointerUp = (event: PointerEvent) => {
  if ('closedBy' in HTMLDialogElement.prototype) return
  const dialog = dialogRef.value
  if (!dialog || !pressedOutside) {
    pressedOutside = false
    return
  }
  pressedOutside = false
  if (isPointerOutsideDialog(event, dialog)) {
    close()
  }
}

const handleTabKeydown = (event: KeyboardEvent) => {
  const currentIdx = GUIDE_TABS.findIndex((tab) => tab.id === activeCategory.value)
  if (currentIdx < 0) return
  if (event.key === 'ArrowRight') {
    event.preventDefault()
    activeCategory.value = GUIDE_TABS[(currentIdx + 1) % GUIDE_TABS.length]!.id
  } else if (event.key === 'ArrowLeft') {
    event.preventDefault()
    activeCategory.value = GUIDE_TABS[(currentIdx - 1 + GUIDE_TABS.length) % GUIDE_TABS.length]!.id
  }
}

const handleCopySnippet = async (key: string, value: string, label: string) => {
  if (!value) return
  copyError.value = ''
  try {
    await copyText(value)
    copiedSnippetKey.value = key
    announceStatus(t('staticIp.messages.copiedFieldStatus', { field: label }))
    if (copyTimer) clearTimeout(copyTimer)
    copyTimer = setTimeout(() => {
      if (copiedSnippetKey.value === key) {
        copiedSnippetKey.value = null
      }
      liveAnnouncement.value = ''
    }, 1800)
  } catch {
    const failedMessage = t('staticIp.messages.copyFailed')
    copyError.value = failedMessage
    announceStatus(failedMessage)
  }
}

onUnmounted(() => {
  if (copyTimer) clearTimeout(copyTimer)
})

defineExpose({
  open,
  close,
})
</script>

<style scoped>
dialog.static-ip-guide-dialog:modal {
  overscroll-behavior: contain;
}

dialog.static-ip-guide-dialog::backdrop {
  overflow: hidden;
  overscroll-behavior: contain;
  background: rgb(0 0 0 / 0.5);
  backdrop-filter: blur(4px);
}
</style>
