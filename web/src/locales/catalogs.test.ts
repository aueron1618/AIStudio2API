import { describe, expect, it } from 'vite-plus/test'

const frontend = import.meta.glob<{ messages: Record<string, string> }>(
  './{zh-CN,zh-TW,en,ja,ko,fr,de}.ts',
  { eager: true },
)
const server = import.meta.glob<string>('../../../internal/i18n/messages/*.json', {
  eager: true,
  query: '?raw',
  import: 'default',
})

describe('merged translation catalogs', () => {
  it('includes all seven UI and six server translations', () => {
    expect(Object.keys(frontend)).toHaveLength(7)
    expect(Object.keys(server)).toHaveLength(6)
  })

  it.each(Object.entries(frontend))('%s retains local and new settings keys', (_file, catalog) => {
    expect(Object.keys(catalog.messages).sort()).toEqual(
      Object.keys(frontend['./zh-CN.ts']!.messages).sort(),
    )
    for (const key of [
      'app.resizeSidebar',
      'app.expandSidebar',
      'app.collapseSidebar',
      'accounts.cookieSecurity',
      'accounts.cookieMethodBrowser',
      'accounts.cookieMethodHttp',
      'accounts.cookieTaskHelp',
      'error.account_task_canceled',
      'settings.antiTruncationHelp',
      'settings.autoContinuationHelp',
      'settings.apiKeyAccountsHelp',
      'settings.keyAccountsAll',
      'settings.restartInterrupts',
      'settings.restartService',
      'settings.outputContinuationStep',
      'settings.fileSharing',
      'settings.maxHighDemandSwitches',
      'version.verifying',
      'settings.accountOrderHelp',
      'settings.pathPickerTitle',
      'settings.workerCapacityHelp',
      'models.accountsHelp',
      'accounts.drainingRequests',
      'accounts.syncing',
      'access.client.geminiCli',
      'access.client.hermes',
      'access.client.magpie',
      'settings.firstEventHedgeModelsHelp',
      'settings.environmentLocked',
      'settings.stripThoughtSignaturesHelp',
      'settings.unitSeconds',
      'settings.unitMinutes',
      'usage.requestedModel',
      'usage.responseModel',
      'usage.lastOutput',
      'usage.firstOutputTokens',
      'usage.outputChunks',
      'usage.reasoningChunks',
      'usage.maxChunkGap',
      'accounts.byExit',
      'accounts.exitFailed',
      'settings.thinkingGuardHelp',
      'settings.userMessageRewriteHelp',
      'settings.userMessageRewriteOff',
      'settings.firstEventTimeoutHelp',
      'channel.assistant',
      'models.accountRiskHelp',
      'logs.field.continuation',
      'logs.event.thought_signature',
      'logs.speedWarn.buffered',
      'logs.speedWarn.stalled',
      'logs.speedNote.whole_request',
      'access.cap.transcription',
      'pg.videoUnreachable',
      'pg.videoGenerationFailed',
      'pg.generationStopped',
      'pg.videoEmptyDescription',
      'pg.tabGenerating',
      'pg.tokenUsage',
    ]) {
      expect(catalog.messages[key]?.trim(), key).toBeTruthy()
    }
    for (const path of ['/v1', '/build/v1', '/v1beta']) {
      expect(catalog.messages['settings.fixedChannelHelp']).toContain(path)
    }
    expect(catalog.messages['settings.workerCapacityHelp']).toContain('0/1/1/1')
    expect(catalog.messages['settings.warmWorkerLimitHelp']).toContain('30')
    expect(catalog.messages['settings.buildLegacyNotice']).toContain('/build/v1')
    expect(catalog.messages['settings.apiKeyHelp']).toContain('PROXY_API_KEY')
    expect(catalog.messages['accounts.exitsShared']).toContain('{count}')
    expect(catalog.messages['error.config_saved_apply_failed']).toContain('{detail}')
    expect(catalog.messages['settings.restartInterrupts']).toContain('{count}')
    expect(catalog.messages['settings.pendingManagement']).not.toMatch(/API|PROXY_API_KEY/i)
    expect(catalog.messages).not.toHaveProperty(['settings.replyTool'])
    expect(catalog.messages).not.toHaveProperty(['settings.keyAccountsSome'])
    for (const key of [
      'accounts.readBrowser',
      'accounts.readBrowserHelp',
      'accounts.browserHint',
      'accounts.browserEmpty',
    ]) {
      expect(catalog.messages[key]).not.toMatch(/Firefox|BiDi/i)
    }
  })

  it.each(Object.entries(server))(
    '%s is valid JSON without duplicate or lost local boolean keys',
    (_file, source) => {
      const catalog = JSON.parse(source) as Record<string, string>
      expect(catalog['\u8d26\u6237\u4efb\u52a1\u5df2\u53d6\u6d88']).toBeTruthy()
      expect(catalog['\u8d26\u6237\u4efb\u52a1\u5df2\u53d6\u6d88\u6216\u8d85\u65f6']).toBeTruthy()
      const keys = [...source.matchAll(/^\s*("(?:[^"\\]|\\.)*")\s*:/gm)].map(
        (match) => JSON.parse(match[1]!) as string,
      )
      expect(new Set(keys).size).toBe(keys.length)
      const suffix = ' \u5fc5\u987b\u662f true \u6216 false'
      for (const key of ['ANTI_TRUNCATION', 'AUTO_CONTINUATION', 'CONTINUATION_REWRITE']) {
        expect(catalog[key + suffix]).toContain(key)
      }
      expect(catalog['%s' + suffix]).toContain('{0}')
      for (const key of [
        '函数调用之后上游结束生成 | 错误=%s',
        '非空=%d',
        '页面 %s 返回 HTTP %d',
        '分享 Drive 文件: %w',
        '音频不是有效 Base64',
        '%w: Live 的对话轮只支持文本与 inlineData part',
        '\u8bfb\u53d6\u6d4f\u89c8\u5668\u8bed\u8a00\u4e0e\u65f6\u533a: %w',
        '\u751f\u6210\u670d\u52a1\u542f\u52a8 | 1/2 | \u51c6\u5907\u6a21\u578b\u76ee\u5f55 | \u7f13\u5b58=%d',
        '\u7f3a\u5c11 trajectory ID',
        '\u4e0b\u8f7d IP \u5e93\u5931\u8d25',
      ]) {
        expect(catalog[key]?.trim(), key).toBeTruthy()
      }
    },
  )
})
