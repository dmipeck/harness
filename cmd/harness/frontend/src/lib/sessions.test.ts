import { describe, expect, it } from 'vitest'
import {
  parseCurrentSession,
  sessionLabel,
  turnsFromSessionViews,
  type SessionInfo,
  type SessionTurnView,
} from './sessions'

describe('sessionLabel', () => {
  it('uses New Session when the title is empty', () => {
    expect(sessionLabel({ id: 'a', title: '' })).toBe('New Session')
  })

  it('uses the Session title when present', () => {
    expect(sessionLabel({ id: 'a', title: 'What is harness?' })).toBe('What is harness?')
  })
})

describe('turnsFromSessionViews', () => {
  it('maps Session Turns into the chat Turn shape', () => {
    const views: SessionTurnView[] = [
      {
        question: 'list files',
        answer: 'done',
        traces: [{ command: 'ls', approved: true, output: 'a.txt' }],
      },
    ]
    expect(turnsFromSessionViews(views)).toEqual([
      {
        question: 'list files',
        answer: 'done',
        reasoningBlocks: [],
        pendingCommand: '',
        traces: [{ command: 'ls', approved: true, output: 'a.txt' }],
      },
    ])
  })
})

describe('parseCurrentSession', () => {
  it('reads Wails multi-return as Session plus Turns', () => {
    const info: SessionInfo = { id: 's1', title: 'Hello' }
    const turns: SessionTurnView[] = [
      { question: 'Hello', answer: 'Hi', traces: [] },
    ]
    expect(parseCurrentSession([info, turns])).toEqual({
      info: { id: 's1', title: 'Hello', busy: false, pendingCommand: undefined },
      turns,
    })
  })

  it('keeps busy and pendingCommand flags from SessionInfo', () => {
    const info = {
      ID: 's2',
      Title: 'Shell wait',
      Busy: true,
      PendingCommand: 'ls',
    }
    const { info: parsed } = parseCurrentSession([info, []])
    expect(parsed).toEqual({
      id: 's2',
      title: 'Shell wait',
      busy: true,
      pendingCommand: 'ls',
    })
  })
})

describe('Turn reasoning', () => {
  it('keeps Tool reasoning and answer reasoning as ordered blocks', () => {
    const views: SessionTurnView[] = [
      {
        question: 'Run',
        answer: 'done',
        reasoning: 'final thought',
        traces: [{
          command: 'ls',
          approved: true,
          output: 'a.txt',
          reasoningContent: 'tool thought',
        }],
      },
    ]
    expect(turnsFromSessionViews(views)).toEqual([
      {
        question: 'Run',
        answer: 'done',
        reasoningBlocks: ['tool thought', 'final thought'],
        pendingCommand: '',
        traces: [{
          command: 'ls',
          approved: true,
          output: 'a.txt',
          reasoningContent: 'tool thought',
        }],
      },
    ])
  })

  it('normalizes reasoning fields on Session Turns', () => {
    const { turns } = parseCurrentSession([
      { ID: 's1', Title: 'Reasoning' },
      [{
        Question: 'Run',
        Answer: 'done',
        Reasoning: 'final thought',
        Traces: [{
          Command: 'ls',
          Approved: true,
          Output: 'a.txt',
          ReasoningContent: 'tool thought',
        }],
      }],
    ])
    expect(turns).toEqual([{
      question: 'Run',
      answer: 'done',
      reasoning: 'final thought',
      traces: [{
        command: 'ls',
        approved: true,
        output: 'a.txt',
        reasoningContent: 'tool thought',
      }],
    }])
  })
})
