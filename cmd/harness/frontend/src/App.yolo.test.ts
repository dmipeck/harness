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
  title: 'Run a command',
  busy: false,
  pendingCommand: '',
}

describe('YOLO mode', () => {
  let wrapper: VueWrapper | undefined
  let releaseAsk: ((value?: unknown) => void) | undefined
  let askStarted: Promise<void>
  let resolveAskStarted: (() => void) | undefined
  const setYoloCalls: unknown[][] = []
  let yoloOnBackend = false

  beforeEach(() => {
    for (const key of Object.keys(eventHandlers)) {
      delete eventHandlers[key]
    }
    for (const key of Object.keys(callHandlers)) {
      delete callHandlers[key]
    }
    setYoloCalls.length = 0
    yoloOnBackend = false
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
    setCall('main.ChatService.YOLO', async () => yoloOnBackend)
    setCall('main.ChatService.SetYOLO', async (...args: unknown[]) => {
      setYoloCalls.push(args)
      yoloOnBackend = args[0] === true
      return null
    })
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

  async function startTurn(app: VueWrapper) {
    const question = app.find('#question')
    expect(question.exists()).toBe(true)
    await question.setValue('q')
    const forms = app.findAll('form')
    const chatForm = forms.find((form) => form.find('#question').exists())
    expect(chatForm).toBeTruthy()
    await chatForm!.trigger('submit')
    await askStarted
    await flushPromises()
  }

  it('renders a yolo checkbox unchecked when the backend reports it off', async () => {
    const app = await mountApp()
    const checkbox = app.find('[data-chat-yolo]')
    expect(checkbox.exists()).toBe(true)
    expect((checkbox.element as HTMLInputElement).checked).toBe(false)
    expect(app.text()).toContain('yolo')
  })

  it('syncs the yolo checkbox from the backend on mount', async () => {
    yoloOnBackend = true
    const app = await mountApp()
    const checkbox = app.find('[data-chat-yolo]')
    expect((checkbox.element as HTMLInputElement).checked).toBe(true)
  })

  it('calls SetYOLO when the checkbox is toggled and warns while checked', async () => {
    const app = await mountApp()
    await app.find('[data-chat-yolo]').setValue(true)
    await flushPromises()

    expect(setYoloCalls).toEqual([[true]])
    const label = app.find('[data-chat-yolo]').element.closest('label')
    expect(label?.className).toContain('text-destructive')
  })

  it('shows a running YOLO Tool trace without Approve or Reject for a yolo shell request', async () => {
    const app = await mountApp()
    await startTurn(app)

    emit('chat:shell-request', {
      sessionId: 'sess-1',
      command: 'ls',
      yolo: true,
    })
    await flushPromises()

    expect(app.find('[data-chat-shell-request]').exists()).toBe(false)
    expect(app.find('[data-chat-approve]').exists()).toBe(false)
    const trace = app.find('[data-chat-shell-trace]')
    expect(trace.exists()).toBe(true)
    expect(trace.text()).toContain('ls')
    expect(trace.find('[data-chat-yolo-trace]').text()).toBe('YOLO')
    expect(trace.find('[data-chat-shell-output]').attributes('aria-busy')).toBe('true')

    emit('chat:shell-chunk', {
      sessionId: 'sess-1',
      command: 'ls',
      chunk: 'README.md\n',
    })
    await flushPromises()
    expect(trace.find('[data-chat-shell-output]').text()).toContain('README.md')

    emit('chat:shell-result', {
      sessionId: 'sess-1',
      command: 'ls',
      approved: true,
      yolo: true,
      output: 'README.md\nGLOSSARY.md\n',
    })
    await flushPromises()
    expect(trace.find('[data-chat-shell-output]').attributes('aria-busy')).toBeUndefined()
    expect(trace.find('[data-chat-yolo-trace]').text()).toBe('YOLO')
    expect(trace.find('[data-chat-shell-output]').text()).toContain('GLOSSARY.md')
  })

  it('approves a pending command when the checkbox is checked', async () => {
    const app = await mountApp()
    await startTurn(app)

    emit('chat:shell-request', {
      sessionId: 'sess-1',
      command: 'ls',
    })
    await flushPromises()
    expect(app.find('[data-chat-approve]').exists()).toBe(true)

    await app.find('[data-chat-yolo]').setValue(true)
    await flushPromises()

    expect(setYoloCalls).toEqual([[true]])
    expect(app.find('[data-chat-shell-request]').exists()).toBe(false)
    const trace = app.find('[data-chat-shell-trace]')
    expect(trace.find('[data-chat-yolo-trace]').text()).toBe('YOLO')
    expect(trace.find('[data-chat-shell-output]').attributes('aria-busy')).toBe('true')
  })

  it('shows the YOLO marker on resumed Session Tool traces', async () => {
    setCall('main.ChatService.CurrentSession', async () => ({
      info: sessionInfo,
      turns: [
        {
          question: 'List files',
          answer: 'Listed.',
          traces: [{ command: 'ls', approved: true, yolo: true, output: 'README.md\n' }],
        },
      ],
    }))
    const app = await mountApp()
    const trace = app.find('[data-chat-shell-trace]')
    expect(trace.exists()).toBe(true)
    expect(trace.find('[data-chat-yolo-trace]').text()).toBe('YOLO')
  })
})
