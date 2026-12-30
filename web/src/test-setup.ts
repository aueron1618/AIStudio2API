import 'vue'
import { beforeEach, vi } from 'vite-plus/test'

// Supply the browser entry URL before modules capture the service base path.
vi.stubGlobal('document', { baseURI: 'https://example.test/' })
vi.stubGlobal('window', {
  location: new URL('https://example.test/'),
  addEventListener: vi.fn(),
  removeEventListener: vi.fn(),
  setTimeout: vi.fn(() => 0),
  clearTimeout: vi.fn(),
})
beforeEach(() => {
  vi.stubGlobal('document', {
    baseURI: 'https://example.test/',
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    activeElement: null,
  })
  vi.stubGlobal('HTMLElement', class {})
  vi.stubGlobal(
    'MutationObserver',
    class {
      observe() {}
      disconnect() {}
    },
  )
  vi.stubGlobal('window', {
    location: new URL('https://example.test/'),
    setTimeout: vi.fn(() => 0),
    clearTimeout: vi.fn(),
  })
  vi.stubGlobal(
    'requestAnimationFrame',
    vi.fn(() => 1),
  )
  vi.stubGlobal('cancelAnimationFrame', vi.fn())
})
