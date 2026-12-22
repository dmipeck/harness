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

function setCall(methodName: string, handler: (...args: unknown[]) => Promise<unknown>) {
  callHandlers[methodName] = handler
}

const sessionInfo = {
  id: 'sess-1',
  title: 'Composer keys',
  busy: false,
  pendingCommand: '',
}

const skillList = [
  { name: 'grill-with-docs', description: 'Sharpen a plan' },
  { name: 'review', description: 'Review a branch' },
  { name: 'code-review', description: 'Review changes' },
  { name: 'golang-api', description: 'OpenAPI Go codegen' },
]

describe('Chat composer Enter / Ctrl+Enter', () => {
  let wrapper: VueWrapper | undefined
  let askCalls: unknown[][]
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
    askCalls = []
    releaseAsk = undefined
    askStarted = new Promise<void>((resolve) => {
      resolveAskStarted = resolve
    })

    setCall('main.ChatService.CurrentWorkspace', async () => '/tmp/workspace')
    setCall('main.ChatService.ListSkills', async () => skillList)
    setCall('main.ChatService.CurrentSession', async () => ({
      info: sessionInfo,
      turns: [],
    }))
    setCall('main.ChatService.ListSessions', async () => [sessionInfo])
    setCall('main.ChatService.AskTurn', async (...args: unknown[]) => {
      askCalls.push(args)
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

  it('submits the question when Enter is pressed in the composer', async () => {
    const app = await mountApp()
    const question = app.find('#question')
    expect(question.exists()).toBe(true)
    await question.setValue('plain enter sends')

    await question.trigger('keydown', { key: 'Enter' })
    await askStarted
    await flushPromises()

    expect(askCalls).toEqual([['plain enter sends', 1]])
    expect((question.element as HTMLTextAreaElement).value).toBe('')
  }, 15_000)

  it('inserts a newline and does not submit when Ctrl+Enter is pressed', async () => {
    const app = await mountApp()
    const question = app.find('#question')
    await question.setValue('line')
    const el = question.element as HTMLTextAreaElement
    el.selectionStart = el.selectionEnd = 4

    await question.trigger('keydown', { key: 'Enter', ctrlKey: true })
    await flushPromises()

    expect(askCalls).toEqual([])
    expect(el.value).toBe('line\n')
  }, 15_000)

  it('does not submit while an IME composition is active', async () => {
    const app = await mountApp()
    const question = app.find('#question')
    await question.setValue('組成')

    await question.trigger('keydown', { key: 'Enter', isComposing: true })
    await flushPromises()

    expect(askCalls).toEqual([])
    expect((question.element as HTMLTextAreaElement).value).toBe('組成')
  }, 15_000)

  it('does not submit when Shift+Enter is pressed', async () => {
    const app = await mountApp()
    const question = app.find('#question')
    await question.setValue('keep')

    await question.trigger('keydown', { key: 'Enter', shiftKey: true })
    await flushPromises()

    expect(askCalls).toEqual([])
    expect((question.element as HTMLTextAreaElement).value).toBe('keep')
  }, 15_000)

  it('shows matching Skills while a Skill command is typed, prefix matches first', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/')
    await flushPromises()
    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['code-review', 'golang-api', 'grill-with-docs', 'review'])
    expect(app.find('[data-skill-picker]').text()).toContain('Sharpen a plan')

    await question.setValue('/re')
    await flushPromises()
    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['review', 'code-review'])
  }, 15_000)

  it('Tab-completes the focused Skill without submitting', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/gr')
    await flushPromises()
    await question.trigger('keydown', { key: 'Tab' })
    await flushPromises()

    expect((question.element as HTMLTextAreaElement).value).toBe('/grill-with-docs ')
    expect(app.find('[data-skill-picker]').exists()).toBe(false)
    expect(askCalls).toEqual([])
  }, 15_000)

  it('moves picker focus with arrow keys and Enter accepts instead of sending', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/')
    await flushPromises()
    await question.trigger('keydown', { key: 'ArrowDown' })
    await question.trigger('keydown', { key: 'Enter' })
    await flushPromises()

    expect((question.element as HTMLTextAreaElement).value).toBe('/golang-api ')
    expect(askCalls).toEqual([])
  }, 15_000)

  it('accepts a Skill clicked in the picker', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/re')
    await flushPromises()
    await app.find('[data-skill-option="code-review"]').trigger('click')
    await flushPromises()

    expect((question.element as HTMLTextAreaElement).value).toBe('/code-review ')
    expect(app.find('[data-skill-picker]').exists()).toBe(false)
  }, 15_000)

  it('closes the picker on Escape without changing text, then Enter sends', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/re')
    await flushPromises()
    await question.trigger('keydown', { key: 'Escape' })
    await flushPromises()

    expect(app.find('[data-skill-picker]').exists()).toBe(false)
    expect((question.element as HTMLTextAreaElement).value).toBe('/re')

    await question.trigger('keydown', { key: 'Enter' })
    await askStarted
    await flushPromises()
    expect(askCalls).toEqual([['/re', 1]])
  }, 15_000)

  it('hides the picker when no Skill matches and Enter sends the typed text', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/zzz')
    await flushPromises()
    expect(app.find('[data-skill-picker]').exists()).toBe(false)

    await question.trigger('keydown', { key: 'Enter' })
    await askStarted
    await flushPromises()
    expect(askCalls).toEqual([['/zzz', 1]])
  }, 15_000)

  it('sends the accepted Skill command with the typed question', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/gr')
    await flushPromises()
    await question.trigger('keydown', { key: 'Enter' })
    await question.setValue('/grill-with-docs why this design?')
    await question.trigger('keydown', { key: 'Enter' })
    await askStarted
    await flushPromises()

    expect(askCalls).toEqual([['/grill-with-docs why this design?', 1]])
  }, 15_000)
})
