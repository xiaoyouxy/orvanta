<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Search, X } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type { AdminStaticIPInstance, AdminUser } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Dialog, DialogDescription, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { formatDate } from '@/utils/format'
import { createLatestRequestGuard } from '@/utils/latestRequest'
import { notifyError, notifySuccess } from '@/utils/notify'
import { formatStaticIPEndpoint } from '@/utils/staticIp'

const props = defineProps<{
  open: boolean
  instances: AdminStaticIPInstance[]
  canSearchUsers: boolean
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'assigned'): void
}>()

const { t } = useI18n()

const searchKeyword = ref('')
const searching = ref(false)
const users = ref<AdminUser[]>([])
const selectedUser = ref<AdminUser | null>(null)
const manualUserId = ref('')
const submitting = ref(false)
const errorMessage = ref('')
const searchGuard = createLatestRequestGuard()

const isBatch = computed(() => props.instances.length > 1)

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      searchKeyword.value = ''
      users.value = []
      selectedUser.value = null
      manualUserId.value = ''
      errorMessage.value = ''
    } else {
      searchGuard.invalidate()
    }
  },
)

const handleSearch = async () => {
  if (!props.canSearchUsers) return
  const keyword = searchKeyword.value.trim()
  if (!keyword) {
    users.value = []
    return
  }
  const token = searchGuard.next()
  searching.value = true
  errorMessage.value = ''
  try {
    const res = await adminAPI.getUsers({ page: 1, page_size: 15, keyword })
    if (!searchGuard.isLatest(token)) return
    users.value = (res.data?.data || []) as AdminUser[]
  } catch (err: any) {
    if (!searchGuard.isLatest(token)) return
    users.value = []
    if (!err?.__notified) {
      notifyError(err?.message || t('staticIps.manual.messages.userSearchFailed'))
    }
  } finally {
    if (searchGuard.isLatest(token)) {
      searching.value = false
    }
  }
}

const selectUser = (user: AdminUser) => {
  selectedUser.value = user
  manualUserId.value = String(user.id)
  users.value = []
  errorMessage.value = ''
}

const clearSelection = () => {
  selectedUser.value = null
  manualUserId.value = ''
}

const resolveTargetUserId = (): number | null => {
  if (selectedUser.value?.id) return selectedUser.value.id
  const parsed = Number(manualUserId.value.trim())
  if (Number.isSafeInteger(parsed) && parsed > 0) return parsed
  return null
}

const handleSubmit = async () => {
  if (submitting.value || props.instances.length === 0) return
  const userId = resolveTargetUserId()
  if (!userId) {
    errorMessage.value = t('staticIps.manual.messages.selectMemberRequired')
    return
  }

  submitting.value = true
  errorMessage.value = ''
  try {
    if (props.instances.length === 1 && props.instances[0]) {
      await adminAPI.assignManualStaticIP(props.instances[0].id, { user_id: userId })
    } else {
      await adminAPI.batchAssignManualStaticIPs({
        instance_ids: props.instances.map((item) => item.id),
        user_id: userId,
      })
    }
    notifySuccess(t('staticIps.manual.messages.assignSuccess', { count: props.instances.length }))
    emit('assigned')
    emit('update:open', false)
  } catch (err: any) {
    errorMessage.value = err?.message || t('staticIps.manual.messages.assignFailed')
    if (!err?.__notified) {
      notifyError(errorMessage.value)
    }
  } finally {
    submitting.value = false
  }
}

const handleClose = () => {
  if (submitting.value) return
  emit('update:open', false)
}
</script>

<template>
  <Dialog :open="open" @update:open="(val) => { if (!val) handleClose() }">
    <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-lg p-4 sm:p-6" data-testid="manual-static-ip-assign-modal">
      <DialogHeader>
        <DialogTitle>
          {{ isBatch ? t('staticIps.manual.assignModal.batchTitle', { count: instances.length }) : t('staticIps.manual.assignModal.singleTitle') }}
        </DialogTitle>
        <DialogDescription class="text-xs">
          {{ t('staticIps.manual.assignModal.subtitle') }}
        </DialogDescription>
      </DialogHeader>

      <form class="space-y-4" novalidate @submit.prevent="handleSubmit">
        <div v-if="errorMessage" role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          {{ errorMessage }}
        </div>

        <div class="max-h-36 space-y-1.5 overflow-y-auto rounded-lg border border-border bg-muted/20 p-2.5 text-xs">
          <div v-for="inst in instances" :key="inst.id" class="flex items-center justify-between gap-2">
            <span class="font-mono text-foreground">#{{ inst.id }} · {{ formatStaticIPEndpoint(inst) }}</span>
            <span class="text-muted-foreground">{{ formatDate(inst.expire_at) || '-' }}</span>
          </div>
        </div>

        <div v-if="selectedUser" class="flex items-center justify-between gap-2 rounded-lg border border-primary/30 bg-primary/5 px-3 py-2 text-xs">
          <div>
            <div class="font-medium text-foreground">{{ selectedUser.email }}</div>
            <div class="font-mono text-muted-foreground">
              #{{ selectedUser.id }}<span v-if="selectedUser.display_name"> · {{ selectedUser.display_name }}</span>
            </div>
          </div>
          <Button type="button" size="sm" variant="ghost" class="h-7 px-2" @click="clearSelection">
            <X class="h-3.5 w-3.5" aria-hidden="true" />
            <span class="sr-only">{{ t('staticIps.filters.clearFilter') }}</span>
          </Button>
        </div>

        <div v-else class="space-y-3">
          <div v-if="canSearchUsers" class="space-y-2">
            <label for="assign-member-search" class="block text-xs font-medium text-muted-foreground">
              {{ t('staticIps.manual.assignModal.searchLabel') }}
            </label>
            <div class="flex gap-2">
              <Input
                id="assign-member-search"
                v-model="searchKeyword"
                type="search"
                class="h-9 flex-1"
                :placeholder="t('staticIps.manual.assignModal.searchPlaceholder')"
                data-testid="assign-member-search-input"
                @keydown.enter.prevent="handleSearch"
              />
              <Button type="button" variant="outline" class="h-9" :disabled="searching" data-testid="assign-member-search-btn" @click="handleSearch">
                <Search class="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
                {{ t('staticIps.filters.search') }}
              </Button>
            </div>

            <div v-if="users.length > 0" class="max-h-44 divide-y divide-border overflow-y-auto rounded-lg border border-border">
              <button
                v-for="user in users"
                :key="user.id"
                type="button"
                class="flex w-full items-center justify-between px-3 py-2 text-left text-xs hover:bg-muted/50 focus-visible:bg-muted/50 focus-visible:outline-none"
                data-testid="assign-member-option"
                @click="selectUser(user)"
              >
                <span class="font-medium text-foreground">{{ user.email }}</span>
                <span class="font-mono text-muted-foreground">
                  #{{ user.id }}<span v-if="user.display_name"> · {{ user.display_name }}</span>
                </span>
              </button>
            </div>
          </div>

          <div>
            <label for="assign-member-id" class="mb-1 block text-xs font-medium text-muted-foreground">
              {{ t('staticIps.manual.assignModal.userIdLabel') }}
            </label>
            <Input
              id="assign-member-id"
              v-model="manualUserId"
              inputmode="numeric"
              :placeholder="t('staticIps.manual.assignModal.userIdPlaceholder')"
              data-testid="assign-member-id-input"
            />
          </div>
        </div>

        <div class="flex flex-col-reverse gap-2 border-t border-border pt-4 sm:flex-row sm:justify-end">
          <Button type="button" variant="outline" :disabled="submitting" @click="handleClose">
            {{ t('admin.common.cancel') }}
          </Button>
          <Button type="submit" :disabled="submitting" data-testid="assign-member-confirm-btn">
            {{ submitting ? t('staticIps.manual.actions.assigning') : t('staticIps.manual.actions.confirmAssign') }}
          </Button>
        </div>
      </form>
    </DialogScrollContent>
  </Dialog>
</template>
