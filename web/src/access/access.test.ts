import { nextTick, reactive, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vite-plus/test'
import { messages } from '@/locales/en'
import { mountSetup } from '@/test-component'
import type { Model } from '@/types'
import AccessPanel from '@/components/AccessPanel.vue'
import GetCodeDialog from '@/playground/GetCodeDialog.vue'
import { capabilities } from './capabilities'
import { clients, type ClientInput, type ClientStep, type Protocol } from './clients'
import { endpointExample, endpointGroups, endpointPath } from './endpoints'

const catalog = vi.hoisted(() => ({ value: [] as Model[] }))
const normal: Model = {
  id: 'normal',
  name: 'Normal',
  methods: ['generateContent'],
  channels: ['playground', 'build'],
  capabilities: { chat_model: true },
}
const build: Model = { ...normal, id: 'build-only', name: 'Build', channels: ['build'] }
const alias = '\u6297\u622a\u65ad-build-only(high)-search'
const aliasModel: Model = {
  id: alias,
  name: 'Alias',
  methods: ['generateContent'],
  capabilities: { chat_model: true },
}
catalog.value = [normal, build, aliasModel]
const origin = 'https://console.example.test'
const dialogSettings = {
  model: alias,
  protocol: 'openai-chat',
  stream: false,
  imageCount: 1,
  openAISize: 'auto',
  imageQuality: 'auto',
}

vi.mock('@/desktop', () => ({ keepPage: () => () => {} }))
vi.mock('@/base', async (original) => ({
  ...(await original<typeof import('@/base')>()),
  serviceURL: 'https://console.example.test',
}))
vi.mock('@/console', () => ({
  useConsole: () => ({
    models: catalog,
    config: { value: { active_proxy_api_key: 'first-key,second-key' } },
  }),
}))
vi.mock('@/i18n', () => ({
  useI18n: () => ({ t: (key: keyof typeof messages) => messages[key], locale: { value: 'en' } }),
}))
vi.mock('@/url', () => ({
  useQueryParam: (_key: string, _options: string[], initial: string) => ref(initial),
}))
vi.mock('@/playground/session', () => ({
  usePlayground: () => ({
    session: { settings: dialogSettings, turns: [], draft: '', attachments: [] },
    currentModel: { value: build },
  }),
}))
vi.mock('@/playground/request', async (original) => ({
  ...(await original<typeof import('@/playground/request')>()),
  buildRequest: () => ({
    contents: [{ role: 'user', parts: [{ text: 'offline' }] }],
    generationConfig: {},
  }),
}))

const cleanups: (() => void)[] = []
beforeEach(() => {
  vi.stubGlobal('window', { location: new URL(origin), clearTimeout, setInterval, clearInterval })
  vi.stubGlobal('navigator', { userAgent: 'offline-fixture' })
})
afterEach(() => {
  cleanups.splice(0).forEach((cleanup) => cleanup())
  vi.unstubAllGlobals()
})

function clientInput(model: Model, protocol: Protocol = 'chat'): ClientInput {
  return {
    origin,
    key: 'fixture-key',
    model,
    modelID: model.id,
    tiers: { fable: model.id, opus: model.id, sonnet: model.id, haiku: model.id },
    models: catalog.value,
    catalog: catalog.value,
    shell: 'unix',
    protocol,
    t: (key) => messages[key],
  }
}

describe('Access fixed-channel contracts', () => {
  it('retains the local clients, adds upstream clients and keeps all capability families', () => {
    expect(clients).toHaveLength(16)
    expect(new Set(clients.map((client) => client.id)).size).toBe(16)
    expect(clients.map((client) => client.id)).toEqual(
      expect.arrayContaining(['gemini-cli', 'hermes', 'magpie', 'dsh', 'agy']),
    )
    expect(capabilities.map((capability) => capability.id)).toEqual([
      'chat',
      'image',
      'speech',
      'voice',
      'transcription',
      'music',
      'video',
      'embedding',
      'decision',
      'live',
      'agent',
      'files',
    ])
  })

  it('exposes Decision with its dedicated method, warning, and Gemini endpoint', () => {
    const decision = capabilities.find((capability) => capability.id === 'decision')!
    const model: Model = {
      id: 'gemini-decision-1',
      name: 'Decision',
      methods: ['createDecision'],
      channels: ['playground'],
    }
    expect(decision.matches(model)).toBe(true)
    expect(decision.matches(normal)).toBe(false)
    expect(decision.notice).toBe('models.decisionHiddenHelp')
    expect(messages[decision.notice!]).toContain('sample apps')
    expect(messages[decision.notice!]).toContain('directly')
    expect(decision.endpoints).toEqual([['POST', '/v1beta/decisions']])
    for (const language of decision.languages('')) {
      const code = decision.code({
        origin,
        model,
        modelID: model.id,
        protocol: '',
        language: language.value,
      })
      expect(code).toContain(model.id)
      expect(code).toContain('questions')
      expect(code).not.toContain('/build/v1')
      expect(code).not.toContain('/chat/completions')
    }
  })

  it.each(
    clients.flatMap((client) =>
      client.protocols.map((protocol) => [client.id, protocol, client] as const),
    ),
  )('%s/%s keeps Build aliases on their permitted protocol entrance', (_id, protocol, client) => {
    const text = JSON.stringify(client.steps(clientInput(aliasModel, protocol)))
    if (protocol === 'gemini' && !client.importsAll) {
      expect(text).toContain(origin)
      expect(text).not.toContain(`${origin}/build`)
    } else if (
      client.id === 'new-api' ||
      (protocol === 'anthropic' && !['opencode', 'sillytavern', 'magpie'].includes(client.id))
    ) {
      expect(text).toContain(`${origin}/build`)
      expect(text).not.toContain(`${origin}/build/v1`)
    } else {
      expect(text).toContain(`${origin}/build/v1`)
      expect(text).not.toContain(`${origin}/v1/chat`)
    }
    const normalText = JSON.stringify(client.steps(clientInput(normal, protocol)))
    expect(normalText).not.toContain(`${origin}/build`)
  })

  it('does not advertise Playground models in a fixed Build OpenCode provider', () => {
    const steps = clients.find((client) => client.id === 'opencode')!.steps(clientInput(aliasModel))
    const step = steps.find((item) => item.kind === 'code' && item.language === 'json')!
    if (step.kind !== 'code') throw new Error('Missing configuration')
    const config = JSON.parse(step.code) as {
      provider: Record<string, { models: Record<string, unknown> }>
    }
    expect(Object.keys(config.provider.aistudio2api!.models)).toEqual(['build-only', alias])
  })

  it.each(['chat', 'responses', 'anthropic', 'gemini'] as const)(
    'uses the same %s URL in Cherry fields and import links',
    (protocol) => {
      const client = clients.find((item) => item.id === 'cherry-studio')!
      const input = clientInput(aliasModel, protocol)
      const expected =
        origin + (protocol === 'gemini' ? '' : protocol === 'anthropic' ? '/build' : '/build/v1')
      expect(JSON.stringify(client.steps(input))).toContain(expected)
      const url = new URL(client.links!(input)[0]!.href)
      expect(JSON.parse(atob(url.searchParams.get('data')!))).toMatchObject({ baseUrl: expected })
    },
  )

  it('keeps all models for Gemini OpenCode while filtering fixed-channel providers', () => {
    const client = clients.find((item) => item.id === 'opencode')!
    const step = client.steps(clientInput(aliasModel, 'gemini'))[0]!
    if (step.kind !== 'code') throw new Error('Missing configuration')
    const config = JSON.parse(step.code)
    expect(config.provider.aistudio2api.options.baseURL).toBe(`${origin}/v1beta`)
    expect(config.provider.aistudio2api.npm).toBe('@ai-sdk/google')
    expect(Object.keys(config.provider.aistudio2api.models)).toEqual([
      'normal',
      'build-only',
      alias,
    ])
  })

  it('imports Magpie with fixed OpenAI/Anthropic channels and automatic Gemini routing', () => {
    const client = clients.find((item) => item.id === 'magpie')!
    const url = new URL(client.links!(clientInput(aliasModel))[0]!.href)
    expect(url.searchParams.get('chat')).toBe(`${origin}/build/v1`)
    expect(url.searchParams.get('responses')).toBe(`${origin}/build/v1`)
    expect(url.searchParams.get('anthropic')).toBe(`${origin}/build`)
    expect(url.searchParams.get('gemini')).toBe(`${origin}/v1beta`)
    expect(url.searchParams.get('key')).toBe('fixture-key')
    expect(client.noModel).not.toBe(true)
  })

  it('does not advertise Playground-only models in a fixed Build New API channel', () => {
    const client = clients.find((item) => item.id === 'new-api')!
    const step = client.steps(clientInput(aliasModel))[0]!
    if (step.kind !== 'fields') throw new Error('Missing fields')
    expect(
      step.fields.find((field) => field.label.startsWith(messages['access.field.newapiModels']))
        ?.value,
    ).toBe(`build-only,${alias}`)
    expect(client.noModel).not.toBe(true)
  })

  it('routes every REST/WebSocket endpoint example while leaving v1beta auto and media unchanged', () => {
    expect(
      endpointGroups
        .flatMap((group) => group.endpoints)
        .find((endpoint) => endpoint.path === '/health')?.docs,
    ).toBe('https://github.com/aueron1618/AIStudio2API/blob/main/docs/protocol.md')
    for (const group of endpointGroups)
      for (const endpoint of group.endpoints) {
        const code = endpointExample(origin, group, endpoint, alias)
        const routed = endpointPath(endpoint.path, alias)
        if (endpoint.path.startsWith('/v1/')) {
          expect(routed).toMatch(/^\/build\/v1\//)
          expect(code).toContain(
            `${endpoint.socket ? origin.replace('https:', 'wss:') : origin}/build/v1/`,
          )
        } else {
          expect(routed).toBe(endpoint.path)
          expect(code).not.toContain(`${origin}/build/v1`)
        }
      }
  })

  it('routes all OpenAI and Anthropic capability snippets without altering the requested alias', () => {
    for (const capability of capabilities)
      for (const protocol of capability.protocols) {
        if (!protocol.value.startsWith('openai') && protocol.value !== 'anthropic') continue
        for (const language of capability.languages(protocol.value)) {
          const code = capability.code({
            origin,
            model: aliasModel,
            modelID: alias,
            protocol: protocol.value,
            language: language.value,
          })
          expect(code, `${capability.id}/${protocol.value}/${language.value}`).toContain(
            `${origin}/build`,
          )
          expect(code).toContain(alias)
        }
      }
  })

  it('uses fixed Build URLs and the first key for Access connectivity probes', async () => {
    const props = reactive({
      models: catalog.value,
      config: { proxy_api_key: 'not-active', active_proxy_api_key: 'first-key,second-key' },
    })
    const instance = mountSetup<{
      testModel: string
      runTest: () => Promise<void>
      testing: boolean
      results: { status: string }[]
      baseUrls: { url: string }[]
    }>(AccessPanel, props)
    cleanups.push(instance.unmount)
    instance.state.testModel = alias
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(Response.json({ data: [{ id: alias }] }))
      .mockResolvedValueOnce(Response.json({ choices: [{ message: { content: 'OK' } }] }))
    vi.stubGlobal('fetch', fetch)
    await instance.state.runTest()
    expect(fetch.mock.calls.map((call) => call[0])).toEqual([
      '/build/v1/models',
      '/build/v1/chat/completions',
    ])
    const init = fetch.mock.calls[1]![1] as RequestInit
    expect(init.headers).toMatchObject({ Authorization: 'Bearer first-key' })
    expect(JSON.parse(init.body as string)).toMatchObject({ model: alias })
    expect(instance.state.baseUrls.map((item) => item.url)).toEqual([
      `${origin}/build/v1`,
      `${origin}/build`,
      origin,
    ])
    expect(instance.state.testing).toBe(false)
    expect(instance.state.results.map((result) => result.status)).toEqual(['ok', 'ok'])
  })

  it('keeps Claude tier choices on the same channel as the selected provider', async () => {
    const instance = mountSetup<{
      clientModel: string
      tierModels: Model[]
      clientInput: ClientInput
    }>(AccessPanel, reactive({ models: catalog.value, config: null }))
    cleanups.push(instance.unmount)
    instance.state.clientModel = alias
    await nextTick()
    expect(instance.state.tierModels.map((model) => model.id)).toEqual(['build-only', alias])
    expect(Object.values(instance.state.clientInput.tiers)).not.toContain('normal')
  })

  it('masks before formatting client snippets and hides a rotated key even after reveal', async () => {
    const props = reactive({
      models: catalog.value,
      config: { proxy_api_key: 'saved-only', active_proxy_api_key: 'first-key' },
    })
    const { state, unmount } = mountSetup<{
      clientID: string
      keyShown: boolean
      displayKey: string
      key: string
      displaySteps: ClientStep[]
      stepViews: ({ kind: 'code'; code: string; copy: string } | { kind: 'fields' })[]
    }>(AccessPanel, props)
    cleanups.push(unmount)
    state.keyShown = true
    props.config.active_proxy_api_key = 'offline"fixture-key'
    state.clientID = 'opencode'
    await nextTick()
    expect(state.keyShown).toBe(false)
    expect(state.displayKey).not.toContain('fixture-key')
    expect(JSON.stringify(state.displaySteps)).not.toContain('fixture-key')
    const first = state.stepViews[0]!
    if (first.kind !== 'code') throw new Error('Expected code step')
    expect(first.code).not.toContain('fixture-key')
    expect(first.copy).toContain('offline\\"fixture-key')
    props.config.active_proxy_api_key = ''
    await nextTick()
    expect(state.key).toBe('aistudio2api')
  })

  it('keeps the request model and channel together if selection changes during discovery', async () => {
    const instance = mountSetup<{ testModel: string; runTest: () => Promise<void> }>(
      AccessPanel,
      reactive({ models: catalog.value, config: null }),
    )
    cleanups.push(instance.unmount)
    instance.state.testModel = alias
    let list!: (response: Response) => void
    const fetch = vi
      .fn()
      .mockReturnValueOnce(
        new Promise((resolve) => {
          list = resolve
        }),
      )
      .mockResolvedValueOnce(Response.json({ choices: [{ message: { content: 'OK' } }] }))
    vi.stubGlobal('fetch', fetch)
    const probe = instance.state.runTest()
    instance.state.testModel = 'normal'
    list(Response.json({ data: [{ id: alias }] }))
    await probe
    expect(fetch.mock.calls[1]![0]).toBe('/build/v1/chat/completions')
    expect(JSON.parse((fetch.mock.calls[1]![1] as RequestInit).body as string)).toMatchObject({
      model: alias,
    })
  })

  it('keeps GetCodeDialog raw model IDs while looking up the base catalog channel', () => {
    const instance = mountSetup<{
      code: (language: 'rest' | 'openai-python' | 'openai-typescript') => string
    }>(GetCodeDialog, { open: true })
    cleanups.push(instance.unmount)
    for (const language of ['rest', 'openai-python', 'openai-typescript'] as const) {
      expect(instance.state.code(language)).toContain(`${origin}/build/v1`)
      expect(instance.state.code(language)).toContain(alias)
    }
  })
})
