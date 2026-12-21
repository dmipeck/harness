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
        workspace: '/tmp/project',
      },
    })

    expect(wrapper.find('[data-session-panel]').exists()).toBe(true)
    expect(wrapper.find('[data-session-store="local"]').exists()).toBe(true)
    expect(wrapper.find('[data-session-create]').exists()).toBe(true)
    expect(wrapper.find('[data-workspace-picker]').exists()).toBe(true)
    const items = wrapper.findAll('[data-session-item]')
    expect(items).toHaveLength(2)
    expect(items[0].text()).toContain('First question')
    expect(items[1].text()).toContain('New Session')
    expect(wrapper.find('[data-session-item][data-session-active="true"]').text()).toContain(
      'First question',
    )
  })

  it('emits create, switch, and workspace hooks', async () => {
    const wrapper = mount(SessionPanel, {
      props: {
        sessions: [{ id: 'a', title: 'One' }, { id: 'b', title: 'Two' }],
        activeId: 'a',
        disabled: false,
        workspace: '/tmp/project-a',
      },
    })

    await wrapper.find('[data-session-create]').trigger('click')
    expect(wrapper.emitted('create')).toHaveLength(1)

    await wrapper.find('[data-session-item="b"] button').trigger('click')
    expect(wrapper.emitted('switch')).toEqual([['b']])

    await wrapper.find('[data-workspace-path]').setValue('/tmp/project-b')
    await wrapper.find('[data-workspace-picker]').trigger('submit')
    expect(wrapper.emitted('workspace')).toEqual([['/tmp/project-b']])
  })

  it('emits rename with the edited Session title', async () => {
    const wrapper = mount(SessionPanel, {
      props: {
        sessions: [{ id: 'a', title: 'First question' }],
        activeId: 'a',
        disabled: false,
        workspace: '/tmp/project',
      },
    })

    await wrapper.find('[data-session-rename="a"]').trigger('click')
    const input = wrapper.find('[data-session-rename-input="a"]')
    expect(input.exists()).toBe(true)
    await input.setValue('Clearer Session title')
    await input.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('rename')).toEqual([['a', 'Clearer Session title']])
  })

  it('emits delete for a Session', async () => {
    const wrapper = mount(SessionPanel, {
      props: {
        sessions: [
          { id: 'a', title: 'Keep' },
          { id: 'b', title: 'Remove' },
        ],
        activeId: 'a',
        disabled: false,
        workspace: '/tmp/project',
      },
    })

    await wrapper.find('[data-session-delete="b"]').trigger('click')
    expect(wrapper.emitted('delete')).toEqual([['b']])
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
        workspace: '/tmp/project',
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
