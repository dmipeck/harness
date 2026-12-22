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

  async function mountApp(attachTo?: HTMLElement) {
    const { default: App } = await import('./App.vue')
    wrapper = mount(App, attachTo ? { attachTo } : undefined)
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

  it('lists prefix matches alphabetically with name and description', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/')
    await flushPromises()
    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['code-review', 'golang-api', 'grill-with-docs', 'review'])
    expect(app.find('[data-skill-picker]').text()).toContain('Sharpen a plan')
    expect(app.find('[data-skill-option="code-review"]').text()).toContain('Review changes')

    await question.setValue('/re')
    await flushPromises()
    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['review'])

    await question.setValue('/zzz')
    await flushPromises()
    expect(app.find('[data-skill-picker]').exists()).toBe(false)

    await question.setValue('/code')
    await flushPromises()
    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['code-review'])
  }, 15_000)

  it('opens the picker only for a slash token at start of question or after whitespace', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    for (const value of ['src/re', './re', '(/re', '"/re', 'foo/re', 'http://re']) {
      await question.setValue(value)
      await flushPromises()
      expect(app.find('[data-skill-picker]').exists(), value).toBe(false)
    }

    await question.setValue('/re')
    await flushPromises()
    expect(app.find('[data-skill-picker]').exists()).toBe(true)

    await question.setValue('ask /re')
    await flushPromises()
    expect(app.find('[data-skill-picker]').exists()).toBe(true)
    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['review'])

    await question.setValue('first line\n/re')
    await flushPromises()
    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['review'])
  }, 15_000)

  it('filters punctuation-terminated tokens by the Skill name boundary', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/code-review,')
    await flushPromises()
    expect(app.find('[data-skill-picker]').exists()).toBe(true)
    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['code-review'])

    await question.setValue('/re.')
    await flushPromises()
    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['review'])

    for (const value of ['//re', '/.', '/(']) {
      await question.setValue(value)
      await flushPromises()
      expect(app.find('[data-skill-picker]').exists(), value).toBe(false)
    }
  }, 15_000)

  it('completes a punctuation-terminated Skill token without disturbing punctuation', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('please /re, now')
    await flushPromises()
    const el = question.element as HTMLTextAreaElement
    el.selectionStart = el.selectionEnd = 'please /re'.length
    await question.trigger('keydown', { key: 'Tab' })
    await flushPromises()

    expect(el.value).toBe('please /review, now')
    expect(el.selectionStart).toBe('please /review'.length)
    expect(askCalls).toEqual([])
  }, 15_000)

  it('rescans Skills when the picker opens', async () => {
    let current = skillList
    setCall('main.ChatService.ListSkills', async () => current)
    const app = await mountApp()
    const question = app.find('#question')

    current = [{ name: 'fresh-skill', description: 'Added after mount' }]
    await question.setValue('/')
    await flushPromises()

    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['fresh-skill'])
  }, 15_000)

  it('rescans Skills when the Workspace changes', async () => {
    let workspace = '/tmp/workspace-a'
    let available = [{ name: 'alpha', description: 'Workspace A Skill' }]
    setCall('main.ChatService.CurrentWorkspace', async () => workspace)
    setCall('main.ChatService.ListSkills', async () => available)
    setCall('main.ChatService.SetWorkspace', async (path: unknown) => {
      workspace = String(path)
      available = [{ name: 'beta', description: 'Workspace B Skill' }]
      return { info: sessionInfo, turns: [] }
    })
    const app = await mountApp()

    await app.find('[data-workspace-path]').setValue('/tmp/workspace-b')
    await app.find('[data-workspace-picker]').trigger('submit')
    await flushPromises()

    const question = app.find('#question')
    await question.setValue('/')
    await flushPromises()
    expect(app.findAll('[data-skill-option]').map((option) => option.attributes('data-skill-option')))
      .toEqual(['beta'])
  }, 15_000)

  it('Tab-completes the focused Skill at the token position without submitting', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/gr')
    await flushPromises()
    await question.trigger('keydown', { key: 'Tab' })
    await flushPromises()

    expect((question.element as HTMLTextAreaElement).value).toBe('/grill-with-docs ')
    expect(app.find('[data-skill-picker]').exists()).toBe(false)
    expect(askCalls).toEqual([])

    await question.setValue('please /co now')
    await flushPromises()
    const el = question.element as HTMLTextAreaElement
    el.selectionStart = el.selectionEnd = 'please /co'.length
    await question.trigger('keydown', { key: 'Tab' })
    await flushPromises()

    expect(el.value).toBe('please /code-review now')
    expect(el.selectionStart).toBe('please /code-review '.length)
    expect(askCalls).toEqual([])
  }, 15_000)

  it('focuses the top match by default and moves focus with Up/Down', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/')
    await flushPromises()
    const selected = () =>
      app.find('[data-skill-option][aria-selected="true"]').attributes('data-skill-option')
    expect(selected()).toBe('code-review')

    await question.trigger('keydown', { key: 'ArrowDown' })
    await flushPromises()
    expect(selected()).toBe('golang-api')

    await question.trigger('keydown', { key: 'ArrowDown' })
    await flushPromises()
    expect(selected()).toBe('grill-with-docs')

    await question.trigger('keydown', { key: 'ArrowUp' })
    await flushPromises()
    expect(selected()).toBe('golang-api')
  }, 15_000)

  it('scrolls the focused Skill option into view when moving with Up/Down', async () => {
    const calls: Array<{ name: string | null, arg: unknown }> = []
    const original = Element.prototype.scrollIntoView
    Element.prototype.scrollIntoView = function (this: Element, arg?: unknown) {
      calls.push({ name: this.getAttribute('data-skill-option'), arg })
    } as typeof Element.prototype.scrollIntoView

    try {
      const app = await mountApp()
      const question = app.find('#question')

      await question.setValue('/')
      await flushPromises()

      await question.trigger('keydown', { key: 'ArrowDown' })
      await flushPromises()
      expect(calls.at(-1)).toEqual({ name: 'golang-api', arg: { block: 'nearest' } })

      await question.trigger('keydown', { key: 'ArrowUp' })
      await flushPromises()
      expect(calls.at(-1)).toEqual({ name: 'code-review', arg: { block: 'nearest' } })

      await question.trigger('keydown', { key: 'ArrowUp' })
      await flushPromises()
      expect(calls.at(-1)).toEqual({ name: 'review', arg: { block: 'nearest' } })
    } finally {
      Element.prototype.scrollIntoView = original
    }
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

  it('accepts a Skill clicked in the picker, keeping focus and cursor after the name', async () => {
    const app = await mountApp(document.body)
    const question = app.find('#question')
    const el = question.element as HTMLTextAreaElement

    await question.setValue('ask /re')
    await flushPromises()
    await app.find('[data-skill-option="review"]').trigger('click')
    await flushPromises()

    expect(el.value).toBe('ask /review ')
    expect(el.selectionStart).toBe('ask /review '.length)
    expect(document.activeElement).toBe(el)
    expect(app.find('[data-skill-picker]').exists()).toBe(false)
  }, 15_000)

  it('submits on Enter when the token is already an exact Skill name', async () => {
    const app = await mountApp()
    const question = app.find('#question')

    await question.setValue('/review')
    await flushPromises()
    expect(app.find('[data-skill-picker]').exists()).toBe(true)

    await question.trigger('keydown', { key: 'Enter' })
    await askStarted
    await flushPromises()

    expect(askCalls).toEqual([['/review', 1]])
  }, 15_000)

  it('does nothing on Tab with no matching Skill while a Skill command token is active', async () => {
    const app = await mountApp()
    const question = app.find('#question')
    const el = question.element as HTMLTextAreaElement
    el.focus()

    await question.setValue('/zzz')
    await flushPromises()
    expect(app.find('[data-skill-picker]').exists()).toBe(false)

    const event = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true })
    el.dispatchEvent(event)
    await flushPromises()

    expect(event.defaultPrevented).toBe(true)
    expect(el.value).toBe('/zzz')
    expect(askCalls).toEqual([])

    await question.setValue('plain text')
    await flushPromises()
    const plainTab = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true })
    el.dispatchEvent(plainTab)
    expect(plainTab.defaultPrevented).toBe(false)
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

  it('does not swallow Escape while the picker is closed', async () => {
    const app = await mountApp()
    const question = app.find('#question')
    const el = question.element as HTMLTextAreaElement

    await question.setValue('/re')
    await flushPromises()
    const openEscape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    el.dispatchEvent(openEscape)
    await flushPromises()
    expect(openEscape.defaultPrevented).toBe(true)
    expect(app.find('[data-skill-picker]').exists()).toBe(false)

    const dismissedEscape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    el.dispatchEvent(dismissedEscape)
    await flushPromises()
    expect(dismissedEscape.defaultPrevented).toBe(false)

    await question.setValue('/zzz')
    await flushPromises()
    const noMatchEscape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    el.dispatchEvent(noMatchEscape)
    await flushPromises()
    expect(noMatchEscape.defaultPrevented).toBe(false)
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
