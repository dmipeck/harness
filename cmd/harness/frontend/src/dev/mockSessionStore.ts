import type { SessionInfo, SessionTurnView } from '@/lib/sessions'

type StoredSession = {
  id: string
  title: string
  turns: SessionTurnView[]
  busy?: boolean
  pendingCommand?: string
}

function newId() {
  return crypto.randomUUID().replaceAll('-', '')
}

function cloneSession(entry: StoredSession): StoredSession {
  return {
    id: entry.id,
    title: entry.title,
    busy: entry.busy,
    pendingCommand: entry.pendingCommand,
    turns: entry.turns.map((turn) => ({
      question: turn.question,
      answer: turn.answer,
      ...(turn.reasoning === undefined ? {} : { reasoning: turn.reasoning }),
      traces: turn.traces.map((trace) => ({ ...trace })),
    })),
  }
}

/** In-memory Session store for Vite mock demos (mirrors ChatService Session API). */
export function createMockSessionStore(seed?: StoredSession[], initialWorkspace = '/tmp/project') {
  const byWorkspace = new Map<string, Map<string, StoredSession>>()
  let workspace = initialWorkspace
  let activeId = ''

  function sessionsFor(path: string) {
    let sessions = byWorkspace.get(path)
    if (!sessions) {
      sessions = new Map()
      byWorkspace.set(path, sessions)
    }
    return sessions
  }

  const initial = sessionsFor(workspace)
  for (const entry of seed ?? []) {
    initial.set(entry.id, cloneSession(entry))
  }

  if (initial.size === 0) {
    const id = newId()
    initial.set(id, { id, title: '', turns: [] })
    activeId = id
  } else {
    activeId = [...initial.keys()][0]
  }

  return {
    currentWorkspace(): string {
      return workspace
    },
    listSessions(): SessionInfo[] {
      return [...sessionsFor(workspace).values()].map((session) => ({
        id: session.id,
        title: session.title,
        busy: Boolean(session.busy),
        pendingCommand: session.pendingCommand,
      }))
    },
    createSession(): SessionInfo {
      const id = newId()
      const created = { id, title: '', turns: [] }
      sessionsFor(workspace).set(id, created)
      activeId = id
      return { id, title: '' }
    },
    currentSession(): { info: SessionInfo; turns: SessionTurnView[] } {
      const session = sessionsFor(workspace).get(activeId)
      if (!session) {
        const created = this.createSession()
        return { info: created, turns: [] }
      }
      return {
        info: {
          id: session.id,
          title: session.title,
          busy: Boolean(session.busy),
          pendingCommand: session.pendingCommand,
        },
        turns: session.turns.map((turn) => ({
          question: turn.question,
          answer: turn.answer,
          traces: turn.traces.map((trace) => ({ ...trace })),
        })),
      }
    },
    switchSession(id: string): SessionTurnView[] {
      const session = sessionsFor(workspace).get(id)
      if (!session) {
        throw new Error('Session not found')
      }
      activeId = id
      return session.turns.map((turn) => ({
        question: turn.question,
        answer: turn.answer,
        traces: turn.traces.map((trace) => ({ ...trace })),
      }))
    },
    renameSession(id: string, title: string): SessionInfo {
      const sessions = sessionsFor(workspace)
      const session = sessions.get(id)
      if (!session) {
        throw new Error('Session not found')
      }
      session.title = title
      return { id: session.id, title: session.title }
    },
    deleteSession(id: string): void {
      const sessions = sessionsFor(workspace)
      if (!sessions.has(id)) {
        throw new Error('Session not found')
      }
      const wasOpen = id === activeId
      sessions.delete(id)
      if (wasOpen) {
        this.createSession()
      }
    },
    setWorkspace(path: string): { info: SessionInfo; turns: SessionTurnView[] } {
      const cleaned = path.trim()
      if (cleaned === '') {
        throw new Error('Workspace must not be empty')
      }
      workspace = cleaned
      const sessions = sessionsFor(workspace)
      const persisted = [...sessions.values()].filter((session) => session.turns.length > 0)
      if (persisted.length === 0) {
        const created = this.createSession()
        return { info: created, turns: [] }
      }
      const latest = persisted[persisted.length - 1]
      activeId = latest.id
      return {
        info: {
          id: latest.id,
          title: latest.title,
          busy: Boolean(latest.busy),
          pendingCommand: latest.pendingCommand,
        },
        turns: latest.turns.map((turn) => ({
          question: turn.question,
          answer: turn.answer,
          traces: turn.traces.map((trace) => ({ ...trace })),
        })),
      }
    },
  }
}
