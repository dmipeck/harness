import { describe, expect, it } from 'vitest'
import { eventChunkText, eventErrorText, eventReasoningChunk, eventSessionId } from './chatEvents'

describe('eventSessionId', () => {
  it('reads camelCase and PascalCase session ids', () => {
    expect(eventSessionId({ sessionId: 'abc' })).toBe('abc')
    expect(eventSessionId({ SessionID: 'def' })).toBe('def')
    expect(eventSessionId('plain')).toBe('')
  })
})

describe('eventChunkText', () => {
  it('reads Session-aware chunk payloads and legacy strings', () => {
    expect(eventChunkText({ sessionId: 's1', chunk: 'Hi' })).toBe('Hi')
    expect(eventChunkText({ SessionID: 's1', Chunk: 'Yo' })).toBe('Yo')
    expect(eventChunkText('legacy')).toBe('legacy')
  })
})

describe('eventErrorText', () => {
  it('reads Session-aware error payloads and legacy strings', () => {
    expect(eventErrorText({ sessionId: 's1', error: 'down' })).toBe('down')
    expect(eventErrorText({ SessionID: 's1', Error: 'fail' })).toBe('fail')
    expect(eventErrorText('legacy error')).toBe('legacy error')
  })
})

describe('eventReasoningChunk', () => {
  it('reads step and chunk from camelCase and PascalCase payloads', () => {
    expect(eventReasoningChunk({ sessionId: 's1', step: 2, chunk: 'think' })).toEqual({
      step: 2,
      chunk: 'think',
    })
    expect(eventReasoningChunk({ SessionID: 's1', Step: 1, Chunk: 'more' })).toEqual({
      step: 1,
      chunk: 'more',
    })
  })

  it('returns null for empty or malformed payloads', () => {
    expect(eventReasoningChunk({ sessionId: 's1', chunk: '' })).toBeNull()
    expect(eventReasoningChunk('legacy')).toBeNull()
  })
})
