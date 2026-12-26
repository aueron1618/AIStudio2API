import { afterEach, describe, expect, it, vi } from 'vite-plus/test'

afterEach(() => vi.unstubAllGlobals())

describe('service base integration', () => {
  it.each(['/', '/proxy/studio/'])('keeps fixed-channel requests under %s', async (path) => {
    vi.resetModules()
    vi.stubGlobal('document', { baseURI: `https://example.test${path}` })
    vi.stubGlobal('window', { location: new URL(`https://example.test${path}prompts/new_video`) })
    const fetch = vi.fn().mockResolvedValue(Response.json({}))
    vi.stubGlobal('fetch', fetch)
    const { appURL, pagePath, serviceFetch, serviceURL, socketURL, storageKey } =
      await import('./base')
    const endpoint = '/build/v1/videos'
    await serviceFetch(endpoint, {
      method: 'POST',
      headers: { Authorization: 'Bearer fixture-key' },
    })
    const [url, init] = fetch.mock.calls[0] as [string, RequestInit]
    expect(url).toBe(`${path}build/v1/videos`)
    expect(new Headers(init.headers).get('Authorization')).toBe('Bearer fixture-key')
    expect(new Headers(init.headers).get('X-Forwarded-Prefix')).toBe(
      path === '/' ? null : path.slice(0, -1),
    )
    expect(appURL('/api/usage/records.csv')).toBe(`${path}api/usage/records.csv`)
    expect(serviceURL).toBe(`https://example.test${path.slice(0, -1)}`)
    expect(socketURL('/build/v1/live').href).toBe(`wss://example.test${path}build/v1/live`)
    expect(pagePath()).toBe('/prompts/new_video')
    expect(storageKey('accounts.cookie.locale')).toBe(
      `${path === '/' ? '' : path}accounts.cookie.locale`,
    )
  })

  it('retains safe preference fallback with instance-scoped storage', async () => {
    vi.resetModules()
    vi.stubGlobal('document', { baseURI: 'https://example.test/proxy/studio/' })
    const getItem = vi.fn(() => '{invalid-json')
    const setItem = vi.fn(() => {
      throw new Error('storage disabled')
    })
    vi.stubGlobal('window', {
      location: new URL('https://example.test/proxy/studio/'),
      localStorage: { getItem, setItem },
    })
    const { readPreference, writePreference } = await import('./preference')
    expect(
      readPreference('usage.overviewMode', 'traffic', (value) => typeof value === 'string'),
    ).toBe('traffic')
    expect(getItem).toHaveBeenCalledWith('/proxy/studio/usage.overviewMode')
    expect(() => writePreference('usage.overviewMode', 'outcomes')).not.toThrow()
    expect(setItem).toHaveBeenCalledWith('/proxy/studio/usage.overviewMode', '"outcomes"')
  })
})
