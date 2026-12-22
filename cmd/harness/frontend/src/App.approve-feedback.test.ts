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
  title: 'Biggest file',
  busy: false,
  pendingCommand: '',
}

describe('Approve Tool-trace collapsible', () => {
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
    setCall('main.ChatService.Approve', async () => null)
    setCall('main.ChatService.Reject', async () => null)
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

  async function approvePendingCommand(app: VueWrapper) {
    const question = app.find('#question')
    expect(question.exists()).toBe(true)
    await question.setValue('q')
    const forms = app.findAll('form')
    const chatForm = forms.find((form) => form.find('#question').exists())
    expect(chatForm).toBeTruthy()
    await chatForm!.trigger('submit')
    await askStarted
    await flushPromises()

    emit('chat:shell-request', {
      sessionId: 'sess-1',
      command: 'ls',
    })
    await flushPromises()

    expect(app.find('[data-chat-shell-request]').exists()).toBe(true)
    await app.find('[data-chat-approve]').trigger('click')
    await flushPromises()
  }

  it('shows Tool-trace collapsible with Running after Approve before shell-result', async () => {
    const app = await mountApp()
    await approvePendingCommand(app)

    expect(app.find('[data-chat-approve]').exists()).toBe(false)
    expect(app.find('[data-chat-shell-request]').exists()).toBe(false)
    expect(app.find('[data-chat-shell-running]').exists()).toBe(false)
    expect(app.find('[data-chat-shell-trace]').exists()).toBe(true)
    const output = app.find('[data-chat-shell-output]')
    expect(output.exists()).toBe(true)
    expect((output.element as HTMLDetailsElement).open).toBe(false)
    expect(output.find('summary').text()).toBe('Running')
    expect(app.find('[data-chat-shell-trace]').text()).toContain('ls')
  }, 15_000)

  it('finishes the same collapsible as Command output on shell-result', async () => {
    const app = await mountApp()
    await approvePendingCommand(app)

    emit('chat:shell-result', {
      sessionId: 'sess-1',
      command: 'ls',
      approved: true,
      output: 'a.txt',
    })
    await flushPromises()

    expect(app.findAll('[data-chat-shell-trace]')).toHaveLength(1)
    const output = app.find('[data-chat-shell-output]')
    expect(output.find('summary').text()).toBe('Command output')
    expect(output.find('pre').text()).toBe('a.txt')
  }, 15_000)

  it('keeps the collapsible open after finish if the user expanded it while Running', async () => {
    const app = await mountApp()
    await approvePendingCommand(app)

    const details = app.find('[data-chat-shell-output]').element as HTMLDetailsElement
    details.open = true
    await flushPromises()

    emit('chat:shell-result', {
      sessionId: 'sess-1',
      command: 'ls',
      approved: true,
      output: 'a.txt',
    })
    await flushPromises()

    expect((app.find('[data-chat-shell-output]').element as HTMLDetailsElement).open).toBe(true)
    expect(app.find('[data-chat-shell-output] summary').text()).toBe('Command output')
  }, 15_000)

  it('appends shell-chunk text into the Running Tool-trace collapsible', async () => {
    const app = await mountApp()
    await approvePendingCommand(app)

    emit('chat:shell-chunk', {
      sessionId: 'sess-1',
      command: 'ls',
      chunk: 'partial\n',
    })
    await flushPromises()

    expect(app.find('[data-chat-shell-output] summary').text()).toBe('Running')
    expect(app.find('[data-chat-shell-output] pre').text()).toContain('partial')

    emit('chat:shell-result', {
      sessionId: 'sess-1',
      command: 'ls',
      approved: true,
      output: 'partial\nfinal\n',
    })
    await flushPromises()

    expect(app.find('[data-chat-shell-output] summary').text()).toBe('Command output')
    expect(app.find('[data-chat-shell-output] pre').text()).toContain('partial')
    expect(app.find('[data-chat-shell-output] pre').text()).toContain('final')
  }, 15_000)

  it('keeps streamed partials after Cancel while Running', async () => {
    const app = await mountApp()
    await approvePendingCommand(app)

    emit('chat:shell-chunk', {
      sessionId: 'sess-1',
      command: 'ls',
      chunk: 'before-cancel',
    })
    await flushPromises()

    setCall('main.ChatService.CancelTurn', async () => true)
    expect(app.find('[data-chat-cancel]').exists()).toBe(true)
    await app.find('[data-chat-cancel]').trigger('click')
    await flushPromises()

    expect(app.find('[data-chat-shell-trace]').exists()).toBe(true)
    expect(app.find('[data-chat-shell-output] pre').text()).toContain('before-cancel')
    expect(app.find('[data-chat-shell-output] summary').text()).toBe('Command output')
  }, 15_000)

  it('stops appending shell-chunk text at the 32 KiB cap', async () => {
    const app = await mountApp()
    await approvePendingCommand(app)

    const almostFull = 'a'.repeat(32 * 1024 - 3)
    emit('chat:shell-chunk', {
      sessionId: 'sess-1',
      command: 'ls',
      chunk: almostFull,
    })
    emit('chat:shell-chunk', {
      sessionId: 'sess-1',
      command: 'ls',
      chunk: 'OVERFLOW',
    })
    await flushPromises()

    expect(app.find('[data-chat-shell-output] pre').text().length).toBe(32 * 1024)
    expect(app.find('[data-chat-shell-output] pre').text().endsWith('OVE')).toBe(true)
  }, 15_000)

  it('settles timeout shell-result to the timeout message only', async () => {
    const app = await mountApp()
    await approvePendingCommand(app)

    emit('chat:shell-chunk', {
      sessionId: 'sess-1',
      command: 'ls',
      chunk: 'partial-before-timeout',
    })
    await flushPromises()

    emit('chat:shell-result', {
      sessionId: 'sess-1',
      command: 'ls',
      approved: true,
      output: 'The command timed out.',
    })
    await flushPromises()

    expect(app.find('[data-chat-shell-output] pre').text()).toBe('The command timed out.')
  }, 15_000)
})
