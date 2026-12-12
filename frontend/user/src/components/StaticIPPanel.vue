<template>
  <div class="space-y-4" :class="panelBottomPaddingClass">
    <PanelHeading
      :title="t('staticIp.title')"
      :description="t('staticIp.subtitle')"
      :icon="Globe"
    >
      <template #actions>
        <Badge variant="neutral" size="sm" class="rounded-full font-mono tabular-nums">
          {{ headerSummaryText }}
        </Badge>
        <Button as-child size="sm">
          <RouterLink to="/static-ips/buy" data-testid="static-ip-panel-buy-link">
            {{ t('staticIp.actions.buyStaticIp') }}
          </RouterLink>
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          :disabled="loading"
          @click="refreshCurrentPage"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="loading ? 'animate-spin' : ''" />
          {{ t('staticIp.filters.refresh') }}
        </Button>
      </template>
    </PanelHeading>

    <Alert
      v-if="postPaymentStatus"
      variant="default"
      role="status"
      aria-live="polite"
      :class="postPaymentBannerClass"
      data-testid="static-ip-post-payment-banner"
    >
      <AlertDescription class="flex items-center justify-between gap-3">
        <div class="flex flex-wrap items-center gap-2">
          <span>{{ postPaymentBannerText }}</span>
          <RouterLink
            v-if="postPaymentStatus === 'manual_awaiting_fulfillment' && postPaymentOrderNo"
            :to="`/orders/${postPaymentOrderNo}`"
            class="font-mono text-xs font-semibold underline underline-offset-2 hover:opacity-80 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-current rounded-sm"
            data-testid="static-ip-post-payment-order-link"
          >
            {{ t('staticIp.actions.viewOrder') }} ({{ postPaymentOrderNo }})
          </RouterLink>
        </div>
        <button
          type="button"
          class="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-current/70 hover:bg-black/5 hover:text-current cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-current"
          :aria-label="t('common.close')"
          @click="dismissPostPaymentBanner"
        >
          <X class="h-3.5 w-3.5" aria-hidden="true" />
        </button>
      </AlertDescription>
    </Alert>

    <Alert
      v-if="panelAlert"
      :variant="pageAlertVariant(panelAlert.level)"
      :class="pageAlertToneClass(panelAlert.level)"
    >
      <AlertDescription>{{ panelAlert.message }}</AlertDescription>
    </Alert>

    <div
      class="grid grid-cols-2 gap-2.5 lg:grid-cols-4"
      role="tablist"
      :aria-label="t('staticIp.filters.status')"
    >
      <button
        v-for="tab in PRIMARY_STATUS_TABS"
        :key="tab.status || 'all'"
        type="button"
        role="tab"
        :aria-selected="filters.status === tab.status"
        :data-testid="`static-ip-summary-tab-${tab.status || 'all'}`"
        class="rounded-2xl border bg-card px-3.5 py-2.5 flex items-center justify-between gap-2 text-left transition-all cursor-pointer hover:bg-secondary/40 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        :class="filters.status === tab.status ? 'static-ip-tab-active' : ''"
        @click="selectStatusTab(tab.status)"
      >
        <span class="flex min-w-0 items-center gap-2">
          <span class="h-2 w-2 shrink-0 rounded-full" :class="tab.dotClass" />
          <span
            class="truncate text-xs transition-colors"
            :class="filters.status === tab.status ? 'font-semibold text-foreground' : 'font-medium text-muted-foreground'"
          >
            {{ t(tab.labelKey) }}
          </span>
        </span>
        <span
          class="font-mono text-base font-bold tabular-nums text-foreground"
          :data-testid="`static-ip-summary-count-${tab.status || 'all'}`"
        >
          {{ summaryCounts[tab.countKey] }}
        </span>
      </button>
    </div>

    <div class="rounded-2xl border bg-card p-3 shadow-sm space-y-2.5">
      <div class="flex flex-col gap-2.5 lg:flex-row lg:items-center">
        <div class="relative flex-1 min-w-0">
          <Search class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            v-model="filters.keyword"
            type="text"
            :placeholder="t('staticIp.filters.keywordPlaceholder')"
            class="h-9 pl-9 pr-8 text-sm"
            @input="handleKeywordInput"
            @keyup.enter="applyFilters"
          />
          <button
            v-if="filters.keyword"
            type="button"
            class="absolute right-2 top-1/2 -translate-y-1/2 rounded-md p-1 text-muted-foreground transition-colors hover:bg-secondary hover:text-foreground cursor-pointer"
            :aria-label="t('staticIp.actions.clearSearch')"
            @click="clearKeyword"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-2 shrink-0">
          <Select v-model="statusProxy">
            <SelectTrigger class="h-9 w-36 text-xs" :aria-label="t('staticIp.filters.status')">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem
                v-for="item in statusOptions"
                :key="item.value || 'all'"
                :value="item.value || 'all'"
              >
                {{ item.label }}
              </SelectItem>
            </SelectContent>
          </Select>

          <Button
            v-if="hasActiveFilters"
            type="button"
            variant="ghost"
            size="sm"
            class="h-9 text-xs text-muted-foreground"
            @click="resetFilters"
          >
            {{ t('staticIp.actions.resetFilters') }}
          </Button>

          <Button
            type="button"
            variant="outline"
            size="sm"
            class="h-9 text-xs"
            data-testid="static-ip-select-all-btn"
            :disabled="selectablePageInstances.length === 0"
            @click="selectAllSelectableOnPage"
          >
            {{ t('staticIp.actions.selectAllOnPage') }}
          </Button>

          <Button
            type="button"
            variant="outline"
            size="sm"
            class="h-9 text-xs"
            data-testid="static-ip-select-renewable-btn"
            :disabled="batchRenewablePageInstances.length === 0"
            @click="selectAllSameConnectionRenewable"
          >
            {{ t('staticIp.actions.selectRenewableOnly') }}
          </Button>
        </div>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-2.5">
        <div class="flex min-w-0 max-w-full flex-wrap items-center gap-2">
          <span class="shrink-0 text-xs font-semibold text-muted-foreground">
            {{ t('staticIp.formats.copyFormatLabel') }}
          </span>
          <div class="inline-flex max-w-full items-center overflow-x-auto whitespace-nowrap rounded-lg border bg-secondary/50 p-0.5">
            <button
              v-for="fmt in formatOptions"
              :key="fmt.value"
              type="button"
              class="shrink-0 rounded-md px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer"
              :class="[
                fmt.value === 'auto' ? '' : 'font-mono',
                selectedFormatMode === fmt.value
                  ? 'bg-primary text-primary-foreground shadow-xs'
                  : 'text-muted-foreground hover:text-foreground',
              ]"
              @click="selectedFormatMode = fmt.value"
            >
              {{ fmt.label }}
            </button>
          </div>
        </div>

        <span class="text-[11px] text-muted-foreground">
          {{ t('staticIp.formats.copyFormatHint') }}
        </span>
      </div>
    </div>

    <div v-if="loading" class="space-y-3">
      <div v-for="i in 3" :key="i" class="h-36 animate-pulse rounded-2xl border bg-muted"></div>
    </div>

    <EmptyState
      v-else-if="instances.length === 0"
      icon="inbox"
      :title="hasActiveFilters ? t('staticIp.messages.emptyFiltered') : t('staticIp.messages.empty')"
      :description="hasActiveFilters ? t('staticIp.messages.emptyFilteredDesc') : t('staticIp.messages.emptyDesc')"
      :action-label="hasActiveFilters ? t('staticIp.actions.resetFilters') : t('staticIp.actions.buyStaticIp')"
      :action-to="hasActiveFilters ? undefined : '/static-ips/buy'"
      @action="resetFilters"
    />

    <div v-else class="space-y-3">
      <div
        v-for="inst in instances"
        :key="inst.id"
        class="rounded-2xl border bg-card p-4 sm:p-5 shadow-sm transition-all"
        :class="isSelected(inst.id) ? 'static-ip-card-selected' : ''"
      >
        <div class="flex flex-col gap-2.5 sm:flex-row sm:items-start sm:justify-between">
          <div class="flex items-start gap-3 min-w-0 flex-1">
            <div class="pt-0.5">
              <Checkbox
                :model-value="isSelected(inst.id)"
                :disabled="!isSelectablePanelInstance(inst)"
                :aria-label="inst.exit_ip || inst.host || String(inst.id)"
                @update:model-value="toggleSelection(inst.id, $event === true)"
              />
            </div>

            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <span class="font-mono text-base font-bold text-foreground break-all">
                  {{ inst.exit_ip || inst.host || inst.external_instance_id || `#${inst.id}` }}
                </span>
                <Badge :variant="getStaticIPStatusVariant(inst.status)" size="sm">
                  {{ statusLabel(inst.status) }}
                </Badge>
                <Badge
                  v-if="pendingOpState(inst) === 'awaiting_manual_fulfillment'"
                  variant="warning"
                  size="sm"
                  data-testid="static-ip-manual-renewal-processing-badge"
                >
                  {{ t('staticIp.pendingOperation.manualProcessingBadge') }}
                </Badge>
                <Badge
                  v-else-if="pendingOpState(inst) === 'pending_payment'"
                  variant="info"
                  size="sm"
                  data-testid="static-ip-pending-payment-badge"
                >
                  {{ t('staticIp.pendingOperation.pendingPaymentBadge') }}
                </Badge>
                <Badge
                  v-else-if="pendingOpState(inst) === 'processing'"
                  variant="info"
                  size="sm"
                  data-testid="static-ip-operation-processing-badge"
                >
                  {{ t('staticIp.pendingOperation.processingBadge') }}
                </Badge>
              </div>

              <div class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-muted-foreground">
                <span v-if="cachedInstanceRegion(inst) !== '-'" class="inline-flex items-center gap-1">
                  <MapPin class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                  {{ cachedInstanceRegion(inst) }}
                </span>
                <template v-if="inst.protocol">
                  <span v-if="cachedInstanceRegion(inst) !== '-'" aria-hidden="true" class="opacity-40">·</span>
                  <span class="font-mono font-medium uppercase text-foreground/80">
                    {{ inst.protocol }}
                  </span>
                </template>
                <template v-if="inst.mbps > 0">
                  <span v-if="cachedInstanceRegion(inst) !== '-' || inst.protocol" aria-hidden="true" class="opacity-40">·</span>
                  <span class="font-mono">
                    {{ t('staticIp.fields.bandwidthValue', { mbps: inst.mbps }) }}
                  </span>
                </template>
                <template v-if="inst.isp_name">
                  <span
                    v-if="cachedInstanceRegion(inst) !== '-' || inst.protocol || inst.mbps > 0"
                    aria-hidden="true"
                    class="opacity-40"
                  >·</span>
                  <span data-testid="static-ip-instance-isp">
                    {{ inst.isp_name }}
                  </span>
                </template>
              </div>

              <div
                v-if="!isStaticIPReleased(inst.status) && availableInstancePorts(inst).length > 1"
                class="mt-1.5 flex flex-wrap items-center gap-1.5 text-[11px]"
                data-testid="static-ip-instance-ports"
              >
                <Badge
                  v-for="entry in availableInstancePorts(inst)"
                  :key="entry.protocol"
                  variant="neutral"
                  size="xs"
                  class="font-mono tabular-nums"
                >
                  {{ entry.label }}:{{ entry.port }}
                </Badge>
              </div>

              <div v-if="editingNoteId !== inst.id" class="mt-1.5 flex flex-wrap items-center gap-1.5">
                <Badge
                  v-if="inst.user_note"
                  variant="neutral"
                  size="xs"
                  class="max-w-full gap-1 font-normal"
                  data-testid="static-ip-note-display"
                >
                  <StickyNote class="h-3 w-3 shrink-0 text-muted-foreground" aria-hidden="true" />
                  <span class="break-words">{{ inst.user_note }}</span>
                </Badge>
                <button
                  type="button"
                  data-testid="static-ip-note-edit-btn"
                  class="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium text-muted-foreground transition-colors hover:bg-secondary hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary cursor-pointer"
                  @click="startEditNote(inst)"
                >
                  <Pencil class="h-3 w-3 shrink-0" aria-hidden="true" />
                  <span>{{ inst.user_note ? t('staticIp.note.edit') : t('staticIp.note.add') }}</span>
                </button>
              </div>

              <form
                v-else
                class="mt-2 space-y-1.5 rounded-xl border bg-secondary/35 p-2.5"
                @submit.prevent="saveNote(inst)"
              >
                <label :for="`static-ip-note-input-${inst.id}`" class="sr-only">
                  {{ t('staticIp.note.label') }}
                </label>
                <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
                  <div class="relative flex-1 min-w-0">
                    <input
                      :id="`static-ip-note-input-${inst.id}`"
                      :ref="setNoteInputRef"
                      v-model="noteDraft"
                      type="text"
                      name="user_note"
                      enterkeyhint="done"
                      :disabled="savingNote"
                      :placeholder="t('staticIp.note.placeholder', { max: STATIC_IP_NOTE_MAX_LENGTH })"
                      :aria-invalid="Boolean(noteError)"
                      :aria-describedby="noteDescribedBy(inst.id)"
                      data-testid="static-ip-note-input"
                      class="block h-8 w-full min-w-0 max-w-full rounded-md border border-input bg-background px-2.5 pr-16 text-xs shadow-sm transition-colors placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50"
                      @input="handleNoteDraftInput"
                      @keydown="handleNoteKeydown($event, inst)"
                    />
                    <span
                      :id="`static-ip-note-counter-${inst.id}`"
                      class="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2 font-mono text-[11px] tabular-nums"
                      :class="noteDraftRuneCount > STATIC_IP_NOTE_MAX_LENGTH ? 'font-semibold text-destructive' : 'text-muted-foreground'"
                      data-testid="static-ip-note-counter"
                    >
                      {{ noteDraftRuneCount }}/{{ STATIC_IP_NOTE_MAX_LENGTH }}
                    </span>
                  </div>

                  <div class="flex flex-wrap items-center gap-1.5 shrink-0">
                    <Button
                      type="submit"
                      size="sm"
                      class="h-8 px-2.5 text-xs font-semibold"
                      :disabled="savingNote"
                      data-testid="static-ip-note-save-btn"
                    >
                      {{ savingNote ? t('staticIp.note.saving') : t('staticIp.note.save') }}
                    </Button>
                    <Button
                      v-if="noteDraft.length > 0 || Boolean(inst.user_note)"
                      type="button"
                      variant="ghost"
                      size="sm"
                      class="h-8 px-2 text-xs text-muted-foreground hover:text-destructive"
                      :disabled="savingNote"
                      data-testid="static-ip-note-clear-btn"
                      @click="clearNote(inst)"
                    >
                      {{ t('staticIp.note.clear') }}
                    </Button>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      class="h-8 px-2.5 text-xs"
                      :disabled="savingNote"
                      data-testid="static-ip-note-cancel-btn"
                      @click="cancelEditNote"
                    >
                      {{ t('staticIp.note.cancel') }}
                    </Button>
                  </div>
                </div>
                <p
                  v-if="noteError"
                  :id="`static-ip-note-error-${inst.id}`"
                  role="alert"
                  aria-live="polite"
                  class="text-xs text-destructive"
                  data-testid="static-ip-note-error"
                >
                  {{ noteError }}
                </p>
              </form>
            </div>
          </div>

          <div
            v-if="inst.expire_at"
            class="flex flex-row flex-wrap items-center gap-2 sm:flex-col sm:items-end sm:gap-1 sm:text-right shrink-0"
          >
            <Badge v-if="!isStaticIPReleased(inst.status)" :variant="countdownVariant(inst.expire_at)" size="sm">
              <Clock class="h-3 w-3" aria-hidden="true" />
              {{ countdownLabel(inst.expire_at) }}
            </Badge>
            <span class="font-mono text-xs text-muted-foreground">
              {{ formatCompactDate(inst.expire_at) }}
            </span>
            <span
              v-if="isManualStaticIP(inst) && renewCutoffStatus(inst).cutoffAtIso && !isStaticIPReleased(inst.status) && inst.status !== 'expired'"
              class="font-mono text-[11px] text-muted-foreground"
              data-testid="static-ip-manual-cutoff-at"
            >
              {{ t('staticIp.renewCutoff.cutoffAt', { time: formatCompactDate(renewCutoffStatus(inst).cutoffAtIso) }) }}
            </span>
          </div>
        </div>

        <template v-if="hasProxyString(inst)">
          <div class="mt-3 rounded-xl border bg-secondary/45 p-2 flex flex-col gap-2 sm:flex-row sm:items-center">
            <code
              class="min-w-0 flex-1 break-all px-1.5 py-0.5 font-mono text-xs text-foreground select-all"
              data-testid="static-ip-proxy-string"
            >
              {{ displayProxyString(inst) }}
            </code>

            <div class="flex items-center justify-end gap-1.5 shrink-0">
              <Button
                v-if="inst.password"
                type="button"
                variant="ghost"
                size="icon-sm"
                class="text-muted-foreground hover:text-foreground"
                :title="revealedPasswords[inst.id] ? t('staticIp.actions.hidePassword') : t('staticIp.actions.showPassword')"
                :aria-label="revealedPasswords[inst.id] ? t('staticIp.actions.hidePassword') : t('staticIp.actions.showPassword')"
                @click="togglePassword(inst.id)"
              >
                <EyeOff v-if="revealedPasswords[inst.id]" class="h-3.5 w-3.5" />
                <Eye v-else class="h-3.5 w-3.5" />
              </Button>

              <Button
                type="button"
                size="sm"
                class="h-8 px-3 text-xs font-semibold"
                :class="copiedId === inst.id ? 'bg-success text-white hover:bg-success/90' : ''"
                @click="handleCopyProxy(inst)"
              >
                <Check v-if="copiedId === inst.id" class="h-3.5 w-3.5" />
                <Copy v-else class="h-3.5 w-3.5" />
                {{ copiedId === inst.id ? t('staticIp.actions.copied') : t('staticIp.actions.copyConnection') }}
              </Button>
            </div>
          </div>

          <p
            v-if="isProxyFormatProtocolMismatch(selectedFormatMode, inst.protocol, inst.ports)"
            class="mt-1.5 flex items-center gap-1.5 text-[11px] text-warning"
          >
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
            <span>
              {{
                t('staticIp.formats.protocolMismatch', {
                  format: selectedFormatLabel,
                  protocol: (inst.protocol || '').toUpperCase(),
                })
              }}
            </span>
          </p>
        </template>

        <div
          v-if="pendingOpState(inst) === 'awaiting_manual_fulfillment'"
          role="status"
          aria-live="polite"
          class="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-warning/35 bg-warning/10 px-3 py-2 text-xs text-warning"
          data-testid="static-ip-manual-renewal-notice"
        >
          <span class="inline-flex items-center gap-1.5 font-medium">
            <Clock class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            <span>{{ t('staticIp.pendingOperation.manualProcessingHint') }}</span>
          </span>
          <RouterLink
            v-if="inst.pending_operation_order_no"
            :to="`/orders/${inst.pending_operation_order_no}`"
            class="font-mono text-xs font-semibold underline underline-offset-2 hover:opacity-80 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-current rounded-sm shrink-0"
            data-testid="static-ip-pending-order-link"
          >
            {{ t('staticIp.actions.viewOrder') }} ({{ inst.pending_operation_order_no }})
          </RouterLink>
        </div>

        <div
          v-else-if="pendingOpState(inst) === 'pending_payment'"
          role="status"
          class="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-primary/25 bg-primary/5 px-3 py-2 text-xs text-foreground"
          data-testid="static-ip-pending-payment-notice"
        >
          <span class="inline-flex items-center gap-1.5 font-medium">
            <Clock class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
            <span>{{ t('staticIp.pendingOperation.pendingPaymentHint') }}</span>
          </span>
          <div v-if="inst.pending_operation_order_no" class="flex flex-wrap items-center gap-1.5 shrink-0">
            <Button
              as-child
              size="sm"
              class="h-7 px-2.5 text-xs font-semibold"
              data-testid="static-ip-pay-pending-order-btn"
            >
              <RouterLink :to="{ path: '/pay', query: { order_no: inst.pending_operation_order_no, return_to: '/me/static-ips' } }">
                {{ t('staticIp.actions.goToPay') }}
              </RouterLink>
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="h-7 px-2.5 text-xs"
              :disabled="Boolean(cancelingOrderNos[inst.pending_operation_order_no])"
              data-testid="static-ip-cancel-pending-order-btn"
              @click="handleCancelPendingRenewalOrder(inst)"
            >
              {{ cancelingOrderNos[inst.pending_operation_order_no] ? t('staticIp.actions.cancelingRenewOrder') : t('staticIp.actions.cancelRenewOrder') }}
            </Button>
          </div>
        </div>

        <div
          v-else-if="pendingOpState(inst) === 'processing'"
          role="status"
          class="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-primary/25 bg-primary/5 px-3 py-2 text-xs text-foreground"
          data-testid="static-ip-operation-processing-notice"
        >
          <span class="inline-flex items-center gap-1.5 font-medium">
            <Clock class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
            <span>{{ t('staticIp.pendingOperation.processingHint') }}</span>
          </span>
          <RouterLink
            v-if="inst.pending_operation_order_no"
            :to="`/orders/${inst.pending_operation_order_no}`"
            class="font-mono text-xs font-semibold text-primary underline underline-offset-2 hover:opacity-80 shrink-0"
            data-testid="static-ip-pending-order-link"
          >
            {{ t('staticIp.actions.viewOrder') }} ({{ inst.pending_operation_order_no }})
          </RouterLink>
        </div>

        <div
          v-if="renewCutoffStatus(inst).state === 'warning' && pendingOpState(inst) !== 'awaiting_manual_fulfillment' && inst.status !== 'released' && inst.status !== 'failed'"
          class="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-warning/35 bg-warning/10 px-3 py-2 text-xs text-warning"
          data-testid="static-ip-renew-cutoff-banner"
        >
          <span class="inline-flex items-center gap-1.5 font-medium">
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            <span>{{ renewCutoffWarningText(inst) }}</span>
          </span>
          <span v-if="renewCutoffStatus(inst).cutoffAtIso" class="font-mono text-[11px] opacity-90">
            {{ t('staticIp.renewCutoff.cutoffAt', { time: formatCompactDate(renewCutoffStatus(inst).cutoffAtIso) }) }}
          </span>
        </div>

        <div
          v-else-if="renewCutoffStatus(inst).state === 'closed' && pendingOpState(inst) !== 'awaiting_manual_fulfillment' && inst.status !== 'released' && inst.status !== 'failed' && inst.status !== 'expired'"
          class="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs font-medium text-destructive"
          data-testid="static-ip-renew-cutoff-closed"
        >
          <span class="inline-flex items-center gap-1.5">
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            <span>{{ renewCutoffClosedHintText(inst) }}</span>
          </span>
          <span v-if="renewCutoffStatus(inst).cutoffAtIso" class="font-mono text-[11px] opacity-90">
            {{ t('staticIp.renewCutoff.cutoffAt', { time: formatCompactDate(renewCutoffStatus(inst).cutoffAtIso) }) }}
          </span>
        </div>

        <div
          v-else-if="renewDisabledReasonFor(inst) === 'instance_expired' && pendingOpState(inst) === 'none'"
          class="mt-3 flex flex-wrap items-center gap-1.5 rounded-xl border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs font-medium text-destructive"
          data-testid="static-ip-renew-expired-hint"
        >
          <AlertTriangle class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <span>{{ t('staticIp.renewDisabled.expiredHint') }}</span>
        </div>

        <div class="mt-3 pt-2.5 border-t border-border/60 flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-3 text-xs">
            <RouterLink
              v-if="inst.order_no"
              :to="`/orders/${inst.order_no}`"
              class="font-mono font-medium text-muted-foreground transition-colors hover:text-primary hover:underline"
            >
              {{ inst.order_no }}
            </RouterLink>

            <button
              type="button"
              class="inline-flex items-center gap-1 font-medium text-muted-foreground transition-colors hover:text-foreground cursor-pointer"
              :aria-expanded="Boolean(expandedIds[inst.id])"
              @click="toggleDetails(inst.id)"
            >
              <span>
                {{ expandedIds[inst.id] ? t('staticIp.actions.hideDetails') : t('staticIp.actions.showDetails') }}
              </span>
              <ChevronUp v-if="expandedIds[inst.id]" class="h-3.5 w-3.5" />
              <ChevronDown v-else class="h-3.5 w-3.5" />
            </button>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <Button
              v-if="hasProxyString(inst)"
              type="button"
              variant="outline"
              size="sm"
              class="h-8 px-2.5 text-xs"
              data-testid="static-ip-client-guide-btn"
              @click="openClientGuideModal(inst)"
            >
              <BookOpen class="h-3.5 w-3.5" aria-hidden="true" />
              {{ t('staticIp.actions.setupGuide') }}
            </Button>

            <Button
              v-if="canSyncPanelInstance(inst)"
              type="button"
              variant="ghost"
              size="sm"
              class="h-8 px-2.5 text-xs text-muted-foreground hover:text-foreground"
              :disabled="Boolean(syncingIds[inst.id])"
              @click="handleSyncInstance(inst)"
            >
              <RefreshCw class="h-3.5 w-3.5" :class="syncingIds[inst.id] ? 'animate-spin' : ''" />
              {{ syncingIds[inst.id] ? t('staticIp.actions.syncing') : t('staticIp.actions.sync') }}
            </Button>

            <Button
              v-if="canChangePasswordPanelInstance(inst)"
              type="button"
              variant="outline"
              size="sm"
              class="h-8 px-2.5 text-xs"
              :disabled="Boolean(resettingPasswordIds[inst.id])"
              data-testid="static-ip-reset-password-btn"
              @click="openResetPasswordModal(inst)"
            >
              <KeyRound class="h-3.5 w-3.5" aria-hidden="true" />
              {{ resettingPasswordIds[inst.id] ? t('staticIp.actions.resettingPassword') : t('staticIp.actions.resetPassword') }}
            </Button>

            <Button
              v-if="canChangeBandwidthPanelInstance(inst)"
              type="button"
              variant="outline"
              size="sm"
              class="h-8 px-2.5 text-xs"
              data-testid="static-ip-change-bandwidth-btn"
              @click="openChangeBandwidthModal(inst)"
            >
              <Gauge class="h-3.5 w-3.5" aria-hidden="true" />
              {{ t('staticIp.actions.upgradeBandwidth') }}
            </Button>

            <template v-if="canRenewPanelInstance(inst)">
              <Button
                v-if="isRenewUrgent(inst) || renewCutoffStatus(inst).state === 'warning'"
                type="button"
                size="sm"
                class="h-8 bg-warning text-white hover:bg-warning/90 font-semibold text-xs"
                data-testid="static-ip-renew-btn"
                @click="openSingleRenewModal(inst)"
              >
                <RotateCw class="h-3.5 w-3.5" />
                {{ t('staticIp.actions.renewNow') }}
              </Button>
              <Button
                v-else
                type="button"
                variant="outline"
                size="sm"
                class="h-8 font-medium text-xs"
                data-testid="static-ip-renew-btn"
                @click="openSingleRenewModal(inst)"
              >
                <RotateCw class="h-3.5 w-3.5" />
                {{ t('staticIp.actions.renew') }}
              </Button>
            </template>

            <template v-else-if="pendingOpState(inst) === 'none' && !isStaticIPReleased(inst.status)">
              <Button
                v-if="showDisabledRenewButton(inst)"
                type="button"
                variant="outline"
                size="sm"
                disabled
                class="h-8 font-medium text-xs"
                :aria-describedby="`static-ip-renew-reason-${inst.id}`"
                data-testid="static-ip-renew-disabled-btn"
              >
                <RotateCw class="h-3.5 w-3.5" aria-hidden="true" />
                {{ t('staticIp.actions.renew') }}
              </Button>
              <span
                :id="`static-ip-renew-reason-${inst.id}`"
                class="text-xs text-muted-foreground"
                data-testid="static-ip-non-renewable"
              >
                {{ renewDisabledReasonLabel(inst) }}
              </span>
            </template>
          </div>
        </div>

        <div
          v-if="expandedIds[inst.id]"
          class="mt-2.5 rounded-xl bg-secondary/45 px-3 py-2.5 text-xs space-y-2.5"
        >
          <StaticIPCredentialFields
            v-if="hasProxyString(inst)"
            :item="inst"
            :password-visible="Boolean(revealedPasswords[inst.id])"
            @toggle-password="togglePassword(inst.id)"
            @copy-error="handleFieldCopyError"
          />

          <div
            v-if="inst.isp_name || inst.last_synced_at || renewCutoffStatus(inst).cutoffAtIso || (!hasProxyString(inst) && hostPortText(inst))"
            class="flex flex-wrap items-center gap-x-5 gap-y-1 text-muted-foreground"
          >
            <span v-if="inst.isp_name">
              {{ t('staticIp.fields.isp') }}:
              <span class="text-foreground">{{ inst.isp_name }}</span>
            </span>
            <span v-if="!hasProxyString(inst) && hostPortText(inst)">
              {{ t('staticIp.fields.hostPort') }}:
              <span class="font-mono text-foreground">{{ hostPortText(inst) }}</span>
            </span>
            <span v-if="inst.last_synced_at">
              {{ t('staticIp.fields.lastSyncedAt') }}:
              <span class="font-mono text-foreground">{{ formatDate(inst.last_synced_at) }}</span>
            </span>
            <span v-if="renewCutoffStatus(inst).cutoffAtIso">
              {{ t('staticIp.renewCutoff.cutoffLabel') }}:
              <span class="font-mono text-foreground">{{ formatDate(renewCutoffStatus(inst).cutoffAtIso) }}</span>
            </span>
          </div>

          <div
            v-if="visibleCapabilities(inst).length > 0"
            class="flex flex-wrap items-center gap-1.5"
            data-testid="static-ip-capability-badges"
          >
            <Badge
              v-for="cap in visibleCapabilities(inst)"
              :key="cap"
              variant="neutral"
              size="xs"
            >
              {{ t(`staticIp.capabilities.${cap}`) }}
            </Badge>
          </div>
        </div>
      </div>
    </div>

    <PaginationNav
      :current-page="pagination.page"
      :total-pages="pagination.total_page"
      :loading="loading"
      :scroll-top="false"
      @change-page="changePage"
    />

    <span class="sr-only" role="status" aria-live="polite">{{ copyLiveAnnouncement }}</span>

    <Transition name="fade">
      <div
        v-if="selectedIds.length > 0"
        data-testid="static-ip-batch-bar"
        class="fixed inset-x-3 mx-auto max-w-3xl rounded-2xl border bg-card/95 p-3 shadow-2xl backdrop-blur-md space-y-2"
        :class="batchBarPositionClass"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-2">
            <Badge variant="info" size="sm">
              {{ t('staticIp.batch.selectedCount', { count: selectedIds.length }) }}
            </Badge>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              class="h-8 text-xs"
              @click="clearSelection"
            >
              {{ t('staticIp.actions.clearSelection') }}
            </Button>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <Button
              type="button"
              variant="outline"
              size="sm"
              class="h-8 text-xs font-medium"
              :class="batchCopiedCount > 0 ? 'border-success/50 text-success' : ''"
              :disabled="selectedCredentialedInstances.length === 0"
              data-testid="static-ip-batch-copy-btn"
              @click="handleBatchCopy"
            >
              <Check v-if="batchCopiedCount > 0" class="h-3.5 w-3.5" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
              <span>
                {{
                  batchCopiedCount > 0
                    ? t('staticIp.actions.batchCopied', { count: batchCopiedCount })
                    : t('staticIp.actions.batchCopy')
                }}
              </span>
            </Button>

            <Button
              type="button"
              variant="outline"
              size="sm"
              class="h-8 text-xs font-medium"
              :disabled="selectedCredentialedInstances.length === 0"
              data-testid="static-ip-batch-export-txt-btn"
              @click="handleBatchExportTxt"
            >
              <Download class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ t('staticIp.actions.exportTxt') }}</span>
            </Button>

            <Button
              type="button"
              variant="outline"
              size="sm"
              class="h-8 text-xs font-medium"
              :disabled="selectedCredentialedInstances.length === 0"
              data-testid="static-ip-batch-export-csv-btn"
              @click="handleBatchExportCsv"
            >
              <FileSpreadsheet class="h-3.5 w-3.5" aria-hidden="true" />
              <span>{{ t('staticIp.actions.exportCsv') }}</span>
            </Button>

            <Button
              type="button"
              size="sm"
              class="h-8 font-semibold text-xs"
              :disabled="!batchEligibility.eligible"
              :title="batchIneligibleReasonText || undefined"
              data-testid="static-ip-batch-renew-btn"
              @click="openBatchRenewModal"
            >
              <RotateCw class="h-3.5 w-3.5" aria-hidden="true" />
              {{ t('staticIp.actions.batchRenew') }}
            </Button>
          </div>
        </div>

        <div
          v-if="batchIneligibleReasonText"
          data-testid="static-ip-batch-ineligible-reason"
          class="rounded-xl border border-warning/30 bg-warning/10 px-3 py-2 text-xs font-medium text-warning"
        >
          {{ batchIneligibleReasonText }}
        </div>
      </div>
    </Transition>

    <Teleport to="body">
      <Transition name="fade">
        <div
          v-if="showRenewModal"
          class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4 backdrop-blur-sm"
          @click.self="closeRenewModal"
        >
          <div
            role="dialog"
            aria-modal="true"
            class="w-full max-w-lg rounded-2xl border bg-card p-6 shadow-2xl max-h-[90vh] overflow-y-auto"
          >
            <div class="flex items-start justify-between gap-3">
              <div>
                <h3 class="text-lg font-bold text-foreground">{{ t('staticIp.renewModal.title') }}</h3>
                <p class="mt-1 text-xs text-muted-foreground">{{ t('staticIp.renewModal.subtitle') }}</p>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                class="h-8 w-8 shrink-0"
                :aria-label="t('staticIp.renewModal.cancel')"
                @click="closeRenewModal"
              >
                <X class="h-4 w-4" />
              </Button>
            </div>

            <Alert
              v-if="renewModalError"
              class="mt-4"
              variant="destructive"
            >
              <AlertDescription>{{ renewModalError }}</AlertDescription>
            </Alert>

            <div class="mt-4">
              <div class="mb-2 text-xs font-semibold text-muted-foreground">
                {{ t('staticIp.renewModal.selectedInstances', { count: renewModalInstances.length }) }}
              </div>
              <div class="max-h-40 space-y-1.5 overflow-y-auto rounded-xl border bg-secondary/40 p-2.5">
                <div
                  v-for="inst in renewModalInstances"
                  :key="inst.id"
                  class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-card px-3 py-2 text-xs"
                >
                  <div class="min-w-0">
                    <div class="font-mono font-semibold text-foreground truncate">
                      {{ inst.exit_ip || inst.host || inst.external_instance_id }}
                    </div>
                    <div class="text-muted-foreground truncate">
                      {{ cachedInstanceRegion(inst) }}
                    </div>
                  </div>
                  <div v-if="inst.expire_at" class="font-mono text-[11px] text-muted-foreground shrink-0">
                    {{ formatDate(inst.expire_at) }}
                  </div>
                </div>
              </div>
            </div>

            <div class="mt-4">
              <div class="mb-2 text-xs font-semibold text-muted-foreground">
                {{ t('staticIp.renewModal.selectPlan') }}
              </div>
              <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <button
                  v-for="plan in renewModalPlans"
                  :key="plan.id"
                  type="button"
                  class="flex flex-col items-start rounded-xl border p-3 text-left transition-all"
                  :class="selectedRenewPlanId === plan.id
                    ? 'border-primary bg-primary/10 ring-1 ring-primary'
                    : 'bg-background hover:border-primary/40'"
                  @click="selectedRenewPlanId = plan.id"
                >
                  <div class="flex w-full items-center justify-between gap-2">
                    <span class="text-sm font-bold text-foreground">{{ plan.name }}</span>
                    <Badge variant="info" size="xs">
                      {{ t('staticIp.renewModal.durationDays', { days: plan.duration_days }) }}
                    </Badge>
                  </div>
                  <div class="mt-2 font-mono text-base font-extrabold text-primary tabular-nums">
                    {{ formatMoney(plan.price_amount, plan.currency) }}
                  </div>
                </button>
              </div>
            </div>

            <div
              v-if="selectedRenewPlan"
              class="mt-4 rounded-xl border bg-secondary/40 p-3.5 text-sm space-y-1.5"
            >
              <div class="flex items-center justify-between text-xs text-muted-foreground">
                <span>{{ t('staticIp.renewModal.unitPrice') }}</span>
                <span class="font-mono tabular-nums text-foreground">
                  {{ formatMoney(selectedRenewPlan.price_amount, selectedRenewPlan.currency) }}
                </span>
              </div>
              <div class="flex items-center justify-between text-xs text-muted-foreground">
                <span>{{ t('staticIp.renewModal.quantity') }}</span>
                <span class="font-mono tabular-nums text-foreground">{{ renewModalInstances.length }}</span>
              </div>
              <div class="flex items-center justify-between border-t pt-2">
                <span class="text-xs font-semibold text-foreground">{{ t('staticIp.renewModal.totalAmount') }}</span>
                <span class="font-mono text-base font-extrabold tabular-nums text-primary">
                  {{ formatMoney(renewTotalAmount, selectedRenewPlan.currency) }}
                </span>
              </div>
              <div class="text-right font-mono text-[11px] text-muted-foreground">
                {{
                  t('staticIp.renewModal.priceSummary', {
                    quantity: renewModalInstances.length,
                    unitPrice: formatMoney(selectedRenewPlan.price_amount, selectedRenewPlan.currency),
                    total: formatMoney(renewTotalAmount, selectedRenewPlan.currency),
                  })
                }}
              </div>
            </div>

            <div
              v-if="renewModalIsManual"
              class="mt-4 flex items-start gap-2 rounded-xl border border-warning/35 bg-warning/10 px-3 py-2 text-xs text-warning"
              data-testid="static-ip-renew-modal-manual-hint"
            >
              <Clock class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
              <span>{{ t('staticIp.renewModal.manualRenewalHint') }}</span>
            </div>

            <div class="mt-5 flex justify-end gap-2.5">
              <Button
                type="button"
                variant="outline"
                :disabled="renewSubmitting"
                @click="closeRenewModal"
              >
                {{ t('staticIp.renewModal.cancel') }}
              </Button>
              <Button
                type="button"
                class="font-bold"
                :disabled="!selectedRenewPlan || renewSubmitting"
                @click="submitRenewOrder"
              >
                {{ renewSubmitting ? t('staticIp.renewModal.submitting') : t('staticIp.renewModal.confirm') }}
              </Button>
            </div>
          </div>
        </div>
      </Transition>
    </Teleport>

    <dialog
      ref="resetPasswordDialogRef"
      aria-labelledby="reset-password-dialog-title"
      data-testid="static-ip-reset-password-dialog"
      class="static-ip-native-dialog m-auto w-[calc(100vw-2rem)] max-w-md rounded-2xl border bg-card p-6 text-foreground shadow-2xl max-h-[90vh] overflow-y-auto"
      @cancel="handleResetPasswordDialogCancel"
      @close="handleResetPasswordDialogClose"
    >
      <div v-if="resetPasswordTarget">
        <div class="flex items-start justify-between gap-3">
          <div>
            <h1 id="reset-password-dialog-title" class="text-lg font-bold text-foreground">
              {{ t('staticIp.resetPasswordModal.title') }}
            </h1>
            <p class="mt-1 text-xs text-muted-foreground">
              {{ t('staticIp.resetPasswordModal.subtitle') }}
            </p>
          </div>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            class="h-8 w-8 shrink-0"
            :disabled="resetPasswordSubmitting"
            :aria-label="t('staticIp.resetPasswordModal.cancel')"
            @click="closeResetPasswordModal"
          >
            <X class="h-4 w-4" aria-hidden="true" />
          </Button>
        </div>

        <Alert
          v-if="resetPasswordModalError"
          class="mt-4"
          variant="destructive"
          role="alert"
        >
          <AlertDescription>{{ resetPasswordModalError }}</AlertDescription>
        </Alert>

        <div class="mt-4 rounded-xl border bg-secondary/40 px-3.5 py-2.5 text-xs">
          <div class="font-semibold text-muted-foreground">
            {{ t('staticIp.resetPasswordModal.targetInstance') }}
          </div>
          <div class="mt-1 font-mono font-semibold text-foreground break-all">
            {{ resetPasswordTarget.exit_ip || resetPasswordTarget.host || resetPasswordTarget.external_instance_id }}
          </div>
          <div class="mt-0.5 text-muted-foreground">
            {{ cachedInstanceRegion(resetPasswordTarget) }}
          </div>
        </div>

        <div class="mt-3 flex items-start gap-2 rounded-xl border border-warning/35 bg-warning/10 px-3 py-2.5 text-xs text-warning">
          <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <span>{{ t('staticIp.resetPasswordModal.warning') }}</span>
        </div>

        <div class="mt-5 flex justify-end gap-2.5">
          <Button
            type="button"
            variant="outline"
            autofocus
            :disabled="resetPasswordSubmitting"
            @click="closeResetPasswordModal"
          >
            {{ t('staticIp.resetPasswordModal.cancel') }}
          </Button>
          <Button
            type="button"
            class="font-bold"
            :disabled="resetPasswordSubmitting"
            data-testid="static-ip-reset-password-confirm"
            @click="submitResetPassword"
          >
            {{ resetPasswordSubmitting ? t('staticIp.resetPasswordModal.submitting') : t('staticIp.resetPasswordModal.confirm') }}
          </Button>
        </div>
      </div>
    </dialog>

    <dialog
      ref="changeBandwidthDialogRef"
      closedby="any"
      aria-labelledby="change-bandwidth-dialog-title"
      data-testid="static-ip-change-bandwidth-dialog"
      class="static-ip-native-dialog m-auto w-[calc(100vw-2rem)] max-w-md rounded-2xl border bg-card p-6 text-foreground shadow-2xl max-h-[90vh] overflow-y-auto"
      @cancel="handleChangeBandwidthDialogCancel"
      @close="handleChangeBandwidthDialogClose"
      @pointerdown="handleChangeBandwidthPointerDown"
      @pointerup="handleChangeBandwidthPointerUp"
    >
      <div v-if="changeBandwidthTarget">
        <div class="flex items-start justify-between gap-3">
          <div>
            <h1 id="change-bandwidth-dialog-title" class="text-lg font-bold text-foreground">
              {{ t('staticIp.changeBandwidthModal.title') }}
            </h1>
            <p class="mt-1 text-xs text-muted-foreground">
              {{ t('staticIp.changeBandwidthModal.subtitle') }}
            </p>
          </div>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            class="h-8 w-8 shrink-0"
            :disabled="changeBandwidthSubmitting"
            :aria-label="t('staticIp.changeBandwidthModal.cancel')"
            @click="closeChangeBandwidthModal"
          >
            <X class="h-4 w-4" aria-hidden="true" />
          </Button>
        </div>

        <Alert
          v-if="changeBandwidthModalError"
          class="mt-4"
          variant="destructive"
          role="alert"
        >
          <AlertDescription>{{ changeBandwidthModalError }}</AlertDescription>
        </Alert>

        <div class="mt-4 rounded-xl border bg-secondary/40 px-3.5 py-2.5 text-xs space-y-1">
          <div class="flex items-center justify-between gap-2">
            <span class="font-semibold text-muted-foreground">
              {{ t('staticIp.changeBandwidthModal.targetInstance') }}
            </span>
            <Badge variant="info" size="xs" class="font-mono">
              {{ t('staticIp.changeBandwidthModal.currentBandwidth', { mbps: changeBandwidthTarget.mbps }) }}
            </Badge>
          </div>
          <div class="font-mono font-semibold text-foreground break-all">
            {{ changeBandwidthTarget.exit_ip || changeBandwidthTarget.host || changeBandwidthTarget.external_instance_id }}
          </div>
          <div class="text-muted-foreground">
            {{ cachedInstanceRegion(changeBandwidthTarget) }}
          </div>
        </div>

        <div class="mt-4">
          <div class="mb-2 text-xs font-semibold text-muted-foreground">
            {{ t('staticIp.changeBandwidthModal.selectTarget') }}
          </div>
          <div
            v-if="changeBandwidthOptions.length > 0"
            class="grid grid-cols-2 gap-2 sm:grid-cols-3"
          >
            <button
              v-for="mbps in changeBandwidthOptions"
              :key="mbps"
              type="button"
              :data-testid="`static-ip-bw-option-${mbps}`"
              :aria-pressed="selectedTargetMbps === mbps"
              class="flex flex-col items-center justify-center rounded-xl border px-3 py-2.5 text-center transition-all cursor-pointer"
              :class="selectedTargetMbps === mbps
                ? 'border-primary bg-primary/10 ring-1 ring-primary text-foreground'
                : 'bg-background text-muted-foreground hover:border-primary/40 hover:text-foreground'"
              :disabled="changeBandwidthSubmitting"
              @click="selectBandwidthTarget(mbps)"
            >
              <span class="font-mono text-sm font-bold text-foreground">{{ mbps }} Mbps</span>
              <span class="mt-0.5 text-[11px] text-muted-foreground">
                +{{ mbps - changeBandwidthTarget.mbps }} Mbps
              </span>
            </button>
          </div>
          <div
            v-else
            class="rounded-xl border border-dashed px-3 py-3 text-center text-xs text-muted-foreground"
          >
            {{ t('staticIp.changeBandwidthModal.noOptions') }}
          </div>
        </div>

        <div
          v-if="changeBandwidthQuoteLoading"
          class="mt-4 rounded-xl border bg-secondary/40 px-3.5 py-3 text-xs text-muted-foreground"
          data-testid="static-ip-bw-quote-loading"
        >
          {{ t('staticIp.changeBandwidthModal.quoting') }}
        </div>

        <div
          v-else-if="changeBandwidthQuote"
          class="mt-4 rounded-xl border bg-secondary/40 p-3.5 text-sm space-y-1.5"
          data-testid="static-ip-bw-quote-summary"
        >
          <div class="flex items-center justify-between text-xs text-muted-foreground">
            <span>{{ t('staticIp.changeBandwidthModal.bandwidthChange') }}</span>
            <span class="font-mono font-semibold text-foreground">
              {{ changeBandwidthQuote.current_mbps }} → {{ changeBandwidthQuote.target_mbps }} Mbps
            </span>
          </div>
          <div class="flex items-center justify-between text-xs text-muted-foreground">
            <span>{{ t('staticIp.changeBandwidthModal.remainingDays') }}</span>
            <span class="font-mono tabular-nums text-foreground">
              {{ t('staticIp.changeBandwidthModal.daysValue', { days: changeBandwidthQuote.remaining_days }) }}
            </span>
          </div>
          <div class="flex items-center justify-between border-t pt-2">
            <span class="text-xs font-semibold text-foreground">{{ t('staticIp.changeBandwidthModal.totalAmount') }}</span>
            <span
              class="font-mono text-base font-extrabold tabular-nums text-primary"
              data-testid="static-ip-bw-quote-price"
            >
              {{ formatMoney(changeBandwidthQuote.price_amount, changeBandwidthQuote.currency) }}
            </span>
          </div>
        </div>

        <div class="mt-5 flex justify-end gap-2.5">
          <Button
            type="button"
            variant="outline"
            autofocus
            :disabled="changeBandwidthSubmitting"
            @click="closeChangeBandwidthModal"
          >
            {{ t('staticIp.changeBandwidthModal.cancel') }}
          </Button>
          <Button
            type="button"
            class="font-bold"
            :disabled="!changeBandwidthQuote || changeBandwidthQuoteLoading || changeBandwidthSubmitting"
            data-testid="static-ip-bw-confirm"
            @click="submitChangeBandwidthOrder"
          >
            {{ changeBandwidthSubmitting ? t('staticIp.changeBandwidthModal.submitting') : t('staticIp.changeBandwidthModal.confirm') }}
          </Button>
        </div>
      </div>
    </dialog>

    <StaticIPClientGuideDialog ref="clientGuideDialogRef" />
  </div>
</template>

<script lang="ts">
export interface StaticIPExtendedCapabilities {
  supports_catalog_sync?: boolean
  supports_renew?: boolean
  supports_change_password?: boolean
  supports_custom_password?: boolean
  supports_change_bandwidth?: boolean
  supports_replace_ip?: boolean
  supports_per_ip_whitelist?: boolean
  supports_ip_whitelist?: boolean
  supports_live_quote?: boolean
  supports_live_stock?: boolean
  supports_expired_renew?: boolean
  max_renew_batch_size?: number
  supports_upstream_refund?: boolean
  supports_change_protocol?: boolean
  supports_auth_mode_switch?: boolean
  renew_cutoff_minutes?: number
  renew_scope?: string
}

export interface StaticIPPanelInstanceLike {
  id: number
  source_type?: string | null
  manual_template_id?: number | null
  has_custom_renew_plans?: boolean | null
  status?: string | null
  mbps?: number | null
  can_renew?: boolean
  can_change_bandwidth?: boolean
  bandwidth_step_mbps?: number | null
  bandwidth_options?: number[] | null
  expire_at?: string | null
  renew_cutoff_at?: string | null
  pending_operation_id?: number | null
  pending_operation_status?: string | null
  pending_operation_order_no?: string | null
  renew_plans?: Array<{ id: number }> | null
  capabilities?: StaticIPExtendedCapabilities | null
}

export interface StaticIPRenewCutoffStatus {
  state: 'none' | 'open' | 'warning' | 'closed'
  cutoffAtIso: string | null
  remainingMs: number
  hours: number
  minutes: number
}

export interface StaticIPSummaryCounts {
  total: number
  active: number
  expiringSoon: number
  expired: number
}

export function normalizeStaticIPSummaryCounts(
  raw: {
    total?: unknown
    active?: unknown
    expiring_soon?: unknown
    expired?: unknown
  } | null | undefined,
): StaticIPSummaryCounts {
  const toNonNegInt = (value: unknown) => {
    const n = Number(value)
    return Number.isFinite(n) && n > 0 ? Math.trunc(n) : 0
  }
  return {
    total: toNonNegInt(raw?.total),
    active: toNonNegInt(raw?.active),
    expiringSoon: toNonNegInt(raw?.expiring_soon),
    expired: toNonNegInt(raw?.expired),
  }
}

export interface StaticIPInstanceActions {
  canSync: boolean
  canRenew: boolean
  canChangePassword: boolean
  canCustomPassword: boolean
  canManageWhitelist: boolean
  canChangeBandwidth: boolean
  canReplaceIp: boolean
  visibleCapabilityKeys: string[]
}

const RENEW_CUTOFF_WARNING_WINDOW_MS = 24 * 60 * 60 * 1000

export function resolveRenewCutoffStatus(
  inst: Pick<StaticIPPanelInstanceLike, 'expire_at' | 'renew_cutoff_at' | 'capabilities'> | null | undefined,
  nowMs: number = Date.now(),
): StaticIPRenewCutoffStatus {
  if (!inst) {
    return { state: 'none', cutoffAtIso: null, remainingMs: 0, hours: 0, minutes: 0 }
  }

  let cutoffMs: number | null = null
  const directRaw = String(inst.renew_cutoff_at ?? '').trim()
  if (directRaw) {
    const parsed = Date.parse(directRaw)
    if (!Number.isNaN(parsed)) {
      cutoffMs = parsed
    }
  }

  if (cutoffMs === null) {
    const expireRaw = String(inst.expire_at ?? '').trim()
    const cutoffMinutes = Math.trunc(Number(inst.capabilities?.renew_cutoff_minutes ?? 0))
    if (expireRaw && cutoffMinutes > 0) {
      const expireMs = Date.parse(expireRaw)
      if (!Number.isNaN(expireMs)) {
        cutoffMs = expireMs - cutoffMinutes * 60_000
      }
    }
  }

  if (cutoffMs === null) {
    return { state: 'none', cutoffAtIso: null, remainingMs: 0, hours: 0, minutes: 0 }
  }

  const cutoffAtIso = new Date(cutoffMs).toISOString()
  const remainingMs = cutoffMs - nowMs
  if (remainingMs <= 0) {
    return { state: 'closed', cutoffAtIso, remainingMs: 0, hours: 0, minutes: 0 }
  }

  const totalMinutes = Math.max(1, Math.ceil(remainingMs / 60_000))
  const hours = Math.floor(totalMinutes / 60)
  const minutes = totalMinutes % 60
  const state = remainingMs <= RENEW_CUTOFF_WARNING_WINDOW_MS ? 'warning' : 'open'
  return { state, cutoffAtIso, remainingMs, hours, minutes }
}

export function resolveInstanceActions(
  inst: StaticIPPanelInstanceLike | null | undefined,
  nowMs: number = Date.now(),
): StaticIPInstanceActions {
  if (!inst) {
    return {
      canSync: false,
      canRenew: false,
      canChangePassword: false,
      canCustomPassword: false,
      canManageWhitelist: false,
      canChangeBandwidth: false,
      canReplaceIp: false,
      visibleCapabilityKeys: [],
    }
  }

  const caps = inst.capabilities ?? {}
  const cutoff = resolveRenewCutoffStatus(inst, nowMs)
  const isManual = String(inst.source_type ?? '').trim().toLowerCase() === 'manual'
  const status = String(inst.status ?? '').trim()
  const isReleased = status === 'released'
  const pendingOpId = inst.pending_operation_id
  const pendingOpStatus = String(inst.pending_operation_status ?? '').trim().toLowerCase()
  const hasPendingOperation =
    pendingOpId !== undefined && pendingOpId !== null
      ? Number(pendingOpId) > 0
      : pendingOpStatus === 'pending' || pendingOpStatus === 'paid'
  const blocksExpiredRenew = isManual || caps.supports_expired_renew === false
  const statusRenewable = status !== 'failed'
    && !isReleased
    && !(status === 'expired' && blocksExpiredRenew)
  const statusPasswordResettable = status === 'active' || status === 'expiring_soon'
  const expireRaw = String(inst.expire_at ?? '').trim()
  const expireMs = expireRaw ? Date.parse(expireRaw) : Number.NaN
  const notExpiredByClock = Number.isNaN(expireMs) || expireMs > nowMs
  const notExpiredForRenew = !blocksExpiredRenew || notExpiredByClock

  const canSync = !isReleased && !isManual
  const canRenew = Boolean(
    !hasPendingOperation
    && inst.can_renew
    && caps.supports_renew
    && statusRenewable
    && notExpiredForRenew
    && Array.isArray(inst.renew_plans)
    && inst.renew_plans.length > 0
    && cutoff.state !== 'closed',
  )
  const canChangePassword = Boolean(
    !isManual
    && caps.supports_change_password
    && statusPasswordResettable
    && notExpiredByClock,
  )
  const canCustomPassword = Boolean(!isManual && caps.supports_custom_password)
  const canManageWhitelist = Boolean(!isManual && (caps.supports_per_ip_whitelist || caps.supports_ip_whitelist))
  const canChangeBandwidth = Boolean(
    !isManual
    && caps.supports_change_bandwidth
    && statusPasswordResettable
    && notExpiredByClock
    && inst.can_change_bandwidth !== false,
  )
  const canReplaceIp = Boolean(!isManual && caps.supports_replace_ip)

  const visibleCapabilityKeys: string[] = []
  if (caps.supports_renew && (!isManual || (Array.isArray(inst.renew_plans) && inst.renew_plans.length > 0))) {
    visibleCapabilityKeys.push('supports_renew')
  }
  if (!isManual && caps.supports_change_password) visibleCapabilityKeys.push('supports_change_password')
  if (canCustomPassword) visibleCapabilityKeys.push('supports_custom_password')
  if (!isManual && caps.supports_change_bandwidth) visibleCapabilityKeys.push('supports_change_bandwidth')
  if (canReplaceIp) visibleCapabilityKeys.push('supports_replace_ip')
  if (canManageWhitelist) visibleCapabilityKeys.push('supports_per_ip_whitelist')

  return {
    canSync,
    canRenew,
    canChangePassword,
    canCustomPassword,
    canManageWhitelist,
    canChangeBandwidth,
    canReplaceIp,
    visibleCapabilityKeys,
  }
}

export function resolveBandwidthTargetOptions(
  inst: Pick<StaticIPPanelInstanceLike, 'mbps' | 'bandwidth_step_mbps' | 'bandwidth_options'> | null | undefined,
): number[] {
  if (!inst) return []
  const currentMbps = Math.trunc(Number(inst.mbps ?? 0))
  if (Array.isArray(inst.bandwidth_options) && inst.bandwidth_options.length > 0) {
    const valid = new Set<number>()
    for (const raw of inst.bandwidth_options) {
      const value = Math.trunc(Number(raw))
      if (Number.isFinite(value) && value > currentMbps) {
        valid.add(value)
      }
    }
    return Array.from(valid).sort((a, b) => a - b)
  }
  if (currentMbps <= 0) return []
  const rawStep = Math.trunc(Number(inst.bandwidth_step_mbps ?? 0))
  const step = rawStep > 0 ? rawStep : 5
  return [currentMbps + step, currentMbps + step * 2, currentMbps + step * 3, currentMbps + step * 4]
}

export function resolveStaticIPBatchBarClass(template?: string | null): string {
  if (template === 'vault') return 'bottom-[calc(env(safe-area-inset-bottom,0px)+1rem)] z-[45] lg:bottom-4'
  return 'bottom-[calc(3.5rem+env(safe-area-inset-bottom,0px)+0.75rem)] z-[45] lg:bottom-4 lg:z-40'
}

export function resolveStaticIPPanelBottomPaddingClass(template?: string | null, hasSelection = false): string {
  if (!hasSelection) {
    if (template === 'vault') return ''
    return 'pb-[calc(4.5rem+env(safe-area-inset-bottom,0px))] lg:pb-0'
  }
  if (template === 'vault') return 'pb-[calc(6.5rem+env(safe-area-inset-bottom,0px))] lg:pb-24'
  return 'pb-[calc(9.5rem+env(safe-area-inset-bottom,0px))] lg:pb-24'
}
</script>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  AlertTriangle,
  BookOpen,
  Check,
  ChevronDown,
  ChevronUp,
  Clock,
  Copy,
  Download,
  Eye,
  EyeOff,
  FileSpreadsheet,
  Gauge,
  Globe,
  KeyRound,
  MapPin,
  Pencil,
  RefreshCw,
  RotateCw,
  Search,
  StickyNote,
  X,
} from 'lucide-vue-next'
import { staticIPAPI, updateUserStaticIPNote, userOrderAPI, type StaticIPRenewPlanData } from '../api'
import { getActiveTemplate } from '../templates/registry'
import type { StaticIPBandwidthChangeQuoteData, StaticIPInstanceViewData } from '../api/staticIp'
import { pageAlertToneClass, pageAlertVariant, type PageAlert } from '../utils/alerts'
import { copyText } from '../utils/clipboard'
import { debounceAsync } from '../utils/debounce'
import {
  STATIC_IP_NOTE_MAX_LENGTH,
  calculateRenewTotalAmount,
  countUnicodeRunes,
  createStaticIPPostPaymentPoller,
  downloadTextFile,
  evaluateStaticIPPostPaymentPoll,
  formatBatchProxyText,
  formatExpiryCountdown,
  formatProxyString,
  formatStaticIPHostPort,
  formatStaticIPRegion,
  formatStaticIPsCSV,
  getAvailableStaticIPPorts,
  getStaticIPStatusVariant,
  hasStaticIPCredentials,
  isManualStaticIP,
  isProxyFormatProtocolMismatch,
  isStaticIPReleased,
  maskProxyString,
  normalizeStaticIPNoteInput,
  resolveBatchRenewEligibility,
  resolveInstanceProxyFormat,
  resolveSingleRenewPlans,
  resolveStaticIPPendingOperationState,
  resolveStaticIPPostPaymentTimeoutState,
  resolveStaticIPRenewCutoffHours,
  resolveStaticIPRenewDisabledReason,
  selectBatchRenewableGroup,
  type ProxyCopyFormatMode,
  type StaticIPBadgeVariant,
  type StaticIPPostPaymentBannerState,
} from '../utils/staticIp'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import EmptyState from './EmptyState.vue'
import PaginationNav from './PaginationNav.vue'
import StaticIPClientGuideDialog from './StaticIPClientGuideDialog.vue'
import StaticIPCredentialFields from './StaticIPCredentialFields.vue'
import PanelHeading from './shared/PanelHeading.vue'

type PrimaryStatusTab = '' | 'active' | 'expiring_soon' | 'expired'

interface StatusTabDescriptor {
  status: PrimaryStatusTab
  labelKey: string
  countKey: keyof StaticIPSummaryCounts
  dotClass: string
}

const PRIMARY_STATUS_TABS: readonly StatusTabDescriptor[] = [
  { status: '', labelKey: 'staticIp.stats.total', countKey: 'total', dotClass: 'bg-primary' },
  { status: 'active', labelKey: 'staticIp.stats.active', countKey: 'active', dotClass: 'bg-success' },
  { status: 'expiring_soon', labelKey: 'staticIp.stats.expiringSoon', countKey: 'expiringSoon', dotClass: 'bg-warning' },
  { status: 'expired', labelKey: 'staticIp.stats.expired', countKey: 'expired', dotClass: 'bg-destructive' },
]

const route = useRoute()
const router = useRouter()
const { t, locale } = useI18n()
const activeTemplate = computed(() => getActiveTemplate())
const batchBarPositionClass = computed(() => resolveStaticIPBatchBarClass(activeTemplate.value))
const panelBottomPaddingClass = computed(() =>
  resolveStaticIPPanelBottomPaddingClass(activeTemplate.value, selectedIds.value.length > 0),
)
const postPaymentStatus = ref<StaticIPPostPaymentBannerState>(null)
const postPaymentOrderNo = ref('')
let postPaymentPoller: ReturnType<typeof createStaticIPPostPaymentPoller> | null = null

const postPaymentBannerText = computed(() => {
  if (postPaymentStatus.value === 'manual_awaiting_fulfillment') {
    return t('staticIp.messages.postPaymentManualAwaiting')
  }
  if (postPaymentStatus.value === 'syncing') {
    return t('staticIp.messages.postPaymentSyncing')
  }
  return t('staticIp.messages.postPaymentSynced')
})

const postPaymentBannerClass = computed(() => {
  if (postPaymentStatus.value === 'manual_awaiting_fulfillment') {
    return 'border-amber-300/70 bg-amber-50/70 text-amber-900 dark:border-amber-800/70 dark:bg-amber-950/35 dark:text-amber-200'
  }
  return 'border-emerald-300/70 bg-emerald-50/70 text-emerald-900 dark:border-emerald-800/70 dark:bg-emerald-950/35 dark:text-emerald-200'
})

const loading = ref(true)
const instances = ref<StaticIPInstanceViewData[]>([])
const pagination = ref({ page: 1, page_size: 20, total: 0, total_page: 1 })
const summaryCounts = ref<StaticIPSummaryCounts>({ total: 0, active: 0, expiringSoon: 0, expired: 0 })
const summaryLoaded = ref(false)
const filters = reactive({ keyword: '', status: '' })
const panelAlert = ref<PageAlert | null>(null)
const selectedFormatMode = ref<ProxyCopyFormatMode>('auto')
const revealedPasswords = ref<Record<number, boolean>>({})
const expandedIds = ref<Record<number, boolean>>({})
const syncingIds = ref<Record<number, boolean>>({})
const resettingPasswordIds = ref<Record<number, boolean>>({})
const cancelingOrderNos = ref<Record<string, boolean>>({})
const copiedId = ref<number | null>(null)
const batchCopiedCount = ref(0)
const copyLiveAnnouncement = ref('')
const selectedIds = ref<number[]>([])
const nowMs = ref(Date.now())

const editingNoteId = ref<number | null>(null)
const noteDraft = ref('')
const savingNote = ref(false)
const noteError = ref('')
const noteInputEl = ref<HTMLInputElement | null>(null)
const noteDraftRuneCount = computed(() => countUnicodeRunes(noteDraft.value))

let copiedTimer: ReturnType<typeof setTimeout> | null = null
let batchCopyTimer: ReturnType<typeof setTimeout> | null = null
let countdownTimer: ReturnType<typeof setInterval> | null = null
let lastCopyAnnouncement = ''

const clientGuideDialogRef = ref<InstanceType<typeof StaticIPClientGuideDialog> | null>(null)

const showRenewModal = ref(false)
const renewModalInstances = ref<StaticIPInstanceViewData[]>([])
const renewModalPlans = ref<StaticIPRenewPlanData[]>([])
const selectedRenewPlanId = ref<number | null>(null)
const renewSubmitting = ref(false)
const renewModalError = ref('')

const resetPasswordDialogRef = ref<HTMLDialogElement | null>(null)
const resetPasswordTarget = ref<StaticIPInstanceViewData | null>(null)
const resetPasswordSubmitting = ref(false)
const resetPasswordModalError = ref('')

const changeBandwidthDialogRef = ref<HTMLDialogElement | null>(null)
const changeBandwidthTarget = ref<StaticIPInstanceViewData | null>(null)
const selectedTargetMbps = ref<number | null>(null)
const changeBandwidthQuote = ref<StaticIPBandwidthChangeQuoteData | null>(null)
const changeBandwidthQuoteLoading = ref(false)
const changeBandwidthSubmitting = ref(false)
const changeBandwidthModalError = ref('')
let changeBandwidthQuoteSeq = 0
let changeBandwidthPressedOutside = false

const statusOptions = computed(() => [
  { value: '', label: t('staticIp.status.all') },
  { value: 'active', label: t('staticIp.status.active') },
  { value: 'expiring_soon', label: t('staticIp.status.expiring_soon') },
  { value: 'expired', label: t('staticIp.status.expired') },
  { value: 'provisioning', label: t('staticIp.status.provisioning') },
  { value: 'failed', label: t('staticIp.status.failed') },
  { value: 'released', label: t('staticIp.status.released') },
])

const formatOptions = computed<Array<{ value: ProxyCopyFormatMode; label: string }>>(() => [
  { value: 'auto', label: t('staticIp.formats.auto') },
  { value: 'colon', label: t('staticIp.formats.colon') },
  { value: 'http', label: t('staticIp.formats.http') },
  { value: 'socks5', label: t('staticIp.formats.socks5') },
])

const selectedFormatLabel = computed(
  () => formatOptions.value.find((opt) => opt.value === selectedFormatMode.value)?.label ?? selectedFormatMode.value,
)

const hasActiveFilters = computed(() => Boolean(filters.keyword.trim() || filters.status))

const headerSummaryText = computed(() => {
  if (pagination.value.total_page > 1) {
    return t('staticIp.totalSummary', {
      total: pagination.value.total,
      page: pagination.value.page,
      totalPage: pagination.value.total_page,
    })
  }
  return t('staticIp.delivery.itemCount', { count: pagination.value.total })
})

const isSelectablePanelInstance = (inst: StaticIPInstanceViewData) =>
  hasStaticIPCredentials(inst) || canRenewPanelInstance(inst)

const selectablePageInstances = computed(() => instances.value.filter((i) => isSelectablePanelInstance(i)))

const renewablePageInstances = computed(() => instances.value.filter((i) => canRenewPanelInstance(i)))

const batchRenewablePageInstances = computed(() =>
  selectBatchRenewableGroup(renewablePageInstances.value, selectedInstances.value),
)

const selectedInstances = computed(() => {
  const idSet = new Set(selectedIds.value)
  return instances.value.filter((inst) => idSet.has(inst.id))
})

const selectedCredentialedInstances = computed(() =>
  selectedInstances.value.filter((inst) => hasStaticIPCredentials(inst)),
)

const batchEligibility = computed(() =>
  resolveBatchRenewEligibility(
    selectedInstances.value.map((inst) => ({
      ...inst,
      can_renew: canRenewPanelInstance(inst),
    })),
  ),
)

const batchIneligibleReasonText = computed(() => {
  if (batchEligibility.value.eligible || !batchEligibility.value.reason) return ''
  return t(`staticIp.batch.reasons.${batchEligibility.value.reason}`, {
    max: batchEligibility.value.maxBatchSize ?? 0,
  })
})

const selectedRenewPlan = computed(
  () => renewModalPlans.value.find((p) => p.id === selectedRenewPlanId.value) || null,
)

const renewTotalAmount = computed(() => {
  if (!selectedRenewPlan.value) return '0.00'
  return calculateRenewTotalAmount(selectedRenewPlan.value.price_amount, renewModalInstances.value.length)
})

const renewModalIsManual = computed(
  () => renewModalInstances.value.length > 0 && isManualStaticIP(renewModalInstances.value[0]),
)

const changeBandwidthOptions = computed(() => resolveBandwidthTargetOptions(changeBandwidthTarget.value))

const refreshSummaryFromUnfilteredPage = () => {
  summaryCounts.value = {
    total: pagination.value.total,
    active: instances.value.filter((i) => i.status === 'active').length,
    expiringSoon: instances.value.filter((i) => i.status === 'expiring_soon').length,
    expired: instances.value.filter((i) => i.status === 'expired').length,
  }
}

const loadSummary = async (): Promise<boolean> => {
  try {
    const response = await staticIPAPI.summary()
    if (response.data.data) {
      summaryCounts.value = normalizeStaticIPSummaryCounts(response.data.data)
      summaryLoaded.value = true
      return true
    }
    return false
  } catch (err) {
    console.error('Failed to load static IP summary', err)
    return false
  }
}

const loadInstances = async (page = 1, includeSummary = false, silent = false): Promise<boolean> => {
  if (!silent) {
    loading.value = true
    panelAlert.value = null
  }
  const isUnfiltered = !filters.status && !filters.keyword.trim()
  const summaryPromise = includeSummary ? loadSummary() : null
  try {
    const response = await staticIPAPI.list({
      page,
      page_size: pagination.value.page_size,
      status: filters.status || undefined,
      keyword: filters.keyword.trim() || undefined,
    })
    instances.value = Array.isArray(response.data.data) ? response.data.data : []
    if (response.data.pagination) {
      pagination.value = response.data.pagination
    }
    if (summaryPromise) {
      const ok = await summaryPromise
      if (!ok && !summaryLoaded.value && isUnfiltered) {
        refreshSummaryFromUnfilteredPage()
      }
    } else if (!summaryLoaded.value && isUnfiltered) {
      refreshSummaryFromUnfilteredPage()
    }
    const validIds = new Set(instances.value.map((item) => item.id))
    selectedIds.value = selectedIds.value.filter((id) => validIds.has(id))
    if (editingNoteId.value !== null && !validIds.has(editingNoteId.value)) {
      editingNoteId.value = null
      noteDraft.value = ''
      noteError.value = ''
    }
    return true
  } catch (err: any) {
    if (!silent) {
      instances.value = []
      panelAlert.value = {
        level: 'error',
        message: err?.message || t('staticIp.messages.loadFailed'),
      }
    }
    return false
  } finally {
    loading.value = false
  }
}

const debouncedLoadInstances = debounceAsync(loadInstances, 300)

const handleKeywordInput = () => debouncedLoadInstances(1)
const applyFilters = () => {
  debouncedLoadInstances.cancel()
  loadInstances(1)
}
const refreshCurrentPage = () => loadInstances(pagination.value.page, true)

const clearKeyword = () => {
  filters.keyword = ''
  debouncedLoadInstances.cancel()
  loadInstances(1)
}

const selectStatusTab = (status: PrimaryStatusTab) => {
  if (filters.status === status) return
  filters.status = status
  selectedIds.value = []
  debouncedLoadInstances.cancel()
  loadInstances(1)
}

const resetFilters = () => {
  filters.keyword = ''
  filters.status = ''
  selectedIds.value = []
  debouncedLoadInstances.cancel()
  loadInstances(1, true)
}

const statusProxy = computed({
  get: () => filters.status || 'all',
  set: (value: string) => {
    const next = value === 'all' ? '' : value
    if (filters.status === next) return
    filters.status = next
    selectedIds.value = []
    debouncedLoadInstances.cancel()
    loadInstances(1)
  },
})

const changePage = (page: number) => {
  if (page < 1 || page > pagination.value.total_page) return
  selectedIds.value = []
  debouncedLoadInstances(page)
}

const isSelected = (id: number) => selectedIds.value.includes(id)

const toggleSelection = (id: number, checked: boolean) => {
  if (checked) {
    if (!selectedIds.value.includes(id)) {
      selectedIds.value = [...selectedIds.value, id]
    }
  } else {
    selectedIds.value = selectedIds.value.filter((item) => item !== id)
  }
}

const selectAllSelectableOnPage = () => {
  const candidates = selectablePageInstances.value
  if (candidates.length === 0) return
  selectedIds.value = candidates.map((inst) => inst.id)
}

const selectAllSameConnectionRenewable = () => {
  const candidates = renewablePageInstances.value
  if (candidates.length === 0) return
  selectedIds.value = selectBatchRenewableGroup(candidates, selectedInstances.value)
}

const clearSelection = () => {
  selectedIds.value = []
}

const announceCopyStatus = (message: string) => {
  const next = message === lastCopyAnnouncement ? `${message}\u00A0` : message
  lastCopyAnnouncement = next
  copyLiveAnnouncement.value = next
}

const formatExportTimestamp = () => {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`
}

const handleBatchCopy = async () => {
  const items = selectedCredentialedInstances.value
  const text = formatBatchProxyText(items, selectedFormatMode.value)
  if (!text) return
  panelAlert.value = null
  try {
    await copyText(text)
    const count = text.split('\n').length
    batchCopiedCount.value = count
    announceCopyStatus(t('staticIp.actions.batchCopied', { count }))
    if (batchCopyTimer) clearTimeout(batchCopyTimer)
    batchCopyTimer = setTimeout(() => {
      batchCopiedCount.value = 0
      copyLiveAnnouncement.value = ''
    }, 1800)
  } catch {
    const message = t('staticIp.messages.copyFailed')
    announceCopyStatus(message)
    panelAlert.value = { level: 'error', message }
  }
}

const handleBatchExportTxt = () => {
  const items = selectedCredentialedInstances.value
  const content = formatBatchProxyText(items, selectedFormatMode.value)
  if (!content) return
  const count = content.split('\n').length
  const ok = downloadTextFile(
    `static-ips-${formatExportTimestamp()}.txt`,
    content,
    'text/plain;charset=utf-8',
  )
  if (ok) {
    const message = t('staticIp.messages.exportSuccess', { count })
    announceCopyStatus(message)
    panelAlert.value = { level: 'success', message }
  } else {
    const message = t('staticIp.messages.exportFailed')
    announceCopyStatus(message)
    panelAlert.value = { level: 'error', message }
  }
}

const handleBatchExportCsv = () => {
  const items = selectedCredentialedInstances.value
  if (items.length === 0) return
  const content = formatStaticIPsCSV(items, selectedFormatMode.value, {
    instanceId: t('staticIp.fields.externalId'),
    userNote: t('staticIp.fields.userNote'),
    location: t('staticIp.fields.region'),
    protocol: t('staticIp.fields.protocol'),
    host: t('staticIp.fields.host'),
    exitIp: t('staticIp.fields.exitIp'),
    port: t('staticIp.fields.port'),
    username: t('staticIp.fields.username'),
    password: t('staticIp.fields.password'),
    proxyUri: t('staticIp.fields.proxyUri'),
    status: t('staticIp.fields.status'),
    expireAt: t('staticIp.fields.expireAt'),
  }, locale.value)
  const ok = downloadTextFile(
    `static-ips-${formatExportTimestamp()}.csv`,
    content,
    'text/csv;charset=utf-8',
  )
  if (ok) {
    const message = t('staticIp.messages.exportSuccess', { count: items.length })
    announceCopyStatus(message)
    panelAlert.value = { level: 'success', message }
  } else {
    const message = t('staticIp.messages.exportFailed')
    announceCopyStatus(message)
    panelAlert.value = { level: 'error', message }
  }
}

const handleFieldCopyError = (message: string) => {
  panelAlert.value = { level: 'error', message }
}

const openClientGuideModal = (inst: StaticIPInstanceViewData) => {
  void clientGuideDialogRef.value?.open(inst)
}

const isRenewUrgent = (inst: StaticIPInstanceViewData) =>
  inst.status === 'expiring_soon' || inst.status === 'expired'

const statusLabel = (status?: string) => {
  if (!status) return '-'
  const key = `staticIp.status.${status}`
  const translated = t(key)
  return translated === key ? status : translated
}

const hostPortText = (inst: StaticIPInstanceViewData) => formatStaticIPHostPort(inst)
const instanceRegionMap = computed(() => {
  const map = new Map<number, string>()
  for (const inst of instances.value) {
    map.set(inst.id, formatStaticIPRegion(inst, locale.value))
  }
  return map
})
const cachedInstanceRegion = (inst: StaticIPInstanceViewData) =>
  instanceRegionMap.value.get(inst.id) ?? formatStaticIPRegion(inst, locale.value)

const availableInstancePorts = (inst: StaticIPInstanceViewData) => getAvailableStaticIPPorts(inst.ports)

const formatDate = (raw?: string | null) => {
  if (!raw) return '-'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString()
}

const formatCompactDate = (raw?: string | null) => {
  if (!raw) return '-'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString(undefined, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

const formatMoney = (amount?: string, currency?: string) => {
  if (!amount) return '-'
  return currency ? `${amount} ${currency}` : amount
}

const countdownVariant = (expireAt?: string | null): StaticIPBadgeVariant => {
  const cd = formatExpiryCountdown(expireAt, nowMs.value)
  if (cd.state === 'expired') return 'danger'
  if (cd.state === 'expiring_soon') return 'warning'
  if (cd.state === 'active') return 'success'
  return 'neutral'
}

const countdownLabel = (expireAt?: string | null) => {
  const cd = formatExpiryCountdown(expireAt, nowMs.value)
  if (cd.state === 'expired') return t('staticIp.countdown.expired')
  if (cd.state === 'unknown') return t('staticIp.countdown.unknown')
  if (cd.days > 0) return t('staticIp.countdown.daysHours', { days: cd.days, hours: cd.hours })
  if (cd.hours > 0) return t('staticIp.countdown.hoursMinutes', { hours: cd.hours, minutes: cd.minutes })
  return t('staticIp.countdown.minutes', { minutes: Math.max(1, cd.minutes) })
}

const togglePassword = (id: number) => {
  revealedPasswords.value = {
    ...revealedPasswords.value,
    [id]: !revealedPasswords.value[id],
  }
}

const toggleDetails = (id: number) => {
  expandedIds.value = {
    ...expandedIds.value,
    [id]: !expandedIds.value[id],
  }
}

const resolvedFormatFor = (inst: StaticIPInstanceViewData) =>
  resolveInstanceProxyFormat(selectedFormatMode.value, inst.protocol)

const hasProxyString = (inst: StaticIPInstanceViewData) =>
  !isStaticIPReleased(inst.status) && Boolean(formatProxyString(inst, resolvedFormatFor(inst)))

const displayProxyString = (inst: StaticIPInstanceViewData) => {
  const format = resolvedFormatFor(inst)
  if (revealedPasswords.value[inst.id]) {
    return formatProxyString(inst, format)
  }
  return maskProxyString(inst, format)
}

const renewCutoffStatus = (inst: StaticIPInstanceViewData) =>
  resolveRenewCutoffStatus(inst, nowMs.value)

const pendingOpState = (inst: StaticIPInstanceViewData) =>
  resolveStaticIPPendingOperationState(inst)

const renewDisabledReasonFor = (inst: StaticIPInstanceViewData) =>
  resolveStaticIPRenewDisabledReason(inst, nowMs.value)

const showDisabledRenewButton = (inst: StaticIPInstanceViewData) => {
  const reason = renewDisabledReasonFor(inst)
  return reason === 'renew_cutoff_passed' || reason === 'instance_expired'
}

const renewDisabledReasonLabel = (inst: StaticIPInstanceViewData) => {
  const reason = renewDisabledReasonFor(inst)
  if (reason === 'renew_cutoff_passed') {
    const cutoffHours = resolveStaticIPRenewCutoffHours(inst)
    if (isManualStaticIP(inst) && cutoffHours > 0) {
      return t('staticIp.renewDisabled.cutoffPassedHours', { hours: cutoffHours })
    }
    return t('staticIp.renewCutoff.closedBadge')
  }
  if (reason === 'instance_expired') {
    return t('staticIp.renewDisabled.instanceExpired')
  }
  return t('staticIp.batch.nonRenewable')
}

const renewCutoffClosedHintText = (inst: StaticIPInstanceViewData) => {
  if (isManualStaticIP(inst)) {
    const cutoffHours = resolveStaticIPRenewCutoffHours(inst)
    if (cutoffHours > 0) {
      return t('staticIp.renewCutoff.manualClosedHintHours', { hours: cutoffHours })
    }
    return t('staticIp.renewCutoff.manualClosedHint')
  }
  return t('staticIp.renewCutoff.closedHint')
}

const canSyncPanelInstance = (inst: StaticIPInstanceViewData) =>
  resolveInstanceActions(inst, nowMs.value).canSync

const canRenewPanelInstance = (inst: StaticIPInstanceViewData) =>
  resolveInstanceActions(inst, nowMs.value).canRenew

const canChangePasswordPanelInstance = (inst: StaticIPInstanceViewData) =>
  resolveInstanceActions(inst, nowMs.value).canChangePassword

const canChangeBandwidthPanelInstance = (inst: StaticIPInstanceViewData) =>
  resolveInstanceActions(inst, nowMs.value).canChangeBandwidth

const renewCutoffWarningText = (inst: StaticIPInstanceViewData) => {
  const cutoff = renewCutoffStatus(inst)
  const baseText = cutoff.hours > 0
    ? t('staticIp.renewCutoff.warningHoursMinutes', {
      hours: cutoff.hours,
      minutes: cutoff.minutes,
    })
    : t('staticIp.renewCutoff.warningMinutes', {
      minutes: Math.max(1, cutoff.minutes),
    })
  if (isManualStaticIP(inst) || inst.capabilities?.supports_expired_renew === false) {
    return `${baseText} ${t('staticIp.renewCutoff.noExpiredRenewHint')}`
  }
  return baseText
}

const handleCancelPendingRenewalOrder = async (inst: StaticIPInstanceViewData) => {
  const orderNo = String(inst.pending_operation_order_no ?? '').trim()
  if (!orderNo || cancelingOrderNos.value[orderNo]) return
  cancelingOrderNos.value = { ...cancelingOrderNos.value, [orderNo]: true }
  panelAlert.value = null
  try {
    await userOrderAPI.cancel(orderNo)
    await loadInstances(pagination.value.page || 1, true, true)
    panelAlert.value = {
      level: 'success',
      message: t('staticIp.messages.cancelRenewOrderSuccess'),
    }
  } catch (err: any) {
    panelAlert.value = {
      level: 'error',
      message: err?.message || t('staticIp.messages.cancelRenewOrderFailed'),
    }
  } finally {
    const next = { ...cancelingOrderNos.value }
    delete next[orderNo]
    cancelingOrderNos.value = next
  }
}

const visibleCapabilities = (inst: StaticIPInstanceViewData): string[] =>
  resolveInstanceActions(inst, nowMs.value).visibleCapabilityKeys

const handleCopyProxy = async (inst: StaticIPInstanceViewData) => {
  if (isStaticIPReleased(inst.status)) return
  const value = formatProxyString(inst, resolvedFormatFor(inst))
  if (!value) return
  try {
    await copyText(value)
    copiedId.value = inst.id
    announceCopyStatus(t('staticIp.actions.copied'))
    if (copiedTimer) clearTimeout(copiedTimer)
    copiedTimer = setTimeout(() => {
      if (copiedId.value === inst.id) copiedId.value = null
      copyLiveAnnouncement.value = ''
    }, 1500)
  } catch {
    const message = t('staticIp.messages.copyFailed')
    announceCopyStatus(message)
    panelAlert.value = {
      level: 'error',
      message,
    }
  }
}

const handleSyncInstance = async (inst: StaticIPInstanceViewData) => {
  if (isStaticIPReleased(inst.status)) return
  syncingIds.value = { ...syncingIds.value, [inst.id]: true }
  panelAlert.value = null
  try {
    const response = await staticIPAPI.sync(inst.id)
    const updated = response.data.data
    if (updated) {
      instances.value = instances.value.map((item) => (item.id === inst.id ? updated : item))
      void loadSummary()
    }
    panelAlert.value = {
      level: 'success',
      message: t('staticIp.messages.syncSuccess'),
    }
  } catch (err: any) {
    panelAlert.value = {
      level: 'error',
      message: err?.message || t('staticIp.messages.syncFailed'),
    }
  } finally {
    const next = { ...syncingIds.value }
    delete next[inst.id]
    syncingIds.value = next
  }
}

const setNoteInputRef = (el: unknown) => {
  noteInputEl.value = el instanceof HTMLInputElement ? el : null
}

const noteDescribedBy = (id: number) =>
  noteError.value
    ? `static-ip-note-counter-${id} static-ip-note-error-${id}`
    : `static-ip-note-counter-${id}`

const startEditNote = async (inst: StaticIPInstanceViewData) => {
  if (savingNote.value) return
  editingNoteId.value = inst.id
  noteDraft.value = inst.user_note ?? ''
  noteError.value = ''
  await nextTick()
  noteInputEl.value?.focus()
  noteInputEl.value?.select()
}

const cancelEditNote = () => {
  if (savingNote.value) return
  editingNoteId.value = null
  noteDraft.value = ''
  noteError.value = ''
}

const handleNoteDraftInput = () => {
  if (noteError.value && noteDraftRuneCount.value <= STATIC_IP_NOTE_MAX_LENGTH) {
    noteError.value = ''
  }
}

const handleNoteKeydown = (event: KeyboardEvent, inst: StaticIPInstanceViewData) => {
  if (event.key === 'Escape') {
    event.preventDefault()
    cancelEditNote()
    return
  }
  if (event.key === 'Enter') {
    event.preventDefault()
    if (event.isComposing || event.keyCode === 229) {
      return
    }
    void saveNote(inst)
  }
}

const saveNote = async (inst: StaticIPInstanceViewData, overrideRaw?: string) => {
  if (savingNote.value) return
  const normalized = normalizeStaticIPNoteInput(overrideRaw !== undefined ? overrideRaw : noteDraft.value)
  if (!normalized.valid) {
    noteError.value = t('staticIp.note.tooLong', { max: STATIC_IP_NOTE_MAX_LENGTH })
    noteInputEl.value?.focus()
    return
  }
  savingNote.value = true
  noteError.value = ''
  panelAlert.value = null
  try {
    const response = await updateUserStaticIPNote(inst.id, normalized.value)
    const updated = response.data.data
    instances.value = instances.value.map((item) =>
      item.id === inst.id
        ? (updated ?? { ...item, user_note: normalized.value })
        : item,
    )
    editingNoteId.value = null
    noteDraft.value = ''
    panelAlert.value = {
      level: 'success',
      message: normalized.value ? t('staticIp.note.saveSuccess') : t('staticIp.note.clearSuccess'),
    }
  } catch (err: any) {
    noteError.value = err?.message || t('staticIp.note.saveFailed')
    panelAlert.value = {
      level: 'error',
      message: noteError.value,
    }
    noteInputEl.value?.focus()
  } finally {
    savingNote.value = false
  }
}

const clearNote = async (inst: StaticIPInstanceViewData) => {
  if (savingNote.value) return
  if (inst.user_note) {
    await saveNote(inst, '')
    return
  }
  noteDraft.value = ''
  noteError.value = ''
  noteInputEl.value?.focus()
}

const openRenewModal = (targetInstances: StaticIPInstanceViewData[], plans: StaticIPRenewPlanData[]) => {
  renewModalInstances.value = targetInstances
  renewModalPlans.value = plans
  selectedRenewPlanId.value = plans[0]?.id ?? null
  renewModalError.value = ''
  showRenewModal.value = true
}

const openSingleRenewModal = (inst: StaticIPInstanceViewData) => {
  if (!canRenewPanelInstance(inst)) return
  const plans = resolveSingleRenewPlans(inst)
  if (plans.length === 0) return
  openRenewModal([inst], plans)
}

const openBatchRenewModal = () => {
  if (!batchEligibility.value.eligible) return
  openRenewModal(selectedInstances.value, batchEligibility.value.commonPlans)
}

const closeRenewModal = () => {
  if (renewSubmitting.value) return
  showRenewModal.value = false
  renewModalError.value = ''
}

const openResetPasswordModal = async (inst: StaticIPInstanceViewData) => {
  resetPasswordTarget.value = inst
  resetPasswordModalError.value = ''
  await nextTick()
  const dialog = resetPasswordDialogRef.value
  if (dialog && !dialog.open) {
    dialog.showModal()
  }
}

const closeResetPasswordModal = () => {
  if (resetPasswordSubmitting.value) return
  const dialog = resetPasswordDialogRef.value
  if (dialog?.open) {
    dialog.close()
  } else {
    resetPasswordTarget.value = null
    resetPasswordModalError.value = ''
  }
}

const handleResetPasswordDialogCancel = (event: Event) => {
  if (resetPasswordSubmitting.value) {
    event.preventDefault()
  }
}

const handleResetPasswordDialogClose = () => {
  const dialog = resetPasswordDialogRef.value
  if (dialog) {
    dialog.returnValue = ''
  }
  resetPasswordTarget.value = null
  resetPasswordModalError.value = ''
}

const submitResetPassword = async () => {
  const target = resetPasswordTarget.value
  if (!target || resetPasswordSubmitting.value) return
  resetPasswordSubmitting.value = true
  resetPasswordModalError.value = ''
  resettingPasswordIds.value = { ...resettingPasswordIds.value, [target.id]: true }
  panelAlert.value = null
  try {
    const response = await staticIPAPI.resetPassword(target.id)
    const updated = response.data.data
    if (updated) {
      instances.value = instances.value.map((item) => (item.id === target.id ? updated : item))
      revealedPasswords.value = {
        ...revealedPasswords.value,
        [target.id]: true,
      }
    }
    resetPasswordDialogRef.value?.close()
    panelAlert.value = {
      level: 'success',
      message: t('staticIp.messages.resetPasswordSuccess'),
    }
  } catch (err: any) {
    resetPasswordModalError.value = err?.message || t('staticIp.messages.resetPasswordFailed')
  } finally {
    resetPasswordSubmitting.value = false
    const next = { ...resettingPasswordIds.value }
    delete next[target.id]
    resettingPasswordIds.value = next
  }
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

const fetchBandwidthQuote = async (instanceId: number, targetMbps: number) => {
  const seq = ++changeBandwidthQuoteSeq
  changeBandwidthQuoteLoading.value = true
  changeBandwidthQuote.value = null
  changeBandwidthModalError.value = ''
  try {
    const response = await staticIPAPI.quoteBandwidthChange(instanceId, targetMbps)
    if (seq !== changeBandwidthQuoteSeq) return
    changeBandwidthQuote.value = response.data.data ?? null
  } catch (err: any) {
    if (seq !== changeBandwidthQuoteSeq) return
    changeBandwidthQuote.value = null
    changeBandwidthModalError.value = err?.message || t('staticIp.messages.bandwidthQuoteFailed')
  } finally {
    if (seq === changeBandwidthQuoteSeq) {
      changeBandwidthQuoteLoading.value = false
    }
  }
}

const selectBandwidthTarget = (targetMbps: number) => {
  const target = changeBandwidthTarget.value
  if (!target || changeBandwidthSubmitting.value) return
  selectedTargetMbps.value = targetMbps
  void fetchBandwidthQuote(target.id, targetMbps)
}

const openChangeBandwidthModal = async (inst: StaticIPInstanceViewData) => {
  changeBandwidthTarget.value = inst
  changeBandwidthQuote.value = null
  changeBandwidthModalError.value = ''
  changeBandwidthQuoteLoading.value = false
  changeBandwidthQuoteSeq += 1
  const options = resolveBandwidthTargetOptions(inst)
  selectedTargetMbps.value = options[0] ?? null
  await nextTick()
  const dialog = changeBandwidthDialogRef.value
  if (dialog && !dialog.open) {
    dialog.showModal()
  }
  if (selectedTargetMbps.value !== null) {
    void fetchBandwidthQuote(inst.id, selectedTargetMbps.value)
  }
}

const closeChangeBandwidthModal = () => {
  if (changeBandwidthSubmitting.value) return
  const dialog = changeBandwidthDialogRef.value
  if (dialog?.open) {
    dialog.close()
  } else {
    changeBandwidthTarget.value = null
    selectedTargetMbps.value = null
    changeBandwidthQuote.value = null
    changeBandwidthModalError.value = ''
  }
}

const handleChangeBandwidthDialogCancel = (event: Event) => {
  if (changeBandwidthSubmitting.value) {
    event.preventDefault()
  }
}

const handleChangeBandwidthDialogClose = () => {
  const dialog = changeBandwidthDialogRef.value
  if (dialog) {
    dialog.returnValue = ''
  }
  changeBandwidthQuoteSeq += 1
  changeBandwidthTarget.value = null
  selectedTargetMbps.value = null
  changeBandwidthQuote.value = null
  changeBandwidthQuoteLoading.value = false
  changeBandwidthModalError.value = ''
}

const handleChangeBandwidthPointerDown = (event: PointerEvent) => {
  if ('closedBy' in HTMLDialogElement.prototype) return
  const dialog = changeBandwidthDialogRef.value
  if (!dialog) return
  changeBandwidthPressedOutside = isPointerOutsideDialog(event, dialog)
}

const handleChangeBandwidthPointerUp = (event: PointerEvent) => {
  if ('closedBy' in HTMLDialogElement.prototype) return
  const dialog = changeBandwidthDialogRef.value
  if (!dialog || !changeBandwidthPressedOutside || changeBandwidthSubmitting.value) {
    changeBandwidthPressedOutside = false
    return
  }
  changeBandwidthPressedOutside = false
  if (isPointerOutsideDialog(event, dialog)) {
    closeChangeBandwidthModal()
  }
}

const submitChangeBandwidthOrder = async () => {
  const target = changeBandwidthTarget.value
  const targetMbps = selectedTargetMbps.value
  if (!target || !targetMbps || changeBandwidthSubmitting.value) return
  changeBandwidthSubmitting.value = true
  changeBandwidthModalError.value = ''
  try {
    const response = await staticIPAPI.createBandwidthChangeOrder(target.id, targetMbps)
    const orderNo = response.data.data?.order_no
    if (!orderNo) {
      throw new Error(t('staticIp.messages.bandwidthOrderCreateFailed'))
    }
    changeBandwidthDialogRef.value?.close()
    await router.push({ path: '/pay', query: { order_no: orderNo, return_to: '/me/static-ips' } })
  } catch (err: any) {
    changeBandwidthModalError.value = err?.message || t('staticIp.messages.bandwidthOrderCreateFailed')
  } finally {
    changeBandwidthSubmitting.value = false
  }
}

const submitRenewOrder = async () => {
  if (!selectedRenewPlan.value || renewModalInstances.value.length === 0) return
  renewSubmitting.value = true
  renewModalError.value = ''
  try {
    const response = await staticIPAPI.createRenewOrder({
      instance_ids: renewModalInstances.value.map((inst) => inst.id),
      renew_plan_id: selectedRenewPlan.value.id,
    })
    const orderNo = response.data.data?.order_no
    if (!orderNo) {
      throw new Error(t('staticIp.messages.renewCreateFailed'))
    }
    showRenewModal.value = false
    selectedIds.value = []
    await router.push({ path: '/pay', query: { order_no: orderNo, return_to: '/me/static-ips' } })
  } catch (err: any) {
    renewModalError.value = err?.message || t('staticIp.messages.renewCreateFailed')
  } finally {
    renewSubmitting.value = false
  }
}

const dismissPostPaymentBanner = () => {
  postPaymentPoller?.stop()
  postPaymentPoller = null
  postPaymentStatus.value = null
  postPaymentOrderNo.value = ''
}

const startPostPaymentRefresh = (fromOrder: string) => {
  if (!fromOrder) return
  postPaymentPoller?.stop()
  postPaymentOrderNo.value = fromOrder
  postPaymentStatus.value = 'syncing'
  const nextQuery = { ...route.query }
  delete nextQuery.from_order
  void router.replace({ path: route.path, query: nextQuery })

  let settledState: StaticIPPostPaymentBannerState = 'synced'
  postPaymentPoller = createStaticIPPostPaymentPoller({
    poll: async () => {
      const ok = await loadInstances(pagination.value.page || 1, true, instances.value.length > 0)
      if (!ok) return false
      const evaluation = evaluateStaticIPPostPaymentPoll(instances.value, fromOrder)
      settledState = evaluation.nextState
      return evaluation.settled
    },
    onSettled: (completed) => {
      postPaymentStatus.value = completed
        ? settledState
        : resolveStaticIPPostPaymentTimeoutState(instances.value, fromOrder)
    },
  })
  postPaymentPoller.start()
}

const handleKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && showRenewModal.value) {
    closeRenewModal()
  }
}

watch(
  () => route.query.from_order,
  (rawOrder) => {
    const orderNo = Array.isArray(rawOrder) ? String(rawOrder[0] || '').trim() : String(rawOrder || '').trim()
    if (orderNo) {
      startPostPaymentRefresh(orderNo)
    }
  },
)

onMounted(() => {
  const rawFromOrder = route.query.from_order
  const fromOrder = Array.isArray(rawFromOrder)
    ? String(rawFromOrder[0] || '').trim()
    : String(rawFromOrder || '').trim()
  if (fromOrder) {
    startPostPaymentRefresh(fromOrder)
  } else {
    void loadInstances(1, true)
  }
  countdownTimer = setInterval(() => {
    nowMs.value = Date.now()
  }, 30_000)
  window.addEventListener('keydown', handleKeydown)
})

onUnmounted(() => {
  postPaymentPoller?.stop()
  postPaymentPoller = null
  debouncedLoadInstances.cancel()
  if (copiedTimer) clearTimeout(copiedTimer)
  if (batchCopyTimer) clearTimeout(batchCopyTimer)
  if (countdownTimer) clearInterval(countdownTimer)
  window.removeEventListener('keydown', handleKeydown)
})
</script>

<style scoped>
.static-ip-tab-active {
  background-color: color-mix(in srgb, var(--ui-accent) 6%, var(--ui-bg-elevated));
  outline: 2px solid var(--ui-accent);
  outline-offset: -2px;
}

.static-ip-tab-active:focus-visible {
  outline-offset: 2px;
}

.static-ip-card-selected {
  outline: 2px solid var(--ui-accent);
  outline-offset: -2px;
}

dialog.static-ip-native-dialog:modal {
  overscroll-behavior: contain;
}

dialog.static-ip-native-dialog::backdrop {
  overflow: hidden;
  overscroll-behavior: contain;
  background: rgb(0 0 0 / 0.5);
  backdrop-filter: blur(4px);
}

.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.2s ease;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}
</style>
