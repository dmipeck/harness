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
  title: 'Reasoning',
  busy: false,
  pendingCommand: '',
}

describe('Reasoning collapsibles', () => {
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

  it('streams reasoning chunks into collapsed Reasoning blocks per step', async () => {
    const app = await mountApp()
    await startQuestion(app)

    emit('chat:reasoning-chunk', { sessionId: 'sess-1', step: 0, chunk: 'First ' })
    emit('chat:reasoning-chunk', { sessionId: 'sess-1', step: 0, chunk: 'thought' })
    await flushPromises()

    expect(app.findAll('[data-chat-reasoning]')).toHaveLength(1)
    const first = app.find('[data-chat-reasoning]')
    expect((first.element as HTMLDetailsElement).open).toBe(false)
    expect(first.find('summary').text()).toBe('Reasoning')
    expect(first.find('pre').text()).toBe('First thought')

    emit('chat:reasoning-chunk', { sessionId: 'sess-1', step: 1, chunk: 'Second thought' })
    await flushPromises()

    const blocks = app.findAll('[data-chat-reasoning]')
    expect(blocks).toHaveLength(2)
    expect(blocks[1].find('pre').text()).toBe('Second thought')
  }, 15_000)

  it('shows restored reasoning blocks from Session turns collapsed', async () => {
    setCall('main.ChatService.CurrentSession', async () => ({
      info: sessionInfo,
      turns: [{
        question: 'Run',
        answer: 'done',
        reasoning: 'final thought',
        traces: [{
          command: 'ls',
          approved: true,
          output: 'a.txt',
          reasoningContent: 'tool thought',
        }],
      }],
    }))

    const app = await mountApp()
    const blocks = app.findAll('[data-chat-reasoning]')
    expect(blocks).toHaveLength(2)
    expect((blocks[0].element as HTMLDetailsElement).open).toBe(false)
    expect((blocks[1].element as HTMLDetailsElement).open).toBe(false)
    expect(blocks[0].find('pre').text()).toBe('tool thought')
    expect(blocks[1].find('pre').text()).toBe('final thought')
    expect(blocks[0].find('summary').text()).toBe('Reasoning')
  }, 15_000)
})
