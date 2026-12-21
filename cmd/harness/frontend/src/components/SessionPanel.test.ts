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

    await wrapper.find('[data-session-item="b"] button').trigger('click')
    expect(wrapper.emitted('switch')).toEqual([['b']])
  })

  it('emits rename with the edited Session title', async () => {
    const wrapper = mount(SessionPanel, {
      props: {
        sessions: [{ id: 'a', title: 'First question' }],
        activeId: 'a',
        disabled: false,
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
      },
    })

    await wrapper.find('[data-session-delete="b"]').trigger('click')
    expect(wrapper.emitted('delete')).toEqual([['b']])
  })
})
