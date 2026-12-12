import { afterEach, describe, expect, it, vi } from 'vite-plus/test'
import { reactive } from 'vue'
import type { AdminLog, UsageRecord } from '@/types'
import { displayModelName, showSeparateToolCalls, useUsageFormat } from './format'
import { mountSetup } from '@/test-component'
import LogLine from '../LogLine.vue'
import RequestLogCard from '../RequestLogCard.vue'
import RecordDrawer from './RecordDrawer.vue'

vi.mock('@/desktop', () => ({ keepPage: () => () => {} }))
vi.mock('@/i18n', () => ({
  useI18n: () => ({
    locale: { value: 'en' },
    t: (key: string) => key,
    logText: (text: string) => text,
  }),
}))
afterEach(() => vi.unstubAllGlobals())

const prefix = '\u6297\u622a\u65ad-'

describe('usage model display names', () => {
  it('normalizes log model labels without mutating requested, resolved or response identity', () => {
    const identity = Object.freeze({
      requested_model: `models/${prefix}alias(high)-search`,
      model: `${prefix}resolved-model`,
      response_model: 'actual-response-model',
    })
    const instance = mountSetup<{ fields: { key: string; value: string }[] }>(LogLine, {
      entry: {
        time: '2026-11-24T00:00:00Z',
        level: 'INFO',
        source: 'fixture',
        message: 'fixture',
        event: 'request.completed',
        fields: Object.entries(identity).map(([key, value]) => ({ key, value })),
      },
    })
    try {
      const fields = Object.fromEntries(instance.state.fields.map(({ key, value }) => [key, value]))
      expect(fields.requested_model).toBe('models/alias(high)-search')
      expect(fields.model).toBe('resolved-model')
      expect(fields.response_model).toBe('actual-response-model')
    } finally {
      instance.unmount()
    }
    expect(identity.requested_model).toBe(`models/${prefix}alias(high)-search`)
    expect(identity.model).toBe(`${prefix}resolved-model`)
  })

  it.each([
    [`${prefix}gemini-2.5-pro`, 'gemini-2.5-pro'],
    [`models/${prefix}gemini-2.5-pro`, 'models/gemini-2.5-pro'],
    [`${prefix}mapped-model-search(high)`, 'mapped-model-search(high)'],
    [`models/${prefix}mapped-model(high)-search`, 'models/mapped-model(high)-search'],
    [`${prefix}${prefix}gemini-2.5-pro`, `${prefix}gemini-2.5-pro`],
  ])('removes only the reserved leading prefix from %s', (value, expected) => {
    expect(displayModelName(value)).toBe(expected)
  })

  it.each([
    '',
    'gemini-2.5-pro',
    'models/gemini-2.5-pro',
    'mapped-model-search(high)',
    'models/mapped-model(high)-search',
    `custom-${prefix}gemini-2.5-pro`,
    `providers/google/models/${prefix}gemini-2.5-pro`,
  ])('preserves ordinary names and embedded prefix text: %s', (value) => {
    expect(displayModelName(value)).toBe(value)
  })
})

describe('usage tool-call counts', () => {
  it.each(['completed', 'failed', 'limited', 'blocked', 'cancelled'])(
    'shows actual calls independently of the %s state',
    (state) => {
      expect(
        showSeparateToolCalls({ state, tool_calls: 2, requested_model: 'gemini-2.5-pro' }),
      ).toBe(true)
    },
  )

  it.each([`${prefix}gemini-2.5-pro`, `models/${prefix}mapped-model-search(high)`])(
    'shows the recorded zero for anti-truncation requests: %s',
    (requested_model) => {
      const record = Object.freeze({ state: 'completed', tool_calls: 0, requested_model })
      expect(showSeparateToolCalls(record)).toBe(true)
      expect(record.tool_calls).toBe(0)
      expect(record.requested_model).toBe(requested_model)
    },
  )

  it.each([0, 1, 2])('does not duplicate the tool_calls badge for count %s', (tool_calls) => {
    expect(
      showSeparateToolCalls({
        state: 'tool_calls',
        tool_calls,
        requested_model: `${prefix}gemini-2.5-pro`,
      }),
    ).toBe(false)
  })

  it.each(['', 'gemini-2.5-pro', 'models/gemini-2.5-pro', `custom-${prefix}gemini-2.5-pro`])(
    'keeps zero-count ordinary requests unchanged: %s',
    (requested_model) => {
      expect(showSeparateToolCalls({ state: 'completed', tool_calls: 0, requested_model })).toBe(
        false,
      )
    },
  )

  it('uses only the original requested model to identify anti-truncation', () => {
    const record = {
      state: 'failed',
      tool_calls: 0,
      requested_model: 'gemini-2.5-pro',
      model: `${prefix}gemini-2.5-pro`,
      response_model: `${prefix}gemini-2.5-pro`,
    }
    expect(showSeparateToolCalls(record)).toBe(false)
  })
})

describe('usage output speed', () => {
  it.each([
    [12.34, '12.3'],
    [12.35, '12.4'],
    [1_234.56, '1,234.6'],
    [0.06, '0.1'],
    [0.04, '0'],
  ] as const)('formats the existing average %s to one decimal place', (value, expected) => {
    expect(useUsageFormat().outputSpeed(value)).toBe(expected)
  })

  it.each([undefined, null, 0, -1, NaN, Infinity, -Infinity])(
    'leaves missing, zero and invalid averages unavailable: %s',
    (value) => {
      expect(useUsageFormat().outputSpeed(value)).toBe('—')
    },
  )

  it('uses the supplied log average regardless of token counts and first-event timing', () => {
    const record = Object.freeze({
      average_tokens_per_second: 73.26,
      reply_tokens: 100,
      reasoning_tokens: 900,
      total_tokens: 2_000,
      duration_ms: 5_000,
      first_event_ms: 2_000,
    })
    const { outputSpeed } = useUsageFormat()
    expect(outputSpeed(record.average_tokens_per_second)).toBe('73.3')
    const sameAverage = { ...record, reply_tokens: 0, reasoning_tokens: 0, first_event_ms: 0 }
    expect(outputSpeed(sameAverage.average_tokens_per_second)).toBe('73.3')
    expect(record.average_tokens_per_second).toBe(73.26)
  })

  it('does not infer an average when the API result is missing', () => {
    const record = {
      average_tokens_per_second: undefined,
      reply_tokens: 100,
      reasoning_tokens: 900,
      duration_ms: 5_000,
      first_event_ms: 2_000,
    }
    expect(useUsageFormat().outputSpeed(record.average_tokens_per_second)).toBe('—')
  })

  it('shows the server warning before the speed note without changing recorded parameters', () => {
    vi.stubGlobal('window', { clearInterval, setInterval })
    const request = reactive<NonNullable<AdminLog['request']>>({
      id: 'request-1',
      state: 'completed',
      method: 'POST',
      path: '/v1/chat/completions',
      parameters: { client: { temperature: 0.4 }, upstream: { temperature: 0.3 } },
      usage: {
        input_tokens: 12,
        cached_tokens: 0,
        reasoning_tokens: 0,
        reply_tokens: 100,
        output_tokens: 100,
        total_tokens: 112,
        average_tokens_per_second: 23,
        speed_note: 'whole_request',
        speed_warning: 'buffered',
      },
    })
    const entry: AdminLog = {
      time: '2026-12-07T00:00:00Z',
      level: 'INFO',
      source: 'request',
      message: 'fixture',
      event: 'request.finished',
      request,
    }
    const instance = mountSetup<{
      speedTooltipText: string
      request: NonNullable<AdminLog['request']>
    }>(RequestLogCard, { row: { key: request.id, entry, events: [entry] }, open: false })
    try {
      expect(instance.state.speedTooltipText).toBe('logs.speedWarn.buffered')
      delete request.usage!.speed_warning
      expect(instance.state.speedTooltipText).toBe('logs.speedNote.whole_request')
      expect(instance.state.request.parameters).toEqual({
        client: { temperature: 0.4 },
        upstream: { temperature: 0.3 },
      })
      expect(instance.state.request.usage?.average_tokens_per_second).toBe(23)
    } finally {
      instance.unmount()
    }
  })
})

describe('usage stream detail', () => {
  it('only shows recorded chunk measurements for authorized requests', () => {
    const record = reactive<Partial<UsageRecord>>({
      id: 'request-1',
      model: 'fixture',
      requested_model: 'fixture',
      response_model: '',
      status: 200,
      first_event_ms: 50,
      duration_ms: 1_000,
      proof_ms: 0,
    })
    const instance = mountSetup<{ summary: { label: string; value: string }[] }>(RecordDrawer, {
      record,
    })
    try {
      const summaryValue = (label: string) =>
        instance.state.summary.find((item) => item.label === `usage.${label}`)?.value
      expect(summaryValue('outputChunks')).toBeUndefined()
      Object.assign(record, {
        last_output_ms: 500,
        first_output_tokens: 8,
        output_chunks: 4,
        reasoning_chunks: 0,
        max_chunk_gap_ms: 200,
      })
      expect(summaryValue('lastOutput')).toBe('500 ms')
      expect(summaryValue('firstOutputTokens')).toBe('8')
      expect(summaryValue('outputChunks')).toBe('4')
      expect(summaryValue('reasoningChunks')).toBe('0')
      expect(summaryValue('maxChunkGap')).toBe('200 ms')
      record.status = 401
      expect(summaryValue('outputChunks')).toBeUndefined()
      expect(summaryValue('lastOutput')).toBeUndefined()
    } finally {
      instance.unmount()
    }
  })
})

describe('request duration in seconds', () => {
  it.each([
    [250, '0.25 sec'],
    [1_234, '1.23 sec'],
    [12_500, '12.5 sec'],
    [125_250, '125.25 sec'],
  ] as const)('always formats %s milliseconds in seconds', (value, expected) => {
    expect(useUsageFormat().durationSeconds(value)).toBe(expected)
  })

  it.each([0, -1, NaN, Infinity, -Infinity])('keeps unavailable duration %s empty', (value) => {
    expect(useUsageFormat().durationSeconds(value)).toBe('—')
  })
})
