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

/** In-memory Session store for Vite mock demos (mirrors ChatService Session API). */
export function createMockSessionStore(seed?: StoredSession[]) {
  const sessions = new Map<string, StoredSession>()
  let activeId = ''

  for (const entry of seed ?? []) {
    sessions.set(entry.id, {
      id: entry.id,
      title: entry.title,
      busy: entry.busy,
      pendingCommand: entry.pendingCommand,
      turns: entry.turns.map((turn) => ({
        question: turn.question,
        answer: turn.answer,
        traces: turn.traces.map((trace) => ({ ...trace })),
      })),
    })
  }

  if (sessions.size === 0) {
    const id = newId()
    sessions.set(id, { id, title: '', turns: [] })
    activeId = id
  } else {
    activeId = [...sessions.keys()][0]
  }

  return {
    listSessions(): SessionInfo[] {
      return [...sessions.values()].map((session) => ({
        id: session.id,
        title: session.title,
        busy: Boolean(session.busy),
        pendingCommand: session.pendingCommand,
      }))
    },
    createSession(): SessionInfo {
      const id = newId()
      const created = { id, title: '', turns: [] }
      sessions.set(id, created)
      activeId = id
      return { id, title: '' }
    },
    currentSession(): { info: SessionInfo; turns: SessionTurnView[] } {
      const session = sessions.get(activeId)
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
      const session = sessions.get(id)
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
  }
}
