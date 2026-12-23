import {
  normalizeSessionInfo,
  normalizeSessionList,
  normalizeSessionTurns,
  parseCurrentSession,
  type SessionInfo,
  type SessionTurnView,
} from './sessions'

export type SessionCall = (methodName: string, ...args: unknown[]) => Promise<unknown>

export type SkillInfo = {
  name: string
  description: string
}

export type SessionApi = {
  listSkills: () => Promise<SkillInfo[]>
  listSessions: () => Promise<SessionInfo[]>
  createSession: () => Promise<SessionInfo>
  currentSession: () => Promise<{ info: SessionInfo; turns: SessionTurnView[] }>
  switchSession: (id: string) => Promise<SessionTurnView[]>
  renameSession: (id: string, title: string) => Promise<SessionInfo>
  deleteSession: (id: string) => Promise<void>
  currentWorkspace: () => Promise<string>
  setWorkspace: (workspace: string) => Promise<{ info: SessionInfo; turns: SessionTurnView[] }>
  yoloMode: () => Promise<boolean>
  setYoloMode: (enabled: boolean) => Promise<void>
}

function normalizeSkillList(value: unknown): SkillInfo[] {
  if (!Array.isArray(value)) {
    return []
  }
  const skills: SkillInfo[] = []
  for (const item of value) {
    if (!item || typeof item !== 'object') {
      continue
    }
    const record = item as Record<string, unknown>
    const name = typeof record.name === 'string'
      ? record.name
      : typeof record.Name === 'string' ? record.Name : ''
    const description = typeof record.description === 'string'
      ? record.description
      : typeof record.Description === 'string' ? record.Description : ''
    if (name !== '') {
      skills.push({ name, description })
    }
  }
  return skills
}

export function createSessionApi(call: SessionCall): SessionApi {
  return {
    async listSkills() {
      return normalizeSkillList(await call('main.ChatService.ListSkills'))
    },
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
    async renameSession(id: string, title: string) {
      const info = normalizeSessionInfo(await call('main.ChatService.RenameSession', id, title))
      if (!info) {
        throw new Error('RenameSession returned no Session')
      }
      return info
    },
    async deleteSession(id: string) {
      await call('main.ChatService.DeleteSession', id)
    },
    async currentWorkspace() {
      const value = await call('main.ChatService.CurrentWorkspace')
      return typeof value === 'string' ? value : ''
    },
    async setWorkspace(workspace: string) {
      return parseCurrentSession(await call('main.ChatService.SetWorkspace', workspace))
    },
    async yoloMode() {
      return (await call('main.ChatService.YOLO')) === true
    },
    async setYoloMode(enabled: boolean) {
      await call('main.ChatService.SetYOLO', enabled)
    },
  }
}
