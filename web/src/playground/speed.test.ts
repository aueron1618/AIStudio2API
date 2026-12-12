import { describe, expect, it } from 'vite-plus/test'
import { computeRequestSpeed } from './speed'

describe('Playground output speed', () => {
  it('excludes the first frame and the delay after the last output', () => {
    expect(
      computeRequestSpeed({
        durationMs: 4700,
        firstEventMs: 1000,
        lastOutputMs: 3500,
        replyTokens: 120,
        firstOutputTokens: 20,
        outputChunks: 10,
      }),
    ).toEqual({ tokensPerSecond: 40 })
  })

  const burst = {
    durationMs: 6500,
    firstEventMs: 5600,
    lastOutputMs: 6000,
    replyTokens: 600,
    firstOutputTokens: 100,
    outputChunks: 6,
  }

  it('reports an upstream burst using time through the last output', () => {
    expect(computeRequestSpeed(burst)).toEqual({ tokensPerSecond: 100, warning: 'buffered' })
  })

  it('reports a streaming stall without discarding the stall time', () => {
    expect(
      computeRequestSpeed({
        durationMs: 25000,
        firstEventMs: 2500,
        lastOutputMs: 22500,
        reasoningTokens: 900,
        replyTokens: 800,
        firstOutputTokens: 100,
        outputChunks: 40,
        reasoningChunks: 10,
        maxChunkGapMs: 11000,
      }),
    ).toEqual({ tokensPerSecond: 80, warning: 'stalled' })
  })

  it.each([{ nonStream: true }, { toolCalls: 1 }])(
    'uses the whole-request estimate for %o',
    (condition) => {
      expect(computeRequestSpeed({ ...burst, ...condition })).toEqual({
        tokensPerSecond: 100,
        note: 'whole_request',
      })
    },
  )
})
