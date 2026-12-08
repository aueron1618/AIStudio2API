<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from '@/i18n'
import { readPreference, writePreference } from '@/preference'
import { useTheme } from '@/theme'
import type { UsageDimension, UsageReport } from '@/types'
import UiSelect from '../UiSelect.vue'
import ChartLegend from './ChartLegend.vue'
import UsageChart, {
  type ChartSeries,
  type ChartSpec,
  type ChartTooltipData,
} from './UsageChart.vue'
import { useUsageFormat } from './format'
import { assignColors, otherColor, successRate } from './model'

const props = defineProps<{
  report: UsageReport
  stack: UsageDimension
  // dimensions 是可选的堆叠维度
  dimensions: UsageDimension[]
}>()
const emit = defineEmits<{ 'update:stack': [value: UsageDimension] }>()

const { t } = useI18n()
const { theme: uiTheme } = useTheme()
const { compact, integer, duration, percent, bucketLabel, dimensionLabel } = useUsageFormat()
const root = useTemplateRef<HTMLElement>('root')

type ChartKey = 'overview' | 'latency' | 'tokens'
// visible 标记已进入视口的图表绘图区
const visible = reactive<Record<ChartKey, boolean>>({
  overview: false,
  latency: false,
  tokens: false,
})
let observer: IntersectionObserver

onMounted(() => {
  observer = new IntersectionObserver((entries) => {
    for (const entry of entries) {
      if (!entry.isIntersecting) continue
      visible[(entry.target as HTMLElement).dataset.chart as ChartKey] = true
      observer.unobserve(entry.target)
    }
  })
  root.value!.querySelectorAll('[data-chart]').forEach((figure) => observer.observe(figure))
})
onUnmounted(() => observer.disconnect())

const metric = ref<'requests' | 'tokens'>(
  readPreference('usage.trafficMetric', 'requests', (value) =>
    ['requests', 'tokens'].includes(value as string),
  ),
)
watch(metric, (value) => writePreference('usage.trafficMetric', value))
const view = ref<'traffic' | 'outcomes'>(
  readPreference('usage.overviewMode', 'traffic', (value) =>
    ['traffic', 'outcomes'].includes(value as string),
  ),
)

// hidden 是各图在图例中关闭的序列名
const hidden = reactive<Record<ChartKey, string[]>>({
  overview: [],
  latency: [],
  tokens: [],
})
// focused 是图例悬停高亮的序列名
const focused = reactive<Record<ChartKey, string | null>>({
  overview: null,
  latency: null,
  tokens: null,
})

watch(view, (value) => {
  hidden.overview = []
  focused.overview = null
  writePreference('usage.overviewMode', value)
})

// legendItems 返回页面图例的条目
function legendItems(spec: ChartSpec): { name: string; color: string }[] {
  return spec.series.map((item) => ({ name: item.name, color: item.color }))
}

// toggle 切换一个序列的显示
function toggle(key: ChartKey, name: string): void {
  hidden[key] = hidden[key].includes(name)
    ? hidden[key].filter((item) => item !== name)
    : [...hidden[key], name]
}

// focus 在悬停图例时突出对应序列，离开时恢复
function focus(key: ChartKey, name: string | null): void {
  focused[key] = name
}

const theme = computed(() =>
  uiTheme.value === 'light'
    ? {
        axis: '#57606a',
        grid: '#eef1f5',
        line: '#d0d7de',
        surface: '#ffffff',
        text: '#1f2328',
      }
    : {
        axis: '#6b7280',
        grid: '#21262d',
        line: '#30363d',
        surface: '#1c2128',
        text: '#c9d1d9',
      },
)

const labels = computed(() => {
  const { buckets, bucket_seconds: seconds, from, to } = props.report
  const multiDay = new Date(to).getTime() - new Date(from).getTime() > 86_400_000
  return buckets.map((bucket) => bucketLabel(bucket.at, seconds, multiDay))
})

// barData 把柱状序列的零值写成 null，零高的柱不生成图形元素，提示框仍按 0 显示
const barData = (values: number[]): (number | null)[] => values.map((value) => value || null)

// buildTooltip 生成坐标轴提示框数据，可按数值降序并追加合计
function buildTooltip(
  index: number,
  visibleSeries: ChartSeries[],
  format: (value: number, series: ChartSeries) => string,
  options: { sort?: boolean; total?: boolean } = {},
): ChartTooltipData | null {
  const entries = visibleSeries
    .map((series) => {
      const raw = series.data[index]
      const value = series.type === 'bar' ? (raw ?? 0) : raw
      return { series, value }
    })
    .filter(
      (entry): entry is { series: ChartSeries; value: number } =>
        entry.value !== null && entry.value !== undefined,
    )
  if (entries.length === 0) return null
  if (options.sort) entries.sort((a, b) => b.value - a.value)
  const rows = entries.map((entry) => ({
    name: entry.series.name,
    color: entry.series.color,
    text: format(entry.value, entry.series),
  }))
  const total =
    options.total && entries[0]
      ? {
          label: t('usage.total'),
          text: format(
            entries.reduce((sum, entry) => sum + entry.value, 0),
            entries[0].series,
          ),
        }
      : undefined
  return { title: labels.value[index] ?? '', rows, total }
}

const overviewSpec = computed<ChartSpec>(() => {
  const { buckets, series, stack_by: stackBy } = props.report
  if (view.value === 'traffic') {
    const colors = assignColors(series.filter((item) => !item.other).map((item) => item.key))
    const usedNames = new Set<string>()
    const uniqueName = (item: (typeof series)[number]): string => {
      const baseName = item.other ? t('usage.other') : dimensionLabel(stackBy, item.key)
      let name = baseName
      if (usedNames.has(name)) name = item.other ? `${baseName} (…)` : `${baseName} (${item.key})`
      let suffix = 2
      while (usedNames.has(name)) {
        name = `${baseName} (${suffix++})`
      }
      usedNames.add(name)
      return name
    }
    return {
      labels: labels.value,
      theme: theme.value,
      leftAxis: { formatter: compact },
      axisPointer: 'shadow',
      ariaLabel: t('usage.chartTraffic'),
      tooltip: (index, visibleSeries) =>
        buildTooltip(index, visibleSeries, (value) => integer(value), { sort: true, total: true }),
      series: series.map((item) => ({
        name: uniqueName(item),
        type: 'bar',
        stack: 'traffic',
        barMaxWidth: 22,
        color: item.other ? otherColor : colors.get(item.key)!,
        data: barData(metric.value === 'tokens' ? item.tokens : item.requests),
      })),
    }
  }
  const rateName = t('usage.successRate')
  const rates = buckets.map((item) => {
    const value = successRate(item)
    return value === null ? null : Math.round(value * 1000) / 10
  })
  const rate = (value: number) => percent(value / 100, 0)
  const bar = (name: string, color: string, data: number[]): ChartSeries => ({
    name,
    type: 'bar',
    stack: 'outcomes',
    barMaxWidth: 22,
    color,
    data: barData(data),
  })
  return {
    labels: labels.value,
    theme: theme.value,
    leftAxis: { formatter: compact, minInterval: 1 },
    rightAxis: { min: 0, max: 100, formatter: rate },
    axisPointer: 'shadow',
    ariaLabel: t('usage.chartOutcomes'),
    tooltip: (index, visibleSeries) =>
      buildTooltip(index, visibleSeries, (value, item) =>
        item.name === rateName ? percent(value / 100) : integer(value),
      ),
    series: [
      bar(
        t('usage.succeeded'),
        '#22c55e',
        buckets.map((item) => item.succeeded),
      ),
      bar(
        t('usage.rateLimited'),
        '#f59e0b',
        buckets.map((item) => item.rate_limited),
      ),
      bar(
        t('usage.otherErrors'),
        '#ef4444',
        buckets.map((item) => item.failed - item.rate_limited),
      ),
      bar(
        t('usage.canceled'),
        otherColor,
        buckets.map((item) => item.canceled),
      ),
      {
        name: rateName,
        type: 'line',
        yAxisIndex: 1,
        color: '#60a5fa',
        data: rates,
      },
    ],
  }
})

// durationSteps 是耗时坐标轴可选的刻度间隔，单位毫秒
const durationSteps = [
  100, 200, 500, 1_000, 2_000, 5_000, 10_000, 15_000, 30_000, 60_000, 120_000, 300_000, 600_000,
  900_000, 1_800_000, 3_600_000,
]

// latencyRows 是耗时分位表的各行，排队只有平均值，分位列为 null
const latencyRows = computed(() => {
  const { duration: total, first_event: first, queue_avg_ms: queue } = props.report.totals
  return [
    {
      label: t('usage.duration'),
      help: t('usage.durationHelp'),
      values: [total.p50_ms, total.p95_ms, total.p99_ms, total.avg_ms],
    },
    {
      label: t('usage.firstEvent'),
      help: t('usage.firstEventHelp'),
      values: [first.p50_ms, first.p95_ms, first.p99_ms, first.avg_ms],
    },
    { label: t('usage.queue'), help: t('usage.queueHelp'), values: [null, null, null, queue] },
  ]
})

// axisDuration 格式化耗时坐标轴刻度，零刻度显示 0
const axisDuration = (value: number): string => (value === 0 ? '0' : duration(value))

const latencySpec = computed<ChartSpec>(() => {
  const { buckets, totals } = props.report
  const zeroToNull = (value: number) => (value > 0 ? Math.round(value) : null)
  const peak = Math.max(
    totals.duration.p95_ms,
    ...buckets.flatMap((item) => [item.duration.p95_ms, item.first_event.p95_ms]),
  )
  const step = durationSteps.find((item) => peak / item <= 5) ?? 3_600_000
  const line = (name: string, color: string, data: (number | null)[]): ChartSeries => ({
    name,
    type: 'line',
    color,
    data,
  })
  return {
    labels: labels.value,
    theme: theme.value,
    leftAxis: {
      formatter: axisDuration,
      ...(peak > 0 ? { interval: step, max: Math.ceil(peak / step) * step } : {}),
    },
    rightPadding: totals.duration.p95_ms > 0 ? 72 : 8,
    axisPointer: 'line',
    ariaLabel: t('usage.chartLatency'),
    tooltip: (index, visibleSeries) =>
      buildTooltip(index, visibleSeries, (value) => duration(value)),
    series: [
      line(
        `${t('usage.duration')} P50`,
        '#60a5fa',
        buckets.map((item) => zeroToNull(item.duration.p50_ms)),
      ),
      {
        ...line(
          `${t('usage.duration')} P95`,
          '#a78bfa',
          buckets.map((item) => zeroToNull(item.duration.p95_ms)),
        ),
        markLine:
          totals.duration.p95_ms > 0
            ? {
                value: Math.round(totals.duration.p95_ms),
                color: '#a78bfa',
                label: `P95\n${duration(totals.duration.p95_ms)}`,
              }
            : undefined,
      },
      line(
        `${t('usage.firstEvent')} P95`,
        '#34d399',
        buckets.map((item) => zeroToNull(item.first_event.p95_ms)),
      ),
    ],
  }
})

const tokensSpec = computed<ChartSpec>(() => {
  const buckets = props.report.buckets
  const area = (name: string, color: string, data: number[]): ChartSeries => ({
    name,
    type: 'line',
    stack: 'tokens',
    color,
    lineWidth: 1.5,
    areaOpacity: 0.35,
    data,
  })
  return {
    labels: labels.value,
    theme: theme.value,
    leftAxis: { formatter: compact },
    axisPointer: 'line',
    ariaLabel: t('usage.chartTokens'),
    tooltip: (index, visibleSeries) =>
      buildTooltip(index, visibleSeries, (value) => compact(value), { total: true }),
    series: [
      area(
        t('usage.input'),
        '#60a5fa',
        buckets.map((item) => item.input_tokens),
      ),
      area(
        t('usage.reasoning'),
        '#a78bfa',
        buckets.map((item) => item.reasoning_tokens),
      ),
      area(
        t('usage.reply'),
        '#34d399',
        buckets.map((item) => item.reply_tokens),
      ),
    ],
  }
})
</script>

<template>
  <div ref="root" class="@container min-w-0">
    <div class="grid grid-cols-1 gap-4 @min-[56rem]:grid-cols-2">
      <figure class="min-w-0 rounded-lg border border-line bg-panel p-4 @min-[56rem]:col-span-2">
        <div class="mb-2 flex flex-wrap items-center gap-2">
          <figcaption class="mr-auto inline-flex rounded-md border border-line bg-canvas p-0.5">
            <button
              v-for="item in ['traffic', 'outcomes'] as const"
              :key="item"
              type="button"
              :aria-pressed="view === item"
              class="rounded px-3 py-1 text-sm font-semibold transition-colors"
              :class="view === item ? 'bg-raised text-white' : 'text-gray-400 hover:text-gray-200'"
              @click="view = item"
            >
              {{ t(item === 'traffic' ? 'usage.chartTraffic' : 'usage.chartOutcomes') }}
            </button>
          </figcaption>
          <UiSelect
            v-if="view === 'traffic'"
            :model-value="stack"
            :aria-label="t('usage.stackBy')"
            class="w-32 rounded-md border border-line bg-canvas px-2 py-1 text-xs text-gray-200"
            @update:model-value="emit('update:stack', $event as UsageDimension)"
          >
            <option v-for="item in dimensions" :key="item" :value="item">
              {{ t(`usage.dimension.${item}`) }}
            </option>
          </UiSelect>
          <div
            v-if="view === 'traffic'"
            class="inline-flex rounded-md border border-line bg-canvas p-0.5"
            role="radiogroup"
            :aria-label="t('usage.chartTraffic')"
          >
            <button
              v-for="item in ['requests', 'tokens'] as const"
              :key="item"
              type="button"
              role="radio"
              :aria-checked="metric === item"
              class="rounded px-2.5 py-0.5 text-xs transition-colors"
              :class="
                metric === item ? 'bg-raised text-white' : 'text-gray-400 hover:text-gray-200'
              "
              @click="metric = item"
            >
              {{ t(item === 'requests' ? 'usage.metricRequests' : 'usage.metricTokens') }}
            </button>
          </div>
        </div>
        <ChartLegend
          :items="legendItems(overviewSpec)"
          :hidden="hidden.overview"
          @toggle="toggle('overview', $event)"
          @focus="focus('overview', $event)"
        />
        <div data-chart="overview" class="h-80">
          <UsageChart
            v-if="visible.overview"
            :spec="overviewSpec"
            :hidden="hidden.overview"
            :focused="focused.overview"
          />
        </div>
      </figure>
      <figure class="flex min-w-0 flex-col rounded-lg border border-line bg-panel p-4">
        <figcaption class="mb-2 text-sm font-semibold text-gray-200">
          {{ t('usage.chartLatency') }}
        </figcaption>
        <table class="mb-3 w-full text-xs tabular-nums">
          <thead class="text-gray-500">
            <tr>
              <th scope="col" class="py-1 pr-2 text-left font-normal">
                <span class="sr-only">{{ t('usage.metric') }}</span>
              </th>
              <th
                v-for="column in ['P50', 'P95', 'P99', t('usage.average')]"
                :key="column"
                scope="col"
                class="py-1 pl-2 text-right font-normal"
              >
                {{ column }}
              </th>
            </tr>
          </thead>
          <tbody class="text-gray-300">
            <tr v-for="row in latencyRows" :key="row.label" class="border-t border-line/60">
              <th scope="row" class="py-1 pr-2 text-left font-normal text-gray-400">
                <span
                  v-tooltip="row.help"
                  class="cursor-help underline decoration-gray-700 decoration-dotted underline-offset-4"
                  >{{ row.label }}</span
                >
              </th>
              <td
                v-for="(value, index) in row.values"
                :key="index"
                class="py-1 pl-2 text-right whitespace-nowrap"
              >
                {{ value === null ? '' : duration(value) }}
              </td>
            </tr>
          </tbody>
        </table>
        <ChartLegend
          :items="legendItems(latencySpec)"
          :hidden="hidden.latency"
          @toggle="toggle('latency', $event)"
          @focus="focus('latency', $event)"
        />
        <div data-chart="latency" class="min-h-60 flex-1">
          <UsageChart
            v-if="visible.latency"
            :spec="latencySpec"
            :hidden="hidden.latency"
            :focused="focused.latency"
          />
        </div>
      </figure>
      <figure class="flex min-w-0 flex-col rounded-lg border border-line bg-panel p-4">
        <figcaption class="mb-2 text-sm font-semibold text-gray-200">
          {{ t('usage.chartTokens') }}
        </figcaption>
        <ChartLegend
          :items="legendItems(tokensSpec)"
          :hidden="hidden.tokens"
          @toggle="toggle('tokens', $event)"
          @focus="focus('tokens', $event)"
        />
        <div data-chart="tokens" class="min-h-56 flex-1">
          <UsageChart
            v-if="visible.tokens"
            :spec="tokensSpec"
            :hidden="hidden.tokens"
            :focused="focused.tokens"
          />
        </div>
      </figure>
    </div>
  </div>
</template>
