import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import SessionPanel from './SessionPanel.vue'

describe('SessionPanel', () => {
  it('shows a Sessions panel with Local section and create control', () => {
    const wrapper = mount(SessionPanel, {
      props: {
        sessions: [
          { id: 'a', title: 'First question' },
          { id: 'b', title: '' },
        ],
        activeId: 'a',
        disabled: false,
      },
    })

    expect(wrapper.find('[data-session-panel]').exists()).toBe(true)
    expect(wrapper.find('[data-session-store="local"]').exists()).toBe(true)
    expect(wrapper.find('[data-session-create]').exists()).toBe(true)
    const items = wrapper.findAll('[data-session-item]')
    expect(items).toHaveLength(2)
    expect(items[0].text()).toContain('First question')
    expect(items[1].text()).toContain('New Session')
    expect(wrapper.find('[data-session-item][data-session-active="true"]').text()).toContain(
      'First question',
    )
  })

  it('emits create and switch hooks', async () => {
    const wrapper = mount(SessionPanel, {
      props: {
        sessions: [{ id: 'a', title: 'One' }, { id: 'b', title: 'Two' }],
        activeId: 'a',
        disabled: false,
      },
    })

    await wrapper.find('[data-session-create]').trigger('click')
    expect(wrapper.emitted('create')).toHaveLength(1)

    await wrapper.find('[data-session-item="b"]').trigger('click')
    expect(wrapper.emitted('switch')).toEqual([['b']])
  })

  it('marks a busy Session and a pending-command Session', () => {
    const wrapper = mount(SessionPanel, {
      props: {
        sessions: [
          { id: 'open', title: 'Open Session' },
          { id: 'busy', title: 'Busy Session', busy: true },
          {
            id: 'pending',
            title: 'Pending Session',
            busy: true,
            pendingCommand: 'ls',
          },
        ],
        activeId: 'open',
        disabled: false,
      },
    })

    expect(wrapper.find('[data-session-item="busy"][data-session-busy="true"]').exists()).toBe(true)
    expect(wrapper.find('[data-session-item="busy"] [data-session-busy-indicator]').exists()).toBe(true)
    expect(
      wrapper.find('[data-session-item="pending"][data-session-pending-command="true"]').exists(),
    ).toBe(true)
    expect(
      wrapper.find('[data-session-item="pending"] [data-session-pending-indicator]').exists(),
    ).toBe(true)
    expect(wrapper.find('[data-session-item="open"] [data-session-busy-indicator]').exists()).toBe(
      false,
    )
  })
})
