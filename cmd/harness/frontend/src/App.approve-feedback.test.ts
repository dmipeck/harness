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

describe('Approve command feedback', () => {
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

  /**
   * User symptom: after Approve on the first command-permissions prompt,
   * Harness shows no indication the command was accepted or that it ran.
   *
   * The loop is red when, after Approve resolves and before shell-result,
   * the transcript still looks like an undecided permission prompt (Approve
   * still actionable) and there is no running/accepted indicator.
   */
  it('shows accepted/running feedback after Approve before shell-result', async () => {
    const app = await mountApp()

    const question = app.find('#question')
    expect(question.exists()).toBe(true)
    await question.setValue('q')
    // SessionPanel also has a form; submit the chat composer only.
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
    expect(app.find('[data-chat-approve]').exists()).toBe(true)

    await app.find('[data-chat-approve]').trigger('click')
    await flushPromises()

    expect(app.find('[data-chat-approve]').exists()).toBe(false)
    expect(app.find('[data-chat-shell-request]').exists()).toBe(false)
    expect(app.find('[data-chat-shell-running]').exists()).toBe(true)
    expect(app.find('[data-chat-shell-running]').text()).toContain('ls')
    expect(app.find('[data-chat-shell-running]').text()).toContain('Running')
  }, 15_000)

})

