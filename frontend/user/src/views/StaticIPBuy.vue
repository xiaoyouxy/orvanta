<template>
  <div
    class="min-h-screen bg-background text-foreground overflow-x-clip"
    :class="[pageTopPaddingClass, pageBottomPaddingClass]"
    data-testid="static-ip-buy-page"
  >
    <div class="container mx-auto px-4">
      <BreadcrumbNav
        class="mb-5"
        :items="[
          { label: t('nav.home'), to: '/' },
          { label: t('staticIpBuy.title') },
        ]"
      />

      <div class="mb-6 flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div class="min-w-0">
          <h1 class="text-[26px] sm:text-[28px] font-bold tracking-tight text-foreground">
            {{ t('staticIpBuy.title') }}
          </h1>
          <p class="mt-1 text-sm text-muted-foreground">
            {{ t('staticIpBuy.subtitle') }}
          </p>
        </div>

        <RouterLink
          v-if="userAuthStore.isAuthenticated"
          to="/me/static-ips"
          class="theme-pill-link self-start sm:self-auto"
          data-testid="static-ip-buy-manage-link"
        >
          <Globe class="h-3.5 w-3.5" aria-hidden="true" />
          <span>{{ t('staticIp.actions.manageMyStaticIps') }}</span>
          <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
        </RouterLink>
      </div>

      <Alert v-if="loadError" variant="destructive" class="mb-6">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          <span>{{ loadError }}</span>
          <Button type="button" variant="outline" size="sm" @click="loadCatalog">
            {{ t('errorBoundary.retry') }}
          </Button>
        </AlertDescription>
      </Alert>

      <div v-if="loading" class="grid grid-cols-1 gap-6 lg:grid-cols-12">
        <div class="space-y-5 lg:col-span-8">
          <div class="theme-float rounded-[22px] bg-card p-5 md:p-6 space-y-4">
            <div class="h-5 w-36 rounded theme-skeleton" />
            <div class="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4">
              <div v-for="i in 8" :key="i" class="h-16 rounded-xl theme-skeleton" />
            </div>
          </div>
          <div class="theme-float rounded-[22px] bg-card p-5 md:p-6 space-y-4">
            <div class="h-5 w-28 rounded theme-skeleton" />
            <div class="grid grid-cols-2 gap-3">
              <div v-for="i in 4" :key="i" class="h-24 rounded-xl theme-skeleton" />
            </div>
          </div>
        </div>
        <div class="lg:col-span-4">
          <div class="theme-float rounded-[22px] bg-card p-5 md:p-6 space-y-4">
            <div class="h-5 w-32 rounded theme-skeleton" />
            <div class="h-28 rounded-xl theme-skeleton" />
            <div class="h-11 rounded-full theme-skeleton" />
            <div class="h-11 rounded-full theme-skeleton" />
          </div>
        </div>
      </div>

      <EmptyState
        v-else-if="!catalog || catalog.product_lines.length === 0"
        icon="inbox"
        :title="t('staticIpBuy.emptyTitle')"
        :description="t('staticIpBuy.emptyDesc')"
        :action-label="t('staticIp.actions.browseProducts')"
        action-to="/products"
      />

      <div v-else class="space-y-6">
        <section
          v-if="showProductLineSwitcher"
          class="theme-float rounded-[22px] bg-card p-4 md:p-5 space-y-4"
          data-testid="static-ip-line-switcher"
        >
          <div class="flex flex-wrap items-center justify-between gap-2.5">
            <div class="min-w-0">
              <h2 class="text-sm sm:text-base font-bold text-foreground">
                {{ t('staticIpBuy.sections.productLine') }}
              </h2>
              <p class="mt-0.5 text-xs text-muted-foreground">
                {{ t('staticIpBuy.sections.productLineHint') }}
              </p>
            </div>

            <button
              v-if="showCompareToggle"
              type="button"
              :aria-expanded="compareOpen"
              aria-controls="static-ip-line-compare-panel"
              data-testid="static-ip-line-compare-toggle"
              class="inline-flex items-center gap-1.5 rounded-full border border-border bg-secondary/70 px-3 py-1.5 text-xs font-semibold text-foreground transition-colors hover:bg-secondary cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              @click="compareOpen = !compareOpen"
            >
              <SlidersHorizontal class="h-3.5 w-3.5 text-primary" aria-hidden="true" />
              <span>{{ compareOpen ? t('staticIpBuy.compare.collapse') : t('staticIpBuy.compare.toggle') }}</span>
              <ChevronDown
                class="h-3.5 w-3.5 text-muted-foreground transition-transform"
                :class="compareOpen ? 'rotate-180' : ''"
                aria-hidden="true"
              />
            </button>
          </div>

          <div class="grid gap-3" :class="lineGridClass">
            <button
              v-for="entry in productLineCards"
              :key="entry.line.id"
              type="button"
              :aria-pressed="activeLine?.id === entry.line.id"
              :data-testid="`static-ip-line-btn-${entry.line.code}`"
              class="flex min-w-0 flex-col justify-between gap-2.5 rounded-2xl border p-4 text-left transition-all cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
              :class="activeLine?.id === entry.line.id
                ? 'border-primary bg-primary/10 ring-1 ring-primary'
                : 'border-border bg-background hover:border-primary/50 hover:bg-secondary/40'"
              @click="selectProductLine(entry.line.id)"
            >
              <div class="w-full min-w-0 space-y-2.5">
                <div class="flex w-full min-w-0 items-center justify-between gap-2">
                  <span class="truncate text-sm font-bold text-foreground">
                    {{ getLocalizedText(entry.line.name) || entry.line.code }}
                  </span>
                  <div class="flex shrink-0 items-center gap-1">
                    <Badge
                      v-if="entry.meta.badgeText"
                      :variant="entry.meta.badgeStyle === 'primary' ? 'accent' : 'neutral'"
                      size="xs"
                      class="rounded-full"
                    >
                      {{ entry.meta.badgeText }}
                    </Badge>
                    <Badge variant="neutral" size="xs" class="rounded-full">
                      {{ categoryLabel(entry.line.proxy_category) }}
                    </Badge>
                  </div>
                </div>

                <div
                  class="flex items-baseline justify-between gap-2 rounded-xl border px-2.5 py-2"
                  :class="entry.meta.highBandwidth
                    ? 'border-primary/30 bg-primary/10 text-primary'
                    : 'border-transparent bg-secondary/70 text-foreground'"
                >
                  <span class="inline-flex min-w-0 items-center gap-1.5 text-xs font-bold">
                    <Gauge class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                    <span class="truncate">{{ entry.bandwidthText }}</span>
                  </span>
                  <span
                    v-if="entry.minMonthlyPrice"
                    class="shrink-0 font-mono text-xs font-extrabold tabular-nums"
                    :data-testid="`static-ip-line-min-price-${entry.line.code}`"
                  >
                    {{ formatMonthlyFromText(entry.minMonthlyPrice) }}
                  </span>
                </div>

                <p
                  v-if="entry.meta.useCase"
                  class="line-clamp-2 text-xs leading-relaxed text-muted-foreground"
                >
                  {{ entry.meta.useCase }}
                </p>
              </div>

              <div
                v-if="entry.capabilityTags.length > 0"
                class="flex flex-wrap gap-1.5 pt-0.5"
              >
                <Badge
                  v-for="badgeKey in entry.capabilityTags"
                  :key="badgeKey"
                  :variant="badgeKey === 'highBandwidth' ? 'accent' : 'neutral'"
                  size="xs"
                >
                  {{ t(`staticIpBuy.capabilityTags.${badgeKey}`) }}
                </Badge>
              </div>
            </button>
          </div>

          <div
            v-if="showCompareToggle && compareOpen"
            id="static-ip-line-compare-panel"
            class="border-t border-border pt-3"
          >
            <div
              class="overflow-x-auto rounded-2xl border border-border bg-background"
              data-testid="static-ip-line-compare-table"
            >
              <table class="w-full min-w-[540px] border-collapse text-left text-xs">
                <thead>
                  <tr class="border-b border-border bg-secondary/60">
                    <th class="w-28 px-3.5 py-2.5 font-semibold text-muted-foreground">
                      {{ t('staticIpBuy.compare.dimension') }}
                    </th>
                    <th
                      v-for="entry in productLineCards"
                      :key="entry.line.id"
                      class="px-3.5 py-2.5 font-bold"
                      :class="entry.meta.highBandwidth ? 'text-primary' : 'text-foreground'"
                    >
                      <span class="inline-flex flex-wrap items-center gap-1.5">
                        <span>{{ getLocalizedText(entry.line.name) || entry.line.code }}</span>
                        <Badge
                          v-if="entry.meta.badgeText"
                          :variant="entry.meta.badgeStyle === 'primary' ? 'accent' : 'neutral'"
                          size="xs"
                          class="rounded-full"
                        >
                          {{ entry.meta.badgeText }}
                        </Badge>
                      </span>
                    </th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-border">
                  <tr>
                    <td class="px-3.5 py-2.5 font-medium text-muted-foreground">
                      {{ t('staticIpBuy.compare.bandwidth') }}
                    </td>
                    <td
                      v-for="entry in productLineCards"
                      :key="entry.line.id"
                      class="px-3.5 py-2.5"
                      :class="entry.meta.highBandwidth ? 'font-semibold text-primary' : 'text-foreground'"
                    >
                      {{ entry.bandwidthText }}
                    </td>
                  </tr>
                  <tr>
                    <td class="px-3.5 py-2.5 font-medium text-muted-foreground">
                      {{ t('staticIpBuy.compare.protocols') }}
                    </td>
                    <td
                      v-for="entry in productLineCards"
                      :key="entry.line.id"
                      class="px-3.5 py-2.5 text-foreground"
                    >
                      {{ entry.meta.protocols.join(' / ') }}
                    </td>
                  </tr>
                  <tr>
                    <td class="px-3.5 py-2.5 font-medium text-muted-foreground">
                      {{ t('staticIpBuy.compare.category') }}
                    </td>
                    <td
                      v-for="entry in productLineCards"
                      :key="entry.line.id"
                      class="px-3.5 py-2.5 text-foreground"
                    >
                      {{ categoryLabel(entry.line.proxy_category) }}
                    </td>
                  </tr>
                  <tr>
                    <td class="px-3.5 py-2.5 font-medium text-muted-foreground">
                      {{ t('staticIpBuy.compare.renewCutoff') }}
                    </td>
                    <td
                      v-for="entry in productLineCards"
                      :key="entry.line.id"
                      class="px-3.5 py-2.5 text-foreground"
                    >
                      {{ t('staticIpBuy.compare.renewCutoffValue', { hours: entry.meta.renewCutoffHours }) }}
                    </td>
                  </tr>
                  <tr>
                    <td class="px-3.5 py-2.5 font-medium text-muted-foreground">
                      {{ t('staticIpBuy.compare.useCase') }}
                    </td>
                    <td
                      v-for="entry in productLineCards"
                      :key="entry.line.id"
                      class="px-3.5 py-2.5 text-muted-foreground"
                    >
                      {{ entry.meta.useCase || '-' }}
                    </td>
                  </tr>
                  <tr>
                    <td class="px-3.5 py-2.5 font-medium text-muted-foreground">
                      {{ t('staticIpBuy.compare.startingPrice') }}
                    </td>
                    <td
                      v-for="entry in productLineCards"
                      :key="entry.line.id"
                      class="px-3.5 py-2.5 font-mono font-bold tabular-nums"
                      :class="entry.meta.highBandwidth ? 'text-primary' : 'text-foreground'"
                    >
                      {{ entry.minMonthlyPrice ? formatMonthlyFromText(entry.minMonthlyPrice) : '-' }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </section>

        <div class="grid grid-cols-1 items-start gap-6 lg:grid-cols-12">
          <div class="min-w-0 space-y-5 lg:col-span-8">
            <section class="theme-float rounded-[22px] bg-card p-5 md:p-6 space-y-5">
              <div class="space-y-3">
                <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                  <div class="min-w-0">
                    <h2 class="text-base font-bold text-foreground">
                      {{ t('staticIpBuy.sections.country') }}
                    </h2>
                    <p class="mt-0.5 text-xs text-muted-foreground">
                      {{ t('staticIpBuy.sections.countryHint') }}
                    </p>
                  </div>

                  <div class="relative w-full sm:w-56">
                    <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                    <Input
                      v-model="countryQuery"
                      type="text"
                      class="h-9 rounded-full pl-8 pr-8 text-xs"
                      :placeholder="t('staticIpBuy.searchCountryPlaceholder')"
                      :aria-label="t('staticIpBuy.searchCountryPlaceholder')"
                    />
                    <button
                      v-if="countryQuery"
                      type="button"
                      class="absolute right-2 top-1/2 -translate-y-1/2 rounded-full p-1 text-muted-foreground hover:bg-secondary hover:text-foreground cursor-pointer"
                      :aria-label="t('staticIp.actions.clearSearch')"
                      @click="countryQuery = ''"
                    >
                      <X class="h-3 w-3" />
                    </button>
                  </div>
                </div>

                <div
                  class="flex flex-wrap items-center gap-1.5"
                  role="tablist"
                  :aria-label="t('staticIpBuy.sections.region')"
                >
                  <button
                    v-for="tab in regionTabs"
                    :key="tab.code"
                    type="button"
                    role="tab"
                    :aria-selected="selection.regionCode === tab.code"
                    :data-testid="`static-ip-region-tab-${tab.code}`"
                    class="rounded-full border px-3 py-1.5 text-xs font-semibold transition-colors cursor-pointer"
                    :class="selection.regionCode === tab.code
                      ? 'border-primary bg-primary text-primary-foreground'
                      : 'border-border bg-secondary/60 text-muted-foreground hover:text-foreground'"
                    @click="selectRegion(tab.code)"
                  >
                    {{ tab.label }}
                  </button>
                </div>

                <div
                  v-if="filteredCountries.length === 0"
                  class="rounded-xl border border-dashed p-6 text-center text-xs text-muted-foreground"
                >
                  {{ t('staticIpBuy.noMatchingCountries') }}
                </div>

                <div v-else class="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4">
                  <button
                    v-for="country in filteredCountries"
                    :key="country.code"
                    type="button"
                    :aria-pressed="activeCountry?.code === country.code"
                    :data-testid="`static-ip-country-card-${country.code}`"
                    class="flex min-w-0 items-center justify-between gap-2 rounded-xl border px-3 py-2.5 text-left transition-all cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    :class="[
                      activeCountry?.code === country.code
                        ? 'border-primary bg-primary/10 ring-1 ring-primary'
                        : 'border-border bg-background hover:border-primary/50 hover:bg-secondary/40',
                      !country.available ? 'opacity-65' : '',
                    ]"
                    @click="selectCountry(country.code)"
                  >
                    <div class="flex min-w-0 items-center gap-2">
                      <span
                        class="inline-flex h-6 w-8 shrink-0 items-center justify-center rounded-md font-mono text-[11px] font-bold"
                        :class="activeCountry?.code === country.code
                          ? 'bg-primary text-primary-foreground'
                          : 'bg-secondary text-muted-foreground'"
                      >
                        {{ country.code }}
                      </span>
                      <div class="min-w-0">
                        <div class="truncate text-xs font-semibold text-foreground">
                          {{ countryDisplayName(country) }}
                        </div>
                        <div class="mt-0.5 font-mono text-[11px] tabular-nums">
                          <span v-if="!country.available" class="text-destructive">
                            {{ t('staticIpBuy.outOfStock') }}
                          </span>
                          <span v-else-if="country.min_monthly_price" class="font-semibold text-primary">
                            {{ formatMonthlyFromText(country.min_monthly_price) }}
                          </span>
                        </div>
                      </div>
                    </div>
                  </button>
                </div>
              </div>

              <div v-if="activeCountry" class="border-t pt-5 space-y-3">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <h2 class="text-base font-bold text-foreground">
                    {{ t('staticIpBuy.sections.city') }}
                  </h2>
                  <span class="text-xs text-muted-foreground">
                    {{ t('staticIpBuy.sections.cityHint') }}
                  </span>
                </div>

                <div class="flex flex-wrap gap-2">
                  <button
                    v-for="city in activeCountry.cities"
                    :key="city.code"
                    type="button"
                    :disabled="!isCityAvailable(city)"
                    :aria-pressed="activeCity?.code === city.code && isCityAvailable(city)"
                    :data-testid="`static-ip-city-chip-${city.code}`"
                    class="inline-flex min-w-0 items-center gap-1.5 rounded-xl border px-3 py-2 text-xs font-medium transition-all focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    :class="[
                      !isCityAvailable(city)
                        ? 'cursor-not-allowed border-dashed border-border bg-secondary/40 text-muted-foreground opacity-60'
                        : activeCity?.code === city.code
                          ? 'cursor-pointer border-primary bg-primary/10 font-semibold text-primary ring-1 ring-primary'
                          : 'cursor-pointer border-border bg-background text-foreground hover:border-primary/50 hover:bg-secondary/40',
                    ]"
                    @click="selectCity(city.code)"
                  >
                    <MapPin class="h-3.5 w-3.5 shrink-0 opacity-75" aria-hidden="true" />
                    <span class="truncate">{{ getLocalizedText(city.name) || city.code }}</span>
                    <span
                      v-if="!isCityAvailable(city)"
                      class="shrink-0 rounded-full bg-destructive/15 px-1.5 py-0.5 text-[10px] font-semibold text-destructive"
                    >
                      {{ t('staticIpBuy.outOfStock') }}
                    </span>
                    <span
                      v-else-if="cityPriceDeltas[city.code]"
                      class="shrink-0 rounded-full bg-secondary px-1.5 py-0.5 font-mono text-[10px] font-semibold tabular-nums text-muted-foreground"
                    >
                      {{ formatCityDeltaText(cityPriceDeltas[city.code]!) }}
                    </span>
                  </button>
                </div>
              </div>

              <div
                v-if="showBandwidthSection"
                class="border-t pt-5 space-y-3"
                data-testid="static-ip-bandwidth-section"
              >
                <template v-if="showBandwidthSelector">
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <h2 class="text-base font-bold text-foreground">
                      {{ t('staticIpBuy.sections.bandwidth') }}
                    </h2>
                    <span class="text-xs text-muted-foreground">
                      {{ t('staticIpBuy.sections.bandwidthHint') }}
                    </span>
                  </div>

                  <div class="flex flex-wrap gap-2">
                    <button
                      v-for="bw in bandwidthOptions"
                      :key="bw.mbps"
                      type="button"
                      :disabled="!bw.available"
                      :aria-pressed="selection.bandwidthMbps === bw.mbps"
                      :data-testid="`static-ip-bandwidth-chip-${bw.mbps}`"
                      class="inline-flex items-center gap-1.5 rounded-xl border px-3.5 py-2 font-mono text-xs font-semibold tabular-nums transition-all focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                      :class="[
                        !bw.available
                          ? 'cursor-not-allowed border-dashed border-border bg-secondary/40 text-muted-foreground opacity-55'
                          : selection.bandwidthMbps === bw.mbps
                            ? 'cursor-pointer border-primary bg-primary/10 text-primary ring-1 ring-primary'
                            : 'cursor-pointer border-border bg-background text-foreground hover:border-primary/50 hover:bg-secondary/40',
                      ]"
                      @click="selectBandwidth(bw.mbps)"
                    >
                      <Gauge class="h-3.5 w-3.5 shrink-0 opacity-75" aria-hidden="true" />
                      <span>{{ t('staticIp.fields.bandwidthValue', { mbps: bw.mbps }) }}</span>
                    </button>
                  </div>
                </template>

                <div
                  v-else
                  class="flex flex-col gap-2.5 rounded-2xl border border-primary/30 bg-primary/10 p-3.5 sm:flex-row sm:items-center sm:justify-between"
                  data-testid="static-ip-high-bandwidth-banner"
                >
                  <div class="flex min-w-0 items-start gap-2.5">
                    <Zap class="mt-0.5 h-4 w-4 shrink-0 text-primary" aria-hidden="true" />
                    <div class="min-w-0 space-y-0.5">
                      <div class="text-xs font-bold text-foreground">
                        {{ t('staticIpBuy.bandwidthCallout.specPrefix', { label: activeBandwidthDisplay }) }}
                      </div>
                      <p class="text-xs leading-relaxed text-muted-foreground">
                        {{ activeLineMeta.bandwidthDesc || t('staticIpBuy.bandwidthCallout.defaultDesc') }}
                      </p>
                    </div>
                  </div>
                  <Badge variant="accent" size="sm" class="self-start rounded-full shrink-0 sm:self-center">
                    {{ t('staticIpBuy.bandwidthCallout.includedBadge') }}
                  </Badge>
                </div>
              </div>

              <div v-if="durationSKUs.length > 0" class="border-t pt-5 space-y-3">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <h2 class="text-base font-bold text-foreground">
                    {{ t('staticIpBuy.sections.duration') }}
                  </h2>
                  <span class="text-xs text-muted-foreground">
                    {{ t('staticIpBuy.sections.durationHint') }}
                  </span>
                </div>

                <div class="grid grid-cols-2 gap-3">
                  <button
                    v-for="{ sku, display } in durationSKUItems"
                    :key="sku.local_sku_id"
                    type="button"
                    :disabled="!isSKUAvailable(sku)"
                    :aria-pressed="selectedSKU?.local_sku_id === sku.local_sku_id && isSKUAvailable(sku)"
                    :data-testid="`static-ip-duration-card-${sku.duration_days}`"
                    class="flex min-w-0 flex-col justify-between gap-2 rounded-2xl border p-3.5 text-left transition-all focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
                    :class="[
                      !isSKUAvailable(sku)
                        ? 'cursor-not-allowed border-dashed border-border bg-secondary/40 opacity-55'
                        : selectedSKU?.local_sku_id === sku.local_sku_id
                          ? 'cursor-pointer border-primary bg-primary/10 ring-1 ring-primary'
                          : 'cursor-pointer border-border bg-background hover:border-primary/50 hover:bg-secondary/40',
                    ]"
                    @click="selectDuration(sku.duration_days)"
                  >
                    <div class="flex flex-wrap items-start justify-between gap-x-2 gap-y-1">
                      <span class="shrink-0 text-sm font-bold text-foreground">
                        {{ t('staticIpBuy.durationLabel', { days: sku.duration_days }) }}
                      </span>
                      <div
                        v-if="display.showOutOfStockBadge || display.showMemberBadge || display.durationDiscountLabel"
                        class="flex flex-wrap items-center justify-end gap-1"
                      >
                        <Badge v-if="display.showOutOfStockBadge" variant="danger" size="xs">
                          {{ t('staticIpBuy.outOfStock') }}
                        </Badge>
                        <template v-else>
                          <Badge
                            v-if="display.showMemberBadge"
                            variant="warning"
                            size="xs"
                            data-testid="static-ip-member-badge"
                          >
                            {{ t('staticIpBuy.memberPriceBadge') }}
                          </Badge>
                          <Badge
                            v-if="display.durationDiscountLabel"
                            variant="success"
                            size="xs"
                            data-testid="static-ip-duration-discount-badge"
                          >
                            {{ display.durationDiscountLabel }}
                          </Badge>
                        </template>
                      </div>
                    </div>

                    <div class="space-y-0.5">
                      <div class="flex flex-wrap items-baseline gap-1.5">
                        <span class="font-mono text-base font-extrabold tabular-nums text-foreground">
                          {{ formatPrice(sku.unit_price, catalogCurrency) }}
                        </span>
                        <span
                          v-if="display.strikethroughPrice"
                          class="font-mono text-xs tabular-nums text-muted-foreground line-through"
                          :data-testid="display.strikethroughKind === 'duration_reference'
                            ? 'static-ip-duration-reference-price'
                            : 'static-ip-original-price'"
                        >
                          <span class="sr-only">
                            {{
                              display.strikethroughKind === 'duration_reference'
                                ? t('staticIpBuy.durationReferencePriceSr')
                                : t('staticIpBuy.originalPriceSr')
                            }}
                          </span>
                          {{ formatPrice(display.strikethroughPrice, catalogCurrency) }}
                        </span>
                      </div>
                      <div class="font-mono text-xs tabular-nums text-muted-foreground">
                        {{ t('staticIpBuy.monthlyAvgText', { price: formatCompactPrice(sku.monthly_avg_price) }) }}
                      </div>
                    </div>
                  </button>
                </div>
              </div>

              <div
                class="rounded-2xl bg-secondary/60 px-4 py-3 text-xs text-muted-foreground flex flex-wrap items-center gap-x-5 gap-y-2"
                data-testid="static-ip-info-strip"
              >
                <span
                  v-if="activeBandwidthDisplay"
                  class="inline-flex items-center gap-1.5 font-semibold text-foreground"
                  data-testid="static-ip-info-strip-bandwidth"
                >
                  <Gauge class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
                  <span>{{ activeBandwidthDisplay }}</span>
                </span>
                <span class="inline-flex items-center gap-1.5">
                  <ShieldCheck class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
                  <span>{{ t('staticIpBuy.infoStrip.protocols', { protocols: protocolDisplayText }) }}</span>
                </span>
                <span class="inline-flex items-center gap-1.5">
                  <Lock class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
                  <span>{{ t('staticIpBuy.infoStrip.dedicatedLicense') }}</span>
                </span>
                <span v-if="isMemberOnlyLine" class="inline-flex items-center gap-1.5">
                  <UserCheck class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
                  <span>{{ t('staticIpBuy.infoStrip.memberOnly') }}</span>
                </span>
              </div>
            </section>

            <section
              class="theme-float rounded-[22px] bg-card p-5 md:p-6 space-y-3"
              data-testid="static-ip-purchase-notice"
            >
              <div class="flex items-center gap-2">
                <Info class="h-4 w-4 shrink-0 text-primary" aria-hidden="true" />
                <h2 class="text-sm font-bold text-foreground">
                  {{ t('staticIpBuy.purchaseNotice.title') }}
                </h2>
              </div>
              <ul class="space-y-2 text-xs leading-relaxed text-muted-foreground">
                <li class="flex items-start gap-2">
                  <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-primary/70" aria-hidden="true" />
                  <span>
                    <strong class="font-semibold text-foreground">{{ t('staticIpBuy.purchaseNotice.renewRuleLabel') }}</strong>
                    {{ t('staticIpBuy.purchaseNotice.renewRuleDesc', { hours: activeLineMeta.renewCutoffHours }) }}
                  </span>
                </li>
                <li class="flex items-start gap-2">
                  <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-primary/70" aria-hidden="true" />
                  <span>
                    <strong class="font-semibold text-foreground">{{ t('staticIpBuy.purchaseNotice.billingRuleLabel') }}</strong>
                    {{ t('staticIpBuy.purchaseNotice.billingRuleDesc') }}
                  </span>
                </li>
                <li class="flex items-start gap-2">
                  <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-primary/70" aria-hidden="true" />
                  <span>
                    <strong class="font-semibold text-foreground">{{ t('staticIpBuy.purchaseNotice.manageRuleLabel') }}</strong>
                    {{ activeManageRuleText }}
                  </span>
                </li>
              </ul>
            </section>
          </div>

          <aside
            class="theme-float min-w-0 rounded-[22px] bg-card p-5 md:rounded-[28px] md:p-6 lg:sticky lg:col-span-4 space-y-5"
            :class="summaryStickyTopClass"
            data-testid="static-ip-summary-card"
          >
            <div class="flex items-center justify-between gap-2">
              <h2 class="text-[17px] font-bold text-foreground">
                {{ t('staticIpBuy.summary.title') }}
              </h2>
              <div v-if="activeLine" class="flex shrink-0 items-center gap-1.5">
                <Badge
                  v-if="activeLineMeta.highBandwidth"
                  variant="accent"
                  size="xs"
                  class="rounded-full"
                  data-testid="static-ip-summary-high-bandwidth-badge"
                >
                  {{ t('staticIpBuy.summary.highBandwidthBadge') }}
                </Badge>
                <Badge variant="neutral" size="xs" class="rounded-full">
                  {{ categoryLabel(activeLine.proxy_category) }}
                </Badge>
              </div>
            </div>

            <dl class="space-y-2.5 rounded-2xl bg-secondary/60 p-4 text-xs">
              <div class="flex items-center justify-between gap-3">
                <dt class="text-muted-foreground">{{ t('staticIpBuy.summary.line') }}</dt>
                <dd class="truncate font-semibold text-foreground">
                  {{ activeLine ? (getLocalizedText(activeLine.name) || activeLine.code) : '-' }}
                </dd>
              </div>
              <div class="flex items-center justify-between gap-3">
                <dt class="text-muted-foreground">{{ t('staticIpBuy.summary.location') }}</dt>
                <dd class="truncate font-semibold text-foreground">
                  {{ selectedLocationText }}
                </dd>
              </div>
              <div
                v-if="activeBandwidthDisplay"
                class="flex items-center justify-between gap-3"
                data-testid="static-ip-summary-bandwidth"
              >
                <dt class="text-muted-foreground">{{ t('staticIp.fields.bandwidth') }}</dt>
                <dd
                  class="truncate font-semibold"
                  :class="activeLineMeta.highBandwidth && !(selectedSKU && selectedSKU.bandwidth_mbps > 0)
                    ? 'text-primary'
                    : 'font-mono text-foreground'"
                >
                  {{ activeBandwidthDisplay }}
                </dd>
              </div>
              <div class="flex items-center justify-between gap-3">
                <dt class="text-muted-foreground">{{ t('staticIpBuy.summary.protocols') }}</dt>
                <dd class="truncate text-right text-foreground">
                  {{ protocolDisplayText }}
                </dd>
              </div>
              <div class="flex items-center justify-between gap-3">
                <dt class="text-muted-foreground">{{ t('staticIpBuy.summary.duration') }}</dt>
                <dd class="inline-flex items-center gap-1.5 font-semibold text-foreground">
                  <span>{{ selectedSKU ? t('staticIpBuy.durationLabel', { days: selectedSKU.duration_days }) : '-' }}</span>
                  <Badge
                    v-if="selectedDurationDiscountLabel"
                    variant="success"
                    size="xs"
                    data-testid="static-ip-summary-duration-discount-badge"
                  >
                    {{ selectedDurationDiscountLabel }}
                  </Badge>
                </dd>
              </div>
            </dl>

            <div class="space-y-2">
              <div class="flex items-center justify-between gap-3">
                <span class="text-xs font-semibold text-muted-foreground">
                  {{ t('staticIpBuy.summary.quantity') }}
                </span>
                <div class="inline-flex items-center rounded-full border bg-background p-0.5">
                  <button
                    type="button"
                    data-testid="static-ip-qty-dec"
                    class="flex h-8 w-8 items-center justify-center rounded-full text-foreground transition-colors hover:bg-secondary disabled:cursor-not-allowed disabled:opacity-40 cursor-pointer"
                    :disabled="selection.quantity <= minPurchaseQty"
                    :aria-label="t('staticIpBuy.summary.decreaseQty')"
                    @click="updateQuantity(selection.quantity - 1)"
                  >
                    <Minus class="h-3.5 w-3.5" />
                  </button>
                  <input
                    :value="selection.quantity"
                    type="number"
                    inputmode="numeric"
                    :min="minPurchaseQty"
                    :max="maxPurchaseQty > 0 ? maxPurchaseQty : undefined"
                    data-testid="static-ip-qty-input"
                    class="w-12 bg-transparent text-center font-mono text-sm font-bold tabular-nums text-foreground focus:outline-none"
                    :aria-label="t('staticIpBuy.summary.quantity')"
                    @change="handleQuantityInput"
                  />
                  <button
                    type="button"
                    data-testid="static-ip-qty-inc"
                    class="flex h-8 w-8 items-center justify-center rounded-full text-foreground transition-colors hover:bg-secondary disabled:cursor-not-allowed disabled:opacity-40 cursor-pointer"
                    :disabled="maxPurchaseQty > 0 && selection.quantity >= maxPurchaseQty"
                    :aria-label="t('staticIpBuy.summary.increaseQty')"
                    @click="updateQuantity(selection.quantity + 1)"
                  >
                    <Plus class="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>

              <div
                v-if="selectedSKU?.wholesale_tiers && selectedSKU.wholesale_tiers.length > 0"
                class="rounded-xl border border-emerald-200/70 bg-emerald-50/60 dark:border-emerald-800/60 dark:bg-emerald-950/30 p-3 space-y-1.5"
              >
                <div class="text-[11px] font-semibold text-emerald-700 dark:text-emerald-300">
                  {{ t('staticIpBuy.summary.wholesaleTitle') }}
                </div>
                <div class="flex flex-wrap gap-1.5">
                  <button
                    v-for="tier in selectedSKU.wholesale_tiers"
                    :key="tier.min_quantity"
                    type="button"
                    class="rounded-full border px-2 py-0.5 font-mono text-[11px] tabular-nums transition-colors cursor-pointer"
                    :class="orderPricing.activeWholesaleTier?.min_quantity === tier.min_quantity
                      ? 'border-emerald-600 bg-emerald-600 text-white'
                      : 'border-emerald-300/80 bg-card text-emerald-700 dark:border-emerald-700 dark:text-emerald-300 hover:bg-emerald-100/60'"
                    @click="updateQuantity(tier.min_quantity)"
                  >
                    {{ t('staticIpBuy.summary.wholesaleTierChip', { count: tier.min_quantity, price: formatCompactPrice(tier.unit_price) }) }}
                  </button>
                </div>
                <p
                  v-if="orderPricing.nextWholesaleTier"
                  class="text-[11px] text-emerald-700/90 dark:text-emerald-300/90"
                >
                  {{
                    t('staticIpBuy.summary.nextWholesaleHint', {
                      count: orderPricing.nextWholesaleTier.min_quantity,
                      price: formatPrice(orderPricing.nextWholesaleTier.unit_price, catalogCurrency),
                    })
                  }}
                </p>
              </div>
            </div>

            <div class="border-t pt-4 space-y-2">
              <div class="flex items-center justify-between text-xs text-muted-foreground">
                <span>{{ t('staticIpBuy.summary.unitPrice') }}</span>
                <span class="font-mono font-semibold tabular-nums text-foreground">
                  {{ selectedSKU ? formatPrice(orderPricing.effectiveUnitPrice, catalogCurrency) : '-' }}
                </span>
              </div>

              <div class="flex items-baseline justify-between gap-3">
                <span class="text-sm font-semibold text-foreground">
                  {{ t('staticIpBuy.summary.totalPrice') }}
                </span>
                <div class="text-right">
                  <div
                    class="font-mono text-2xl font-extrabold tracking-tight tabular-nums text-foreground"
                    data-testid="static-ip-total-price"
                  >
                    {{ selectedSKU ? formatPrice(orderPricing.totalPrice, catalogCurrency) : '-' }}
                  </div>
                  <div
                    v-if="orderPricing.savingsTotal"
                    class="font-mono text-[11px] font-medium tabular-nums text-success"
                  >
                    {{ t('staticIpBuy.summary.savedAmount', { amount: formatPrice(orderPricing.savingsTotal, catalogCurrency) }) }}
                  </div>
                </div>
              </div>
            </div>

            <div
              v-if="!canSubmitOrder"
              class="rounded-xl border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs font-medium text-destructive"
              data-testid="static-ip-unavailable-notice"
            >
              {{ t('staticIpBuy.summary.unavailableNotice') }}
            </div>

            <div
              v-else-if="requiresLogin"
              class="rounded-xl border border-warning/30 bg-warning/10 px-3 py-2 text-xs font-medium text-warning"
            >
              {{ t('staticIpBuy.summary.loginRequiredNotice') }}
            </div>

            <div class="space-y-2.5 pt-1">
              <Button
                type="button"
                class="h-12 w-full rounded-full bg-foreground font-semibold text-background hover:bg-foreground/85"
                :disabled="!canSubmitOrder"
                data-testid="static-ip-buy-now"
                @click="handleBuyNow"
              >
                <Zap class="h-4 w-4" aria-hidden="true" />
                {{ requiresLogin ? t('staticIpBuy.actions.loginToBuy') : t('staticIpBuy.actions.buyNow') }}
              </Button>

              <Button
                type="button"
                variant="secondary"
                class="h-11 w-full rounded-full font-semibold"
                :disabled="!canSubmitOrder"
                data-testid="static-ip-add-to-cart"
                @click="handleAddToCart"
              >
                <ShoppingCart class="h-4 w-4" aria-hidden="true" />
                {{ t('staticIpBuy.actions.addToCart') }}
              </Button>
            </div>
          </aside>
        </div>
      </div>
    </div>
  </div>
</template>

<script lang="ts">
import type {
  PublicStaticIPCatalogData,
  PublicStaticIPCity,
  PublicStaticIPCountry,
  PublicStaticIPProductLine,
  PublicStaticIPSKUOption,
  PublicStaticIPWholesaleTier,
} from '../api/staticIp'

export interface StaticIPBuySelection {
  lineId: number | null
  regionCode: string
  countryCode: string | null
  cityCode: string | null
  bandwidthMbps: number | null
  durationDays: number | null
  quantity: number
}

export interface StaticIPBandwidthOption {
  mbps: number
  available: boolean
}

export interface StaticIPOrderPricing {
  baseUnitPrice: string
  effectiveUnitPrice: string
  totalPrice: string
  originalTotalPrice: string | null
  savingsTotal: string | null
  activeWholesaleTier: PublicStaticIPWholesaleTier | null
  nextWholesaleTier: PublicStaticIPWholesaleTier | null
  hasMemberDiscount: boolean
}

const DECIMAL_RE = /^[+-]?\d+(?:\.\d+)?$/

function toCents(value: string | number | null | undefined): number | null {
  if (value === null || value === undefined) return null
  const raw = String(value).trim()
  if (!raw || !DECIMAL_RE.test(raw)) return null
  const neg = raw.startsWith('-')
  const clean = raw.replace(/^[+-]/, '')
  const [intRaw = '0', fracRaw = ''] = clean.split('.')
  const padded = fracRaw.padEnd(3, '0')
  const major = Number(intRaw)
  const minor = Number(padded.slice(0, 2))
  if (!Number.isSafeInteger(major) || !Number.isSafeInteger(minor)) return null
  let total = major * 100 + minor
  if (padded.charAt(2) >= '5') total += 1
  return neg ? -total : total
}

function fromCents(cents: number): string {
  if (!Number.isFinite(cents) || !Number.isSafeInteger(cents)) return '0.00'
  const neg = cents < 0
  const abs = Math.abs(cents)
  const major = Math.floor(abs / 100)
  const minor = String(abs % 100).padStart(2, '0')
  return `${neg ? '-' : ''}${major}.${minor}`
}

export function shouldShowProductLineSwitcher(
  catalog: Pick<PublicStaticIPCatalogData, 'product_lines'> | null | undefined,
): boolean {
  return (catalog?.product_lines?.length ?? 0) > 1
}

export function isCityAvailable(
  city: Pick<PublicStaticIPCity, 'available' | 'stock_status'> | null | undefined,
): boolean {
  return Boolean(city && city.available && city.stock_status !== 'out_of_stock')
}

export function isSKUAvailable(
  sku: Pick<PublicStaticIPSKUOption, 'available' | 'stock_status'> | null | undefined,
): boolean {
  return Boolean(sku && sku.available && sku.stock_status !== 'out_of_stock')
}

export function getCityBandwidthOptions(
  city: Pick<PublicStaticIPCity, 'skus'> | null | undefined,
): StaticIPBandwidthOption[] {
  if (!city || !Array.isArray(city.skus)) return []
  const byBandwidth = new Map<number, boolean>()
  for (const sku of city.skus) {
    const mbps = Math.trunc(Number(sku.bandwidth_mbps || 0))
    if (mbps <= 0) continue
    const prevAvail = byBandwidth.get(mbps) ?? false
    byBandwidth.set(mbps, prevAvail || isSKUAvailable(sku))
  }
  return Array.from(byBandwidth.entries())
    .sort((a, b) => a[0] - b[0])
    .map(([mbps, available]) => ({ mbps, available }))
}

export function shouldShowBandwidthSelector(
  line: Pick<PublicStaticIPProductLine, 'capability_contract' | 'countries'> | null | undefined,
  city: Pick<PublicStaticIPCity, 'skus'> | null | undefined,
): boolean {
  const cityOptions = getCityBandwidthOptions(city)
  if (cityOptions.length > 1) return true

  const contract = line?.capability_contract
  if (contract && typeof contract === 'object') {
    const rawTiers =
      contract.bandwidth_tiers ?? contract.bandwidth_options ?? contract.bandwidth_mbps_options
    if (Array.isArray(rawTiers) && rawTiers.length > 0 && cityOptions.length > 0) {
      return true
    }
  }

  if (line && Array.isArray(line.countries) && cityOptions.length > 0) {
    const lineBandwidths = new Set<number>()
    for (const country of line.countries) {
      for (const c of country.cities ?? []) {
        for (const sku of c.skus ?? []) {
          const mbps = Math.trunc(Number(sku.bandwidth_mbps || 0))
          if (mbps > 0) lineBandwidths.add(mbps)
        }
      }
    }
    if (lineBandwidths.size > 1) return true
  }

  return false
}

export function computeCityPriceDeltas(
  cities: ReadonlyArray<Pick<PublicStaticIPCity, 'code' | 'available' | 'stock_status' | 'min_monthly_price'>>,
): Record<string, string | null> {
  const result: Record<string, string | null> = {}
  if (!cities || cities.length === 0) return result

  let minAvailCents: number | null = null
  let minAllCents: number | null = null

  for (const city of cities) {
    const cents = toCents(city.min_monthly_price)
    if (cents === null || cents <= 0) continue
    if (minAllCents === null || cents < minAllCents) minAllCents = cents
    if (isCityAvailable(city) && (minAvailCents === null || cents < minAvailCents)) {
      minAvailCents = cents
    }
  }

  const baseline = minAvailCents ?? minAllCents
  for (const city of cities) {
    const cents = toCents(city.min_monthly_price)
    if (baseline === null || cents === null || cents <= baseline) {
      result[city.code] = null
    } else {
      result[city.code] = fromCents(cents - baseline)
    }
  }
  return result
}

export function getDurationSKUsForCity(
  city: Pick<PublicStaticIPCity, 'skus'> | null | undefined,
  bandwidthMbps: number | null,
): PublicStaticIPSKUOption[] {
  if (!city || !Array.isArray(city.skus)) return []
  const bwOptions = getCityBandwidthOptions(city)
  const filtered = bwOptions.length > 0 && bandwidthMbps && bandwidthMbps > 0
    ? city.skus.filter((sku) => Math.trunc(Number(sku.bandwidth_mbps || 0)) === bandwidthMbps)
    : city.skus
  return [...filtered].sort((a, b) => a.duration_days - b.duration_days || a.local_sku_id - b.local_sku_id)
}

export function resolveSelectedSKU(
  city: Pick<PublicStaticIPCity, 'skus'> | null | undefined,
  bandwidthMbps: number | null,
  durationDays: number | null,
): PublicStaticIPSKUOption | null {
  const candidates = getDurationSKUsForCity(city, bandwidthMbps)
  if (candidates.length === 0) return null
  if (durationDays !== null) {
    const exact = candidates.find((sku) => sku.duration_days === durationDays)
    if (exact) return exact
  }
  return candidates.find((sku) => isSKUAvailable(sku)) ?? candidates[0] ?? null
}

function clampQty(qty: number, minQty: number, maxQty: number): number {
  const min = Math.max(1, Math.trunc(Number(minQty) || 1))
  let next = Math.max(min, Math.trunc(Number(qty) || min))
  if (maxQty > 0) {
    next = Math.min(next, Math.trunc(maxQty))
  }
  return next
}

export function resolveCatalogSelection(
  catalog: PublicStaticIPCatalogData | null | undefined,
  prev?: Partial<StaticIPBuySelection>,
): StaticIPBuySelection {
  const lines = catalog?.product_lines ?? []
  if (lines.length === 0) {
    return {
      lineId: null,
      regionCode: 'ALL',
      countryCode: null,
      cityCode: null,
      bandwidthMbps: null,
      durationDays: null,
      quantity: 1,
    }
  }

  const line: PublicStaticIPProductLine =
    (prev?.lineId != null ? lines.find((l) => l.id === prev.lineId) : undefined)
    ?? lines.find((l) => l.countries.some((c) => c.available))
    ?? lines[0]!

  const countries = line.countries ?? []
  const hasHot = countries.some((c) => c.is_hot)
  const lineRegionCodes = new Set(countries.map((c) => c.region_code))

  let regionCode = prev?.regionCode || 'ALL'
  if (regionCode === 'HOT' && !hasHot) regionCode = 'ALL'
  if (regionCode !== 'ALL' && regionCode !== 'HOT' && !lineRegionCodes.has(regionCode)) {
    regionCode = 'ALL'
  }

  const visibleCountries = regionCode === 'HOT'
    ? countries.filter((c) => c.is_hot)
    : regionCode === 'ALL'
      ? countries
      : countries.filter((c) => c.region_code === regionCode)

  const countryPool = visibleCountries.length > 0 ? visibleCountries : countries
  const country: PublicStaticIPCountry | null =
    (prev?.countryCode ? countryPool.find((c) => c.code === prev.countryCode) : undefined)
    ?? countryPool.find((c) => c.available)
    ?? countryPool[0]
    ?? null

  const cities = country?.cities ?? []
  const prevCity = prev?.cityCode ? cities.find((c) => c.code === prev.cityCode) : undefined
  const city: PublicStaticIPCity | null =
    (prevCity && isCityAvailable(prevCity) ? prevCity : undefined)
    ?? cities.find((c) => isCityAvailable(c))
    ?? prevCity
    ?? cities[0]
    ?? null

  const bwOptions = getCityBandwidthOptions(city)
  let bandwidthMbps: number | null = null
  if (bwOptions.length > 0) {
    const prevBw = prev?.bandwidthMbps != null
      ? bwOptions.find((b) => b.mbps === prev.bandwidthMbps)
      : undefined
    bandwidthMbps = (prevBw && prevBw.available ? prevBw.mbps : undefined)
      ?? bwOptions.find((b) => b.available)?.mbps
      ?? prevBw?.mbps
      ?? bwOptions[0]!.mbps
  }

  const durationSKUs = getDurationSKUsForCity(city, bandwidthMbps)
  let durationDays: number | null = null
  if (durationSKUs.length > 0) {
    const prevSku = prev?.durationDays != null
      ? durationSKUs.find((s) => s.duration_days === prev.durationDays)
      : undefined
    durationDays = (prevSku && isSKUAvailable(prevSku) ? prevSku.duration_days : undefined)
      ?? durationSKUs.find((s) => isSKUAvailable(s))?.duration_days
      ?? prevSku?.duration_days
      ?? durationSKUs[0]!.duration_days
  }

  const quantity = clampQty(
    prev?.quantity ?? 1,
    line.min_purchase_quantity,
    line.max_purchase_quantity,
  )

  return {
    lineId: line.id,
    regionCode,
    countryCode: country?.code ?? null,
    cityCode: city?.code ?? null,
    bandwidthMbps,
    durationDays,
    quantity,
  }
}

export function calculateStaticIPOrderPricing(
  sku: PublicStaticIPSKUOption | null | undefined,
  quantity: number,
): StaticIPOrderPricing {
  if (!sku) {
    return {
      baseUnitPrice: '0.00',
      effectiveUnitPrice: '0.00',
      totalPrice: '0.00',
      originalTotalPrice: null,
      savingsTotal: null,
      activeWholesaleTier: null,
      nextWholesaleTier: null,
      hasMemberDiscount: false,
    }
  }

  const qty = Math.max(1, Math.trunc(Number(quantity) || 1))
  const baseCents = toCents(sku.unit_price) ?? 0
  const origCents = toCents(sku.original_price)
  const memberCents = toCents(sku.member_price)
  const hasMemberDiscount = Boolean(
    origCents !== null && memberCents !== null && origCents > memberCents,
  )

  const sortedTiers = [...(sku.wholesale_tiers ?? [])]
    .filter((t) => t.min_quantity > 0 && (toCents(t.unit_price) ?? 0) > 0)
    .sort((a, b) => a.min_quantity - b.min_quantity)

  let activeWholesaleTier: PublicStaticIPWholesaleTier | null = null
  let effectiveCents = baseCents

  for (const tier of sortedTiers) {
    const tierCents = toCents(tier.unit_price)
    if (tierCents === null) continue
    if (qty >= tier.min_quantity && tierCents < effectiveCents) {
      effectiveCents = tierCents
      activeWholesaleTier = tier
    }
  }

  const nextWholesaleTier = sortedTiers.find((tier) => {
    const tierCents = toCents(tier.unit_price)
    return tier.min_quantity > qty && tierCents !== null && tierCents < effectiveCents
  }) ?? null

  const totalCents = effectiveCents * qty
  const compareUnitCents = hasMemberDiscount && origCents !== null ? origCents : baseCents
  const compareTotalCents = compareUnitCents * qty
  const savingsCents = compareTotalCents - totalCents

  return {
    baseUnitPrice: fromCents(baseCents),
    effectiveUnitPrice: fromCents(effectiveCents),
    totalPrice: fromCents(totalCents),
    originalTotalPrice: savingsCents > 0 ? fromCents(compareTotalCents) : null,
    savingsTotal: savingsCents > 0 ? fromCents(savingsCents) : null,
    activeWholesaleTier,
    nextWholesaleTier,
    hasMemberDiscount,
  }
}

export function canSubmitStaticIPOrder(
  city: Pick<PublicStaticIPCity, 'available' | 'stock_status'> | null | undefined,
  sku: Pick<PublicStaticIPSKUOption, 'available' | 'stock_status'> | null | undefined,
  quantity: number,
  minQty = 1,
  maxQty = 0,
): boolean {
  if (!isCityAvailable(city) || !isSKUAvailable(sku)) return false
  if (!Number.isInteger(quantity) || quantity < Math.max(1, Math.trunc(minQty || 1))) return false
  if (maxQty > 0 && quantity > Math.trunc(maxQty)) return false
  return true
}

export function extractSafeCapabilitySummary(
  line: Pick<PublicStaticIPProductLine, 'capability_contract'> | null | undefined,
): { protocols: string[]; capabilityKeys: string[] } {
  const contract = line?.capability_contract
  const protocols: string[] = []
  const capabilityKeys: string[] = []

  if (contract && typeof contract === 'object') {
    if (Array.isArray(contract.protocols)) {
      for (const item of contract.protocols) {
        const text = String(item ?? '').trim().toUpperCase()
        if (text && !protocols.includes(text)) protocols.push(text)
      }
    }
    if (contract.supports_udp === true || contract.udp === true) {
      capabilityKeys.push('udp')
    }
    if (
      contract.supports_per_ip_whitelist === true
      || contract.supports_ip_whitelist === true
      || contract.whitelist === true
    ) {
      capabilityKeys.push('whitelist')
    }
    if (contract.supports_change_bandwidth === true) {
      capabilityKeys.push('adjustableBandwidth')
    }
    if (contract.supports_change_password === true || contract.supports_custom_password === true) {
      capabilityKeys.push('passwordReset')
    }
  }

  if (protocols.length === 0) {
    protocols.push('SOCKS5', 'HTTP(S)')
  }

  return { protocols, capabilityKeys }
}

export interface ProductLineDisplayMeta {
  badgeText: string
  badgeStyle: 'primary' | 'neutral'
  bandwidthLabel: string
  bandwidthDesc: string
  useCase: string
  highBandwidth: boolean
  protocols: string[]
  renewCutoffHours: number
  minBandwidthMbps: number | null
  supportsChangePassword: boolean
  supportsChangeBandwidth: boolean
  whitelist: boolean
  supportsUdp: boolean
}

function pickLocalizedContractText(raw: unknown, locale: string): string {
  if (typeof raw === 'string') return raw.trim()
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return ''
  const record = raw as Record<string, unknown>
  const loc = String(locale || '').trim()
  for (const key of [loc, 'zh-CN', 'en-US', 'zh-TW']) {
    if (!key) continue
    const val = record[key]
    if (typeof val === 'string' && val.trim()) return val.trim()
  }
  for (const val of Object.values(record)) {
    if (typeof val === 'string' && val.trim()) return val.trim()
  }
  return ''
}

function resolveLineMinBandwidthMbps(
  line: Pick<PublicStaticIPProductLine, 'countries'> | null | undefined,
): number | null {
  let minMbps: number | null = null
  for (const country of line?.countries ?? []) {
    for (const city of country.cities ?? []) {
      for (const sku of city.skus ?? []) {
        const mbps = Math.trunc(Number(sku.bandwidth_mbps || 0))
        if (mbps > 0 && (minMbps === null || mbps < minMbps)) {
          minMbps = mbps
        }
      }
    }
  }
  return minMbps
}

export function resolveLineMinMonthlyPrice(
  line: Pick<PublicStaticIPProductLine, 'countries'> | null | undefined,
): string | null {
  const countries = line?.countries
  if (!Array.isArray(countries) || countries.length === 0) return null

  let minAvailCents: number | null = null
  let minAllCents: number | null = null

  for (const country of countries) {
    const cents = toCents(country.min_monthly_price)
    if (cents === null || cents <= 0) continue
    if (minAllCents === null || cents < minAllCents) minAllCents = cents
    if (country.available && (minAvailCents === null || cents < minAvailCents)) {
      minAvailCents = cents
    }
  }

  const chosen = minAvailCents ?? minAllCents
  return chosen !== null ? fromCents(chosen) : null
}

export function resolveProductLineDisplayMeta(
  line: Pick<PublicStaticIPProductLine, 'capability_contract' | 'description' | 'renew_cutoff_minutes' | 'countries'> | null | undefined,
  locale = 'zh-CN',
): ProductLineDisplayMeta {
  const contract = line?.capability_contract && typeof line.capability_contract === 'object'
    ? line.capability_contract
    : {}
  const safe = extractSafeCapabilitySummary(line)

  const badgeText = pickLocalizedContractText(contract.badge_text, locale)
  const rawBadgeStyle = String(contract.badge_style ?? '').trim().toLowerCase()
  const highBandwidth = contract.high_bandwidth === true
  const badgeStyle: 'primary' | 'neutral' =
    rawBadgeStyle === 'primary' || (rawBadgeStyle === '' && highBandwidth)
      ? 'primary'
      : 'neutral'

  const bandwidthLabel = pickLocalizedContractText(contract.bandwidth_label, locale)
  const bandwidthDesc = pickLocalizedContractText(contract.bandwidth_desc, locale)
  const useCase =
    pickLocalizedContractText(contract.use_case, locale)
    || pickLocalizedContractText(line?.description, locale)

  const rawCutoffMinutes = Math.trunc(Number(line?.renew_cutoff_minutes ?? 0))
  const effectiveCutoffMinutes = Number.isFinite(rawCutoffMinutes) && rawCutoffMinutes > 0
    ? rawCutoffMinutes
    : 720
  const renewCutoffHours = Math.max(1, Math.ceil(effectiveCutoffMinutes / 60))

  return {
    badgeText,
    badgeStyle,
    bandwidthLabel,
    bandwidthDesc,
    useCase,
    highBandwidth,
    protocols: safe.protocols,
    renewCutoffHours,
    minBandwidthMbps: resolveLineMinBandwidthMbps(line),
    supportsChangePassword: safe.capabilityKeys.includes('passwordReset'),
    supportsChangeBandwidth: safe.capabilityKeys.includes('adjustableBandwidth'),
    whitelist: safe.capabilityKeys.includes('whitelist'),
    supportsUdp: safe.capabilityKeys.includes('udp'),
  }
}

export function shouldShowLineComparisonToggle(
  lines: ReadonlyArray<unknown> | null | undefined,
): boolean {
  return Array.isArray(lines) && lines.length >= 2
}

export function resolveStaticIPBuyTopPaddingClass(template?: string | null): string {
  if (template === 'vault') return 'pt-6'
  if (template === 'atelier') return 'pt-[88px]'
  return 'pt-24'
}

export function resolveStaticIPBuyStickyTopClass(template?: string | null): string {
  if (template === 'vault') return 'lg:top-[90px]'
  if (template === 'atelier') return 'lg:top-[84px]'
  return 'lg:top-24'
}

export function resolveStaticIPBuyBottomPaddingClass(template?: string | null): string {
  if (template === 'vault') return 'pb-[calc(2.5rem+env(safe-area-inset-bottom,0px))] lg:pb-16'
  return 'pb-[calc(5.5rem+env(safe-area-inset-bottom,0px))] lg:pb-16'
}

export function formatCurrencyCompact(amount: string | number | null | undefined, currency: string): string {
  const cents = toCents(amount)
  if (cents === null) return '-'
  const formatted = fromCents(cents).replace(/\.00$/, '')
  const code = String(currency || '').trim().toUpperCase()
  switch (code) {
    case 'CNY':
    case 'JPY':
      return `¥${formatted}`
    case 'USD':
      return `$${formatted}`
    case 'EUR':
      return `€${formatted}`
    case 'GBP':
      return `£${formatted}`
    case 'HKD':
      return `HK$${formatted}`
    case 'TWD':
      return `NT$${formatted}`
    default:
      return code ? `${formatted} ${code}` : formatted
  }
}
</script>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  ChevronDown,
  ChevronRight,
  Gauge,
  Globe,
  Info,
  Lock,
  MapPin,
  Minus,
  Plus,
  Search,
  ShieldCheck,
  ShoppingCart,
  SlidersHorizontal,
  UserCheck,
  X,
  Zap,
} from 'lucide-vue-next'
import { getPublicStaticIPCatalog } from '../api/staticIp'
import { useCartStore, type CartItem } from '../stores/cart'
import { useBuyNowStore } from '../stores/buyNow'
import { useUserAuthStore } from '../stores/userAuth'
import { getActiveTemplate } from '../templates/registry'
import {
  buildStaticIPBuyRedirectPath,
  consumeStaticIPBuySelectionDraft,
  formatDurationDiscountBadge,
  parseStaticIPBuySelectionQuery,
  resolveDurationCardDisplay,
  saveStaticIPBuySelectionDraft,
} from '../utils/staticIp'
import { resolveCountryDisplayName } from '../utils/sku'
import { useLocalized } from '../composables/useProduct'
import { usePageSeo } from '../composables/usePageSeo'
import { toast } from '../composables/useToast'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import BreadcrumbNav from '../components/BreadcrumbNav.vue'
import EmptyState from '../components/EmptyState.vue'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const cartStore = useCartStore()
const buyNowStore = useBuyNowStore()
const userAuthStore = useUserAuthStore()
const { getLocalizedText, siteCurrency, formatPrice } = useLocalized()

usePageSeo({
  canonicalPath: () => route.path,
  title: () => t('staticIpBuy.title'),
  description: () => t('staticIpBuy.subtitle'),
})

const loading = ref(true)
const loadError = ref('')
const catalog = ref<PublicStaticIPCatalogData | null>(null)
const countryQuery = ref('')
const compareOpen = ref(false)

const selection = ref<StaticIPBuySelection>({
  lineId: null,
  regionCode: 'ALL',
  countryCode: null,
  cityCode: null,
  bandwidthMbps: null,
  durationDays: null,
  quantity: 1,
})

const catalogCurrency = computed(() => catalog.value?.currency || siteCurrency.value || 'CNY')
const activeTemplate = computed(() => getActiveTemplate())
const pageTopPaddingClass = computed(() => resolveStaticIPBuyTopPaddingClass(activeTemplate.value))
const pageBottomPaddingClass = computed(() => resolveStaticIPBuyBottomPaddingClass(activeTemplate.value))
const summaryStickyTopClass = computed(() => resolveStaticIPBuyStickyTopClass(activeTemplate.value))

const showProductLineSwitcher = computed(() => shouldShowProductLineSwitcher(catalog.value))
const showCompareToggle = computed(() => shouldShowLineComparisonToggle(catalog.value?.product_lines))
const lineGridClass = computed(() =>
  (catalog.value?.product_lines?.length ?? 0) === 2
    ? 'grid-cols-1 md:grid-cols-2'
    : 'grid-cols-1 md:grid-cols-2 lg:grid-cols-3',
)

const activeLine = computed<PublicStaticIPProductLine | null>(() => {
  const lines = catalog.value?.product_lines ?? []
  if (lines.length === 0) return null
  return lines.find((line) => line.id === selection.value.lineId) ?? lines[0] ?? null
})

const activeLineMeta = computed(() => resolveProductLineDisplayMeta(activeLine.value, locale.value))

const formatLineBandwidthMetric = (meta: ProductLineDisplayMeta): string => {
  if (meta.bandwidthLabel) return meta.bandwidthLabel
  if (meta.minBandwidthMbps) {
    return t('staticIpBuy.bandwidthFrom', { mbps: meta.minBandwidthMbps })
  }
  if (meta.highBandwidth) return t('staticIpBuy.highBandwidthDefaultLabel')
  return t('staticIpBuy.bandwidthStandardFallback')
}

const productLineCards = computed(() =>
  (catalog.value?.product_lines ?? []).map((line) => {
    const meta = resolveProductLineDisplayMeta(line, locale.value)
    const baseTags = extractSafeCapabilitySummary(line).capabilityKeys
    const capabilityTags = meta.highBandwidth ? ['highBandwidth', ...baseTags] : baseTags
    return {
      line,
      meta,
      bandwidthText: formatLineBandwidthMetric(meta),
      minMonthlyPrice: resolveLineMinMonthlyPrice(line),
      capabilityTags,
    }
  }),
)

const regionTabs = computed(() => {
  const line = activeLine.value
  if (!line) return []
  const tabs: Array<{ code: string; label: string }> = [
    { code: 'ALL', label: t('staticIpBuy.regions.all') },
  ]
  if (line.countries.some((c) => c.is_hot)) {
    tabs.push({ code: 'HOT', label: t('staticIpBuy.regions.hot') })
  }
  const presentRegions = new Set(line.countries.map((c) => c.region_code))
  for (const region of catalog.value?.regions ?? []) {
    if (!presentRegions.has(region.code)) continue
    tabs.push({
      code: region.code,
      label: getLocalizedText(region.name) || region.code,
    })
  }
  return tabs
})

const countryDisplayName = (country: PublicStaticIPCountry) =>
  resolveCountryDisplayName(country.code, country.name, locale.value)

const filteredCountries = computed<PublicStaticIPCountry[]>(() => {
  const line = activeLine.value
  if (!line) return []
  let list = line.countries
  if (selection.value.regionCode === 'HOT') {
    list = list.filter((c) => c.is_hot)
  } else if (selection.value.regionCode !== 'ALL') {
    list = list.filter((c) => c.region_code === selection.value.regionCode)
  }

  const q = countryQuery.value.trim().toLowerCase()
  if (!q) return list
  return list.filter((country) => {
    if (country.code.toLowerCase().includes(q)) return true
    if (countryDisplayName(country).toLowerCase().includes(q)) return true
    const localized = getLocalizedText(country.name).toLowerCase()
    if (localized.includes(q)) return true
    return Object.values(country.name || {}).some((val) => String(val || '').toLowerCase().includes(q))
  })
})

const activeCountry = computed<PublicStaticIPCountry | null>(() => {
  const line = activeLine.value
  if (!line) return null
  return line.countries.find((c) => c.code === selection.value.countryCode) ?? null
})

const activeCity = computed<PublicStaticIPCity | null>(() => {
  const country = activeCountry.value
  if (!country) return null
  return country.cities.find((c) => c.code === selection.value.cityCode) ?? null
})

const cityPriceDeltas = computed(() =>
  computeCityPriceDeltas(activeCountry.value?.cities ?? []),
)

const bandwidthOptions = computed(() => getCityBandwidthOptions(activeCity.value))

const showBandwidthSelector = computed(() =>
  shouldShowBandwidthSelector(activeLine.value, activeCity.value),
)

const showHighBandwidthBanner = computed(
  () => !showBandwidthSelector.value && Boolean(activeLineMeta.value.bandwidthLabel || activeLineMeta.value.highBandwidth),
)

const showBandwidthSection = computed(
  () => showBandwidthSelector.value || showHighBandwidthBanner.value,
)

const durationSKUs = computed(() =>
  getDurationSKUsForCity(activeCity.value, selection.value.bandwidthMbps),
)

const formatDurationDiscountLabel = (value: string) =>
  t('staticIpBuy.durationDiscountBadge', { value })

const durationSKUItems = computed(() =>
  durationSKUs.value.map((sku) => ({
    sku,
    display: resolveDurationCardDisplay(sku, locale.value, formatDurationDiscountLabel),
  })),
)

const selectedSKU = computed(() =>
  resolveSelectedSKU(activeCity.value, selection.value.bandwidthMbps, selection.value.durationDays),
)

const selectedDurationDiscountLabel = computed(() => {
  const sku = selectedSKU.value
  if (!sku || !isSKUAvailable(sku)) return null
  return formatDurationDiscountBadge(
    sku.duration_discount_rate,
    locale.value,
    formatDurationDiscountLabel,
  )
})

const minPurchaseQty = computed(() => {
  const min = activeLine.value?.min_purchase_quantity ?? 1
  return min > 0 ? min : 1
})

const maxPurchaseQty = computed(() => {
  const max = activeLine.value?.max_purchase_quantity ?? 0
  return max > 0 ? max : 0
})

const orderPricing = computed(() =>
  calculateStaticIPOrderPricing(selectedSKU.value, selection.value.quantity),
)

const canSubmitOrder = computed(() =>
  canSubmitStaticIPOrder(
    activeCity.value,
    selectedSKU.value,
    selection.value.quantity,
    minPurchaseQty.value,
    maxPurchaseQty.value,
  ),
)

const isMemberOnlyLine = computed(
  () => (activeLine.value?.purchase_type || 'member') !== 'guest',
)

const requiresLogin = computed(
  () => isMemberOnlyLine.value && !userAuthStore.isAuthenticated,
)

const protocolDisplayText = computed(() => activeLineMeta.value.protocols.join(' / '))

const activeBandwidthDisplay = computed(() => {
  if (selectedSKU.value && selectedSKU.value.bandwidth_mbps > 0) {
    return t('staticIp.fields.bandwidthValue', { mbps: selectedSKU.value.bandwidth_mbps })
  }
  if (activeLineMeta.value.bandwidthLabel) return activeLineMeta.value.bandwidthLabel
  if (activeLineMeta.value.highBandwidth) return t('staticIpBuy.highBandwidthDefaultLabel')
  return ''
})

const activeManageRuleText = computed(() => {
  const actions: string[] = [t('staticIpBuy.purchaseNotice.manageActionCopySync')]
  if (activeLineMeta.value.supportsChangePassword) {
    actions.push(t('staticIpBuy.purchaseNotice.manageActionPasswordReset'))
  }
  if (activeLineMeta.value.supportsChangeBandwidth) {
    actions.push(t('staticIpBuy.purchaseNotice.manageActionChangeBandwidth'))
  }
  if (activeLineMeta.value.whitelist) {
    actions.push(t('staticIpBuy.purchaseNotice.manageActionWhitelist'))
  }
  return t('staticIpBuy.purchaseNotice.manageRuleDesc', {
    actions: actions.join(t('staticIpBuy.purchaseNotice.actionSeparator')),
  })
})

const selectedLocationText = computed(() => {
  const parts: string[] = []
  if (activeCountry.value) {
    parts.push(countryDisplayName(activeCountry.value))
  }
  if (activeCity.value) {
    const cityName = getLocalizedText(activeCity.value.name) || activeCity.value.code
    if (!parts.includes(cityName)) parts.push(cityName)
  }
  return parts.length > 0 ? parts.join(' / ') : '-'
})

const categoryLabel = (category?: string) => {
  const key = `staticIpBuy.categories.${category || 'residential'}`
  const translated = t(key)
  return translated === key ? (category || '-') : translated
}

const formatCompactPrice = (amount?: string | null) =>
  formatCurrencyCompact(amount, catalogCurrency.value)

const formatMonthlyFromText = (amount?: string | null) =>
  t('staticIpBuy.monthlyFrom', { price: formatCompactPrice(amount) })

const formatCityDeltaText = (delta: string) =>
  t('staticIpBuy.cityDelta', { price: formatCompactPrice(delta) })

const syncSelection = (overrides: Partial<StaticIPBuySelection>) => {
  selection.value = resolveCatalogSelection(catalog.value, {
    ...selection.value,
    ...overrides,
  })
}

const selectProductLine = (lineId: number) => {
  if (selection.value.lineId === lineId) return
  countryQuery.value = ''
  syncSelection({ lineId })
}

const selectRegion = (regionCode: string) => {
  if (selection.value.regionCode === regionCode) return
  syncSelection({ regionCode })
}

const selectCountry = (countryCode: string) => {
  if (selection.value.countryCode === countryCode) return
  syncSelection({ countryCode, cityCode: null })
}

const selectCity = (cityCode: string) => {
  const target = activeCountry.value?.cities.find((c) => c.code === cityCode)
  if (!isCityAvailable(target)) return
  syncSelection({ cityCode })
}

const selectBandwidth = (mbps: number) => {
  syncSelection({ bandwidthMbps: mbps })
}

const selectDuration = (days: number) => {
  const target = durationSKUs.value.find((s) => s.duration_days === days)
  if (!isSKUAvailable(target)) return
  syncSelection({ durationDays: days })
}

const updateQuantity = (nextQty: number) => {
  const min = minPurchaseQty.value
  let clamped = Math.max(min, Math.trunc(Number(nextQty) || min))
  if (maxPurchaseQty.value > 0) {
    clamped = Math.min(clamped, maxPurchaseQty.value)
  }
  selection.value = { ...selection.value, quantity: clamped }
}

const handleQuantityInput = (event: Event) => {
  const target = event.target as HTMLInputElement | null
  updateQuantity(Number(target?.value ?? minPurchaseQty.value))
}

const buildCartItemPayload = (): CartItem | null => {
  const line = activeLine.value
  const country = activeCountry.value
  const city = activeCity.value
  const sku = selectedSKU.value
  if (!line || !country || !city || !sku) return null

  return {
    productId: sku.local_product_id,
    skuId: sku.local_sku_id,
    skuCode: sku.sku_code,
    skuSpecValues: {
      country_code: country.code,
      country_name: country.name,
      city_code: city.code,
      city_name: city.name,
      bandwidth_mbps: sku.bandwidth_mbps,
      duration_days: sku.duration_days,
    },
    skuUpstreamStock: -1,
    skuStockStatus: sku.stock_status,
    skuStockQuantityHidden: true,
    slug: '',
    productRoute: '/static-ips/buy',
    title: line.name,
    priceAmount: sku.unit_price,
    wholesalePrices: sku.wholesale_tiers?.map((tier) => ({
      sku_id: sku.local_sku_id,
      sku_code: sku.sku_code,
      min_quantity: tier.min_quantity,
      unit_price: tier.unit_price,
    })),
    quantity: selection.value.quantity,
    minPurchaseQuantity: minPurchaseQty.value,
    maxPurchaseQuantity: maxPurchaseQty.value > 0 ? maxPurchaseQty.value : undefined,
    purchaseType: line.purchase_type || 'member',
    fulfillmentType: 'upstream',
  }
}

const ensureAuthenticatedForPurchase = (): boolean => {
  if (!requiresLogin.value) return true
  saveStaticIPBuySelectionDraft(selection.value)
  const redirectPath = buildStaticIPBuyRedirectPath(selection.value, route.query)
  toast.info(t('staticIpBuy.summary.loginRequiredNotice'))
  void router.push({ path: '/auth/login', query: { redirect: redirectPath } })
  return false
}

const handleAddToCart = () => {
  if (!canSubmitOrder.value) return
  if (!ensureAuthenticatedForPurchase()) return
  const payload = buildCartItemPayload()
  if (!payload) return
  cartStore.addItem(payload, selection.value.quantity)
  toast.success(t('toast.addedToCart'))
}

const handleBuyNow = () => {
  if (!canSubmitOrder.value) return
  if (!ensureAuthenticatedForPurchase()) return
  const payload = buildCartItemPayload()
  if (!payload) return
  buyNowStore.setItem(payload)
  void router.push('/checkout?mode=buynow')
}

const loadCatalog = async () => {
  loading.value = true
  loadError.value = ''
  try {
    const response = await getPublicStaticIPCatalog()
    catalog.value = response.data.data ?? null
    const draftSelection = consumeStaticIPBuySelectionDraft()
    const querySelection = parseStaticIPBuySelectionQuery(route.query)
    const restoredSelection = {
      ...(draftSelection ?? {}),
      ...querySelection,
    }
    selection.value = resolveCatalogSelection(catalog.value, restoredSelection)
  } catch (err: any) {
    catalog.value = null
    loadError.value = err?.message || t('staticIpBuy.loadFailed')
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void loadCatalog()
})
</script>
