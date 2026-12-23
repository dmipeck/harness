export type SessionInfo = {
  id: string
  title: string
  busy?: boolean
  pendingCommand?: string
}

export type ShellTraceView = {
  kind?: 'shell'
  command: string
  approved: boolean
  yolo?: boolean
  output: string
  error?: string
  reasoningContent?: string
}

export type SkillTraceView = {
  kind: 'skill'
  skill: string
  reasoningContent?: string
}

export type SessionTraceView = ShellTraceView | SkillTraceView

export type SessionTurnView = {
  question: string
  answer: string
  reasoning?: string
  error?: string
  traces: SessionTraceView[]
}

export type ChatTurn = {
  question: string
  answer: string
  reasoningBlocks: string[]
  pendingCommand: string
  traces: SessionTraceView[]
}

function asRecord(value: unknown): Record<string, unknown> | null {
  if (!value || typeof value !== 'object') {
    return null
  }
  return value as Record<string, unknown>
}

function stringField(record: Record<string, unknown>, ...keys: string[]): string {
  for (const key of keys) {
    const value = record[key]
    if (typeof value === 'string') {
      return value
    }
  }
  return ''
}

function boolField(record: Record<string, unknown>, ...keys: string[]): boolean {
  for (const key of keys) {
    const value = record[key]
    if (typeof value === 'boolean') {
      return value
    }
  }
  return false
}

export function normalizeSessionInfo(value: unknown): SessionInfo | null {
  const record = asRecord(value)
  if (!record) {
    return null
  }
  const id = stringField(record, 'id', 'ID')
  if (id === '') {
    return null
  }
  const pendingCommand = stringField(record, 'pendingCommand', 'PendingCommand')
  return {
    id,
    title: stringField(record, 'title', 'Title'),
    busy: boolField(record, 'busy', 'Busy'),
    pendingCommand: pendingCommand === '' ? undefined : pendingCommand,
  }
}

export function normalizeSessionTurnView(value: unknown): SessionTurnView | null {
  const record = asRecord(value)
  if (!record) {
    return null
  }
  const question = stringField(record, 'question', 'Question')
  const answer = stringField(record, 'answer', 'Answer')
  const rawTraces = record.traces ?? record.Traces
  const traces: SessionTraceView[] = []
  if (Array.isArray(rawTraces)) {
    for (const item of rawTraces) {
      const trace = asRecord(item)
      if (!trace) {
        continue
      }
      const kind = stringField(trace, 'kind', 'Kind')
      if (kind === 'skill') {
        const skill = stringField(trace, 'skill', 'Skill')
        if (skill === '') {
          continue
        }
        traces.push({ kind: 'skill', skill })
        continue
      }
      const command = stringField(trace, 'command', 'Command')
      if (command === '') {
        continue
      }
      const reasoningContent = stringField(trace, 'reasoningContent', 'ReasoningContent')
      const error = stringField(trace, 'error', 'Error')
      const yolo = boolField(trace, 'yolo', 'YOLO')
      traces.push({
        command,
        approved: boolField(trace, 'approved', 'Approved'),
        ...(yolo ? { yolo: true } : {}),
        output: stringField(trace, 'output', 'Output'),
        ...(error === '' ? {} : { error }),
        ...(reasoningContent === '' ? {} : { reasoningContent }),
      })
    }
  }
  const reasoning = stringField(record, 'reasoning', 'Reasoning')
  const error = stringField(record, 'error', 'Error')
  return {
    question,
    answer,
    ...(reasoning === '' ? {} : { reasoning }),
    ...(error === '' ? {} : { error }),
    traces,
  }
}

export function normalizeSessionList(value: unknown): SessionInfo[] {
  if (!Array.isArray(value)) {
    return []
  }
  const out: SessionInfo[] = []
  for (const item of value) {
    const info = normalizeSessionInfo(item)
    if (info) {
      out.push(info)
    }
  }
  return out
}

export function normalizeSessionTurns(value: unknown): SessionTurnView[] {
  if (!Array.isArray(value)) {
    return []
  }
  const out: SessionTurnView[] = []
  for (const item of value) {
    const turn = normalizeSessionTurnView(item)
    if (turn) {
      out.push(turn)
    }
  }
  return out
}

/** Wails returns multi-value Go results as a slice of non-error outputs. */
export function parseCurrentSession(value: unknown): {
  info: SessionInfo
  turns: SessionTurnView[]
} {
  if (Array.isArray(value) && value.length >= 2) {
    const info = normalizeSessionInfo(value[0])
    if (info) {
      return { info, turns: normalizeSessionTurns(value[1]) }
    }
  }
  const record = asRecord(value)
  if (record) {
    const info = normalizeSessionInfo(record.info ?? record.Info ?? record)
    const turns = normalizeSessionTurns(record.turns ?? record.Turns)
    if (info) {
      return { info, turns }
    }
  }
  return { info: { id: '', title: '' }, turns: [] }
}

export function sessionLabel(session: SessionInfo): string {
  const title = session.title.trim()
  return title === '' ? 'New Session' : title
}

export function turnsFromSessionViews(views: SessionTurnView[]): ChatTurn[] {
  return views.map((view) => ({
    question: view.question,
    answer: view.answer,
    reasoningBlocks: [
      ...view.traces.map((trace) => trace.reasoningContent ?? ''),
      view.reasoning ?? '',
    ].filter((reasoning) => reasoning !== ''),
    pendingCommand: '',
    traces: view.traces.map((trace) => ({ ...trace })),
  }))
}
