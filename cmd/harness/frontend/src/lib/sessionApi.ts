import {
  normalizeSessionInfo,
  normalizeSessionList,
  normalizeSessionTurns,
  parseCurrentSession,
  type SessionInfo,
  type SessionTurnView,
} from './sessions'

export type SessionCall = (methodName: string, ...args: unknown[]) => Promise<unknown>

export type SessionApi = {
  listSessions: () => Promise<SessionInfo[]>
  createSession: () => Promise<SessionInfo>
  currentSession: () => Promise<{ info: SessionInfo; turns: SessionTurnView[] }>
  switchSession: (id: string) => Promise<SessionTurnView[]>
  currentWorkspace: () => Promise<string>
  setWorkspace: (workspace: string) => Promise<{ info: SessionInfo; turns: SessionTurnView[] }>
}

export function createSessionApi(call: SessionCall): SessionApi {
  return {
    async listSessions() {
      return normalizeSessionList(await call('main.ChatService.ListSessions'))
    },
    async createSession() {
      const info = normalizeSessionInfo(await call('main.ChatService.CreateSession'))
      if (!info) {
        throw new Error('CreateSession returned no Session')
      }
      return info
    },
    async currentSession() {
      return parseCurrentSession(await call('main.ChatService.CurrentSession'))
    },
    async switchSession(id: string) {
      return normalizeSessionTurns(await call('main.ChatService.SwitchSession', id))
    },
    async currentWorkspace() {
      const value = await call('main.ChatService.CurrentWorkspace')
      return typeof value === 'string' ? value : ''
    },
    async setWorkspace(workspace: string) {
      return parseCurrentSession(await call('main.ChatService.SetWorkspace', workspace))
    },
  }
}
