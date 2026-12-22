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
  title: 'Skill trace',
  busy: false,
  pendingCommand: '',
}

describe('Skill Tool traces in the transcript', () => {
  let wrapper: VueWrapper | undefined

  beforeEach(() => {
    for (const key of Object.keys(eventHandlers)) {
      delete eventHandlers[key]
    }
    for (const key of Object.keys(callHandlers)) {
      delete callHandlers[key]
    }

    setCall('main.ChatService.CurrentWorkspace', async () => '/tmp/workspace')
    setCall('main.ChatService.ListSkills', async () => [])
    setCall('main.ChatService.CurrentSession', async () => ({
      info: sessionInfo,
      turns: [
        {
          question: 'use review',
          answer: 'done',
          traces: [
            { command: 'ls', approved: true, output: 'a.txt' },
            { kind: 'skill', skill: 'review' },
          ],
        },
      ],
    }))
    setCall('main.ChatService.ListSessions', async () => [sessionInfo])
  })

  afterEach(() => {
    wrapper?.unmount()
    wrapper = undefined
  })

  it('renders skill traces non-interactively beside shell traces', async () => {
    const { default: App } = await import('./App.vue')
    wrapper = mount(App)
    await flushPromises()

    const shellTraces = wrapper.findAll('[data-chat-shell-trace]')
    expect(shellTraces).toHaveLength(1)
    expect(shellTraces[0].text()).toContain('ls')
    expect(shellTraces[0].find('[data-chat-shell-output]').exists()).toBe(true)

    const skillTraces = wrapper.findAll('[data-chat-skill-trace]')
    expect(skillTraces).toHaveLength(1)
    expect(skillTraces[0].text()).toContain('review')
    expect(skillTraces[0].find('[data-chat-shell-output]').exists()).toBe(false)
    expect(skillTraces[0].find('[data-chat-approve]').exists()).toBe(false)
    expect(skillTraces[0].find('[data-chat-reject]').exists()).toBe(false)

    expect(wrapper.find('[data-chat-approve]').exists()).toBe(false)
    expect(wrapper.find('[data-chat-reject]').exists()).toBe(false)
  })

  it('shows a model-invoked skill trace live while the turn streams', async () => {
    setCall('main.ChatService.CurrentSession', async () => ({
      info: sessionInfo,
      turns: [],
    }))
    let releaseAsk: (() => void) | undefined
    setCall('main.ChatService.AskTurn', async () => {
      await new Promise<void>((resolve) => {
        releaseAsk = resolve
      })
      return null
    })
    const { default: App } = await import('./App.vue')
    wrapper = mount(App)
    await flushPromises()

    const question = wrapper.find('#question')
    await question.setValue('use review')
    await question.trigger('keydown', { key: 'Enter' })
    await flushPromises()

    for (const handler of eventHandlers['chat:skill-trace'] ?? []) {
      handler({ data: { sessionId: 'sess-1', skill: 'review' } })
    }
    await flushPromises()

    const skillTraces = wrapper.findAll('[data-chat-skill-trace]')
    expect(skillTraces).toHaveLength(1)
    expect(skillTraces[0].text()).toContain('review')
    expect(skillTraces[0].find('[data-chat-approve]').exists()).toBe(false)
    expect(skillTraces[0].find('[data-chat-reject]').exists()).toBe(false)

    releaseAsk?.()
    await flushPromises()
  })
})
