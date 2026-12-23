import { describe, expect, it, vi } from 'vitest'
import { createSessionApi } from './sessionApi'

describe('createSessionApi', () => {
  it('lists Sessions from ChatService.ListSessions', async () => {
    const call = vi.fn().mockResolvedValue([
      { id: 'a', title: 'First' },
      { id: 'b', title: '' },
    ])
    const api = createSessionApi(call)
    await expect(api.listSessions()).resolves.toEqual([
      { id: 'a', title: 'First', busy: false, pendingCommand: undefined },
      { id: 'b', title: '', busy: false, pendingCommand: undefined },
    ])
    expect(call).toHaveBeenCalledWith('main.ChatService.ListSessions')
  })

  it('creates a Session and returns its info', async () => {
    const call = vi.fn().mockResolvedValue({ id: 'new', title: '' })
    const api = createSessionApi(call)
    await expect(api.createSession()).resolves.toEqual({
      id: 'new',
      title: '',
      busy: false,
      pendingCommand: undefined,
    })
    expect(call).toHaveBeenCalledWith('main.ChatService.CreateSession')
  })

  it('loads the current Session and its Turns', async () => {
    const call = vi.fn().mockResolvedValue([
      { id: 'cur', title: 'Ask' },
      [{ question: 'Ask', answer: 'Yes', traces: [] }],
    ])
    const api = createSessionApi(call)
    await expect(api.currentSession()).resolves.toEqual({
      info: { id: 'cur', title: 'Ask', busy: false, pendingCommand: undefined },
      turns: [{ question: 'Ask', answer: 'Yes', traces: [] }],
    })
    expect(call).toHaveBeenCalledWith('main.ChatService.CurrentSession')
  })

  it('switches Session and returns that Session’s Turns', async () => {
    const call = vi.fn().mockResolvedValue([
      { question: 'Earlier', answer: 'Reply', traces: [] },
    ])
    const api = createSessionApi(call)
    await expect(api.switchSession('a')).resolves.toEqual([
      { question: 'Earlier', answer: 'Reply', traces: [] },
    ])
    expect(call).toHaveBeenCalledWith('main.ChatService.SwitchSession', 'a')
  })

  it('renames a Session and returns its updated info', async () => {
    const call = vi.fn().mockResolvedValue({ id: 'a', title: 'Clearer title' })
    const api = createSessionApi(call)
    await expect(api.renameSession('a', 'Clearer title')).resolves.toEqual({
      id: 'a',
      title: 'Clearer title',
      busy: false,
      pendingCommand: undefined,
    })
    expect(call).toHaveBeenCalledWith('main.ChatService.RenameSession', 'a', 'Clearer title')
  })

  it('deletes a Session', async () => {
    const call = vi.fn().mockResolvedValue(undefined)
    const api = createSessionApi(call)
    await expect(api.deleteSession('a')).resolves.toBeUndefined()
    expect(call).toHaveBeenCalledWith('main.ChatService.DeleteSession', 'a')
  })

  it('reads the current Workspace', async () => {
    const call = vi.fn().mockResolvedValue('/tmp/project')
    const api = createSessionApi(call)
    await expect(api.currentWorkspace()).resolves.toBe('/tmp/project')
    expect(call).toHaveBeenCalledWith('main.ChatService.CurrentWorkspace')
  })

  it('changes Workspace and returns that Workspace’s Session', async () => {
    const call = vi.fn().mockResolvedValue([
      { id: 'ws-b', title: 'In B' },
      [{ question: 'In B', answer: 'ok', traces: [] }],
    ])
    const api = createSessionApi(call)
    await expect(api.setWorkspace('/tmp/b')).resolves.toEqual({
      info: { id: 'ws-b', title: 'In B', busy: false, pendingCommand: undefined },
      turns: [{ question: 'In B', answer: 'ok', traces: [] }],
    })
    expect(call).toHaveBeenCalledWith('main.ChatService.SetWorkspace', '/tmp/b')
  })

  it('reads and sets YOLO mode', async () => {
    const call = vi.fn().mockResolvedValueOnce(true).mockResolvedValueOnce(undefined)
    const api = createSessionApi(call)
    await expect(api.yoloMode()).resolves.toBe(true)
    await expect(api.setYoloMode(true)).resolves.toBeUndefined()
    expect(call).toHaveBeenNthCalledWith(1, 'main.ChatService.YOLO')
    expect(call).toHaveBeenNthCalledWith(2, 'main.ChatService.SetYOLO', true)
  })
})
