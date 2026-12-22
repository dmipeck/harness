import { describe, expect, it } from 'vitest'
import { eventChunkText, eventErrorText, eventSessionId } from './chatEvents'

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
