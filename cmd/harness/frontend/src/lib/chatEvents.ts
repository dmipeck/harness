/** Reads sessionId from Session-aware chat event payloads (camel or Pascal). */
export function eventSessionId(data: unknown): string {
  if (!data || typeof data !== 'object') {
    return ''
  }
  const value = data as Record<string, unknown>
  if (typeof value.sessionId === 'string') {
    return value.sessionId
  }
  if (typeof value.SessionID === 'string') {
    return value.SessionID
  }
  return ''
}

/** Reads streamed answer text from chat:answer-chunk payloads. */
export function eventChunkText(data: unknown): string {
  if (typeof data === 'string') {
    return data
  }
  if (!data || typeof data !== 'object') {
    return ''
  }
  const value = data as Record<string, unknown>
  if (typeof value.chunk === 'string') {
    return value.chunk
  }
  if (typeof value.Chunk === 'string') {
    return value.Chunk
  }
  return ''
}

/** Reads provider error text from chat:provider-error payloads. */
export function eventErrorText(data: unknown): string {
  if (typeof data === 'string') {
    return data
  }
  if (!data || typeof data !== 'object') {
    return ''
  }
  const value = data as Record<string, unknown>
  if (typeof value.error === 'string') {
    return value.error
  }
  if (typeof value.Error === 'string') {
    return value.Error
  }
  return ''
}

/** Reads the Skill name from chat:skill-trace payloads. */
export function eventSkillName(data: unknown): string {
  if (!data || typeof data !== 'object') {
    return ''
  }
  const value = data as Record<string, unknown>
  if (typeof value.skill === 'string') {
    return value.skill
  }
  if (typeof value.Skill === 'string') {
    return value.Skill
  }
  return ''
}

/** Reads step and streamed reasoning text from chat:reasoning-chunk payloads. */
export function eventReasoningChunk(data: unknown): { step: number, chunk: string } | null {
  if (!data || typeof data !== 'object') {
    return null
  }
  const value = data as Record<string, unknown>
  const step = typeof value.step === 'number'
    ? value.step
    : typeof value.Step === 'number' ? value.Step : 0
  const chunk = typeof value.chunk === 'string'
    ? value.chunk
    : typeof value.Chunk === 'string' ? value.Chunk : ''
  if (chunk === '') {
    return null
  }
  return { step, chunk }
}
