import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

type EventHandler = (event: { data: unknown }) => void

const eventHandlers: Record<string, EventHandler[]> = {}
const callHandlers: Record<string, (...args: unknown[]) => Promise<unknown>> = {}

vi.mock('@wailsio/runtime', () => ({
  Call: {
    ByName: vi.fn(async (methodName: string, ...args: unknown[]) => {
      const handler = callHandlers[methodName]
      if (!handler) {
        throw new Error(`unmocked Call.ByName(${methodName})`)
      }
      return handler(...args)
    }),
  },
  Events: {
    On: vi.fn((name: string, handler: EventHandler) => {
      if (!eventHandlers[name]) {
        eventHandlers[name] = []
      }
      eventHandlers[name].push(handler)
      return () => {
        eventHandlers[name] = (eventHandlers[name] ?? []).filter((h) => h !== handler)
      }
    }),
  },
}))

function emit(name: string, data: unknown) {
  for (const handler of eventHandlers[name] ?? []) {
    handler({ data })
  }
}

function setCall(methodName: string, handler: (...args: unknown[]) => Promise<unknown>) {
  callHandlers[methodName] = handler
}

const sessionInfo = {
  id: 'sess-1',
  title: 'Auto scroll',
  busy: false,
  pendingCommand: '',
}

describe('Chat auto-scroll', () => {
  let wrapper: VueWrapper | undefined
  let releaseAsk: ((value?: unknown) => void) | undefined
  let askStarted: Promise<void>
  let resolveAskStarted: (() => void) | undefined

  beforeEach(() => {
    for (const key of Object.keys(eventHandlers)) {
      delete eventHandlers[key]
    }
    for (const key of Object.keys(callHandlers)) {
      delete callHandlers[key]
    }
    releaseAsk = undefined
    askStarted = new Promise<void>((resolve) => {
      resolveAskStarted = resolve
    })

    setCall('main.ChatService.CurrentWorkspace', async () => '/tmp/workspace')
    setCall('main.ChatService.CurrentSession', async () => ({
      info: sessionInfo,
      turns: [],
    }))
    setCall('main.ChatService.ListSessions', async () => [sessionInfo])
    setCall('main.ChatService.AskTurn', async () => {
      resolveAskStarted?.()
      await new Promise((resolve) => {
        releaseAsk = resolve
      })
      return null
    })
  })

  afterEach(() => {
    wrapper?.unmount()
    wrapper = undefined
    releaseAsk?.()
  })

  async function mountApp() {
    const { default: App } = await import('./App.vue')
    wrapper = mount(App)
    await flushPromises()
    return wrapper
  }

  async function startQuestion(app: VueWrapper) {
    await app.find('#question').setValue('q')
    const chatForm = app.findAll('form').find((form) => form.find('#question').exists())
    expect(chatForm).toBeTruthy()
    await chatForm!.trigger('submit')
    await askStarted
    await flushPromises()
  }

  function transcript(app: VueWrapper) {
    const element = app.find('[data-chat-transcript]').element as HTMLElement
    const metrics = { scrollHeight: 1000, clientHeight: 300 }
    Object.defineProperty(element, 'scrollHeight', {
      configurable: true,
      get: () => metrics.scrollHeight,
    })
    Object.defineProperty(element, 'clientHeight', {
      configurable: true,
      get: () => metrics.clientHeight,
    })
    return { element, metrics }
  }

  it('follows new answer chunks when the reader is at the bottom', async () => {
    const app = await mountApp()
    await startQuestion(app)

    const { element } = transcript(app)
    element.scrollTop = 700

    emit('chat:answer-chunk', { sessionId: 'sess-1', chunk: 'newest' })
    await flushPromises()

    expect(element.scrollTop).toBe(1000)
  }, 15_000)

  it('leaves the reader alone when they scrolled up to read older Turns', async () => {
    const app = await mountApp()
    await startQuestion(app)

    const { element } = transcript(app)
    element.scrollTop = 200

    emit('chat:answer-chunk', { sessionId: 'sess-1', chunk: 'newest' })
    await flushPromises()

    expect(element.scrollTop).toBe(200)
  }, 15_000)

  it('follows shell output chunks when the reader is at the bottom', async () => {
    const app = await mountApp()
    await startQuestion(app)

    const { element } = transcript(app)
    element.scrollTop = 700

    emit('chat:shell-request', { sessionId: 'sess-1', command: 'ls', yolo: true })
    emit('chat:shell-chunk', { sessionId: 'sess-1', command: 'ls', chunk: 'a.txt\n' })
    await flushPromises()

    expect(element.scrollTop).toBe(1000)
  }, 15_000)
})
