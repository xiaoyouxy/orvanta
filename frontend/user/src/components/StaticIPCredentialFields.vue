<template>
  <div v-if="fields.length > 0" class="space-y-1.5">
    <div class="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
      <div
        v-for="field in fields"
        :key="field.key"
        class="flex items-center justify-between gap-2 rounded-lg border border-border/60 bg-background/80 px-2.5 py-1.5 min-w-0"
        :class="field.fullWidth ? 'sm:col-span-2' : ''"
      >
        <div class="min-w-0 flex-1">
          <div class="text-[11px] font-medium text-muted-foreground">
            {{ t(field.labelKey) }}
          </div>
          <code class="block truncate font-mono text-xs text-foreground select-all">
            {{ field.isSecret && !passwordVisible ? field.maskedValue : field.value }}
          </code>
        </div>

        <div class="flex items-center gap-1 shrink-0">
          <Button
            v-if="field.key === 'password'"
            type="button"
            variant="ghost"
            size="icon-sm"
            class="min-h-7 min-w-7 h-7 w-7 text-muted-foreground hover:text-foreground"
            :title="passwordVisible ? t('staticIp.actions.hidePassword') : t('staticIp.actions.showPassword')"
            :aria-label="passwordVisible ? t('staticIp.actions.hidePassword') : t('staticIp.actions.showPassword')"
            data-testid="static-ip-field-toggle-password"
            @click="emit('toggle-password')"
          >
            <EyeOff v-if="passwordVisible" class="h-3.5 w-3.5" aria-hidden="true" />
            <Eye v-else class="h-3.5 w-3.5" aria-hidden="true" />
          </Button>

          <Button
            type="button"
            variant="ghost"
            size="sm"
            class="min-h-7 min-w-7 h-7 px-2 text-[11px] font-medium"
            :class="copiedField === field.key ? 'text-success hover:text-success' : 'text-muted-foreground hover:text-foreground'"
            :data-testid="`static-ip-copy-field-${field.key}`"
            :aria-label="t('staticIp.actions.copyFieldAria', { field: t(field.labelKey) })"
            @click="handleCopyField(field)"
          >
            <Check v-if="copiedField === field.key" class="h-3 w-3" aria-hidden="true" />
            <Copy v-else class="h-3 w-3" aria-hidden="true" />
            <span>{{ copiedField === field.key ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}</span>
          </Button>
        </div>
      </div>
    </div>

    <span class="sr-only" role="status" aria-live="polite">{{ liveAnnouncement }}</span>
  </div>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Copy, Eye, EyeOff } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { copyText } from '../utils/clipboard'
import {
  buildStaticIPCopyFields,
  type ProxyEndpointLike,
  type StaticIPCopyFieldKey,
  type StaticIPCopyFieldRow,
} from '../utils/staticIp'

const props = defineProps<{
  item: ProxyEndpointLike & { protocol?: string | null }
  passwordVisible: boolean
}>()

const emit = defineEmits<{
  'toggle-password': []
  'copy-error': [message: string]
}>()

const { t } = useI18n()

const copiedField = ref<StaticIPCopyFieldKey | null>(null)
const liveAnnouncement = ref('')
let lastAnnouncement = ''
let copyResetTimer: ReturnType<typeof setTimeout> | null = null

const fields = computed(() => buildStaticIPCopyFields(props.item))

const announceStatus = (message: string) => {
  const next = message === lastAnnouncement ? `${message}\u00A0` : message
  lastAnnouncement = next
  liveAnnouncement.value = next
}

const handleCopyField = async (field: StaticIPCopyFieldRow) => {
  if (!field.value) return
  try {
    await copyText(field.value)
    copiedField.value = field.key
    announceStatus(t('staticIp.messages.copiedFieldStatus', { field: t(field.labelKey) }))
    if (copyResetTimer) clearTimeout(copyResetTimer)
    copyResetTimer = setTimeout(() => {
      if (copiedField.value === field.key) {
        copiedField.value = null
      }
      liveAnnouncement.value = ''
    }, 1800)
  } catch {
    const failedMessage = t('staticIp.messages.copyFailed')
    announceStatus(failedMessage)
    emit('copy-error', failedMessage)
  }
}

onUnmounted(() => {
  if (copyResetTimer) clearTimeout(copyResetTimer)
})
</script>
