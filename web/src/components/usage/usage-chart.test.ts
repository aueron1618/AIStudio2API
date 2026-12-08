import { expect, it } from 'vite-plus/test'
import { nextTick, reactive } from 'vue'
import { mountSetup } from '@/test-component'
import UsageChart from './UsageChart.vue'

function mountChart(values: number[], axis: { minInterval?: number } = {}) {
  const series = [{ name: 'Requests', type: 'bar', color: 'blue', data: values }]
  const spec = reactive({
    labels: values.map((_, index) => String(index)),
    series,
    theme: { axis: '', grid: '', line: '', surface: '', text: '' },
    leftAxis: { formatter: String, ...axis },
    axisPointer: 'shadow',
    ariaLabel: 'Traffic',
    tooltip: (index: number, visible: typeof series) => ({
      title: String(index),
      rows: visible.map(({ name, color, data }) => ({
        name,
        color,
        text: String(data[index] ?? 0),
      })),
    }),
  })
  const instance = mountSetup<{
    width: number
    height: number
    onPointerMove(event: Partial<PointerEvent>): void
    hoverIndex: number | null
    tooltipData: ReturnType<typeof spec.tooltip> | null
    leftScale: { ticks: number[] }
  }>(UsageChart, { spec, hidden: [], focused: null })
  return { ...instance, spec }
}

it('keeps the stationary pointer and tooltip on an existing bucket after a report shrinks', async () => {
  const { state, spec, unmount } = mountChart([1, 2, 3, 4, 5])
  try {
    state.width = 600
    state.height = 320
    const currentTarget = Object.assign(new EventTarget(), {
      getBoundingClientRect: () => ({ left: 0, top: 0 }),
    })
    state.onPointerMove({ currentTarget, clientX: 300, clientY: 120 })
    expect(state.hoverIndex).toBe(2)
    expect(state.tooltipData?.rows[0]?.text).toBe('3')

    spec.labels = ['0']
    spec.series[0]!.data = [7]
    await nextTick()
    expect(state.hoverIndex).toBe(0)
    expect(state.tooltipData).toMatchObject({ title: '0', rows: [{ text: '7' }] })

    spec.labels = []
    spec.series[0]!.data = []
    await nextTick()
    expect(state.hoverIndex).toBeNull()
    expect(state.tooltipData).toBeNull()
  } finally {
    unmount()
  }
})

it.each([
  [1, {}, [0, 0.2, 0.4, 0.6, 0.8, 1]],
  [1, { minInterval: 1 }, [0, 1]],
  [11, {}, [0, 2, 4, 6, 8, 10, 12]],
  [12, { minInterval: 1 }, [0, 2, 4, 6, 8, 10, 12]],
] as const)('preserves the count ticks for peak %i and axis %o', (peak, axis, ticks) => {
  const { state, unmount } = mountChart([peak], axis)
  try {
    expect(state.leftScale.ticks).toEqual(ticks)
  } finally {
    unmount()
  }
})
