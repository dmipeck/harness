<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch, type ComponentPublicInstance } from 'vue'
import { Call, Events } from '@wailsio/runtime'
import SessionPanel from '@/components/SessionPanel.vue'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { eventChunkText, eventErrorText, eventReasoningChunk, eventSessionId, eventSkillName } from '@/lib/chatEvents'
import { createSessionApi, type SkillInfo } from '@/lib/sessionApi'
import {
  turnsFromSessionViews,
  type SessionInfo,
  type SessionTurnView,
  type ShellTraceView,
  type SkillTraceView,
} from '@/lib/sessions'

type ShellTrace = ShellTraceView & { running?: boolean }
type TurnTrace = ShellTrace | SkillTraceView

type Turn = {
  question: string
  answer: string
  reasoningBlocks: string[]
  pendingCommand: string
  traces: TurnTrace[]
}

function isSkillTrace(trace: TurnTrace): trace is SkillTraceView {
  return trace.kind === 'skill'
}

function turnHasRunningTrace(turn: Turn) {
  return turn.traces.some((trace) => !isSkillTrace(trace) && trace.running === true)
}

function findRunningTrace(turn: Turn, command?: string): ShellTrace | undefined {
  return [...turn.traces].reverse().find((trace): trace is ShellTrace => {
    if (isSkillTrace(trace) || trace.running !== true) {
      return false
    }
    return command === undefined || trace.command === command
  })
}

type SkillToken = {
  start: number
  end: number
  query: string
}

function isSkillNameChar(char: string): boolean {
  return /^[a-z0-9-]$/.test(char)
}

function skillTokenAt(text: string, cursor: number): SkillToken | null {
  const pos = Math.max(0, Math.min(cursor, text.length))
  let start = pos
  while (start > 0 && !/\s/.test(text[start - 1] ?? '')) {
    start--
  }
  if (text[start] !== '/') {
    return null
  }
  let end = start + 1
  while (end < text.length && isSkillNameChar(text[end] ?? '')) {
    end++
  }
  const next = text[start + 1] ?? ''
  if (next !== '' && !/\s/.test(next) && !isSkillNameChar(next)) {
    return null
  }
  return { start, end, query: text.slice(start + 1, end) }
}

const sessionApi = createSessionApi((methodName, ...args) => Call.ByName(methodName, ...args))

const question = ref('')
const turns = ref<Turn[]>([])
const queuedBySession = ref<Record<string, string[]>>({})
const streamingBySession = ref<Record<string, boolean>>({})
const error = ref('')
const acceptingAnswer = ref(false)
const yolo = ref(false)
const sessions = ref<SessionInfo[]>([])
const activeSessionId = ref('')
const workspace = ref('')
const skills = ref<SkillInfo[]>([])
const skillPickerDismissed = ref(false)
const focusedSkillIndex = ref(0)
const skillPickerList = ref<HTMLElement | null>(null)
const cursorPosition = ref(0)
const questionInput = ref<ComponentPublicInstance | null>(null)
const chatContainer = ref<HTMLElement | null>(null)
const queued = computed(() => queuedBySession.value[activeSessionId.value] ?? [])
const canSend = computed(() => question.value.trim() !== '' || queued.value.length > 0)
const skillToken = computed(() => skillTokenAt(question.value, cursorPosition.value))
const matchingSkills = computed(() => {
  const token = skillToken.value
  if (!token) {
    return []
  }
  return skills.value
    .filter((skill) => skill.name.startsWith(token.query))
    .sort((a, b) => a.name.localeCompare(b.name))
})
const skillPickerOpen = computed(() =>
  skillToken.value !== null && !skillPickerDismissed.value && matchingSkills.value.length > 0,
)
const focusedSkill = computed(() => {
  if (!skillPickerOpen.value) {
    return undefined
  }
  return matchingSkills.value[Math.min(focusedSkillIndex.value, matchingSkills.value.length - 1)]
})
const skillTokenKey = computed(() => {
  const token = skillToken.value
  return token ? `${token.start}:${token.query}` : null
})

function syncCursorFromElement(target: EventTarget | null | undefined) {
  if (target instanceof HTMLTextAreaElement) {
    cursorPosition.value = target.selectionStart ?? target.value.length
  }
}

function syncCursorPosition(event?: Event) {
  syncCursorFromElement(event?.target)
}

watch(skillTokenKey, (key, previous) => {
  focusedSkillIndex.value = 0
  skillPickerDismissed.value = false
  if (key !== null && previous === null) {
    void refreshSkills()
  }
})

watch(skillPickerDismissed, (dismissed, wasDismissed) => {
  if (wasDismissed && !dismissed && skillToken.value !== null) {
    void refreshSkills()
  }
})

// The picker list is taller than its scroll box, so move the box with the focused option.
watch([skillPickerOpen, focusedSkillIndex, matchingSkills], () => {
  if (!skillPickerOpen.value) {
    return
  }
  void nextTick(() => {
    const list = skillPickerList.value
    if (!list) {
      return
    }
    const options = list.querySelectorAll<HTMLElement>('[data-skill-option]')
    options[focusedSkillIndex.value]?.scrollIntoView({ block: 'nearest' })
  })
})
const streaming = computed(() => streamingBySession.value[activeSessionId.value] ?? false)
const nextTurnBySession: Record<string, number> = {}
const currentTurnBySession: Record<string, number> = {}
const canceledBySession: Record<string, boolean> = {}
const releasingBySession: Record<string, boolean> = {}

function setSessionStreaming(sessionId: string, value: boolean) {
  streamingBySession.value = { ...streamingBySession.value, [sessionId]: value }
}

function queueFor(sessionId: string): string[] {
  const existing = queuedBySession.value[sessionId]
  if (existing) {
    return existing
  }
  const created: string[] = []
  queuedBySession.value = { ...queuedBySession.value, [sessionId]: created }
  return created
}

function setQueue(sessionId: string, items: string[]) {
  queuedBySession.value = { ...queuedBySession.value, [sessionId]: items }
}

function clearSessionLocalState(sessionId: string) {
  const nextQueued = { ...queuedBySession.value }
  delete nextQueued[sessionId]
  queuedBySession.value = nextQueued
  delete nextTurnBySession[sessionId]
  delete currentTurnBySession[sessionId]
  delete canceledBySession[sessionId]
  delete releasingBySession[sessionId]
  const nextStreaming = { ...streamingBySession.value }
  delete nextStreaming[sessionId]
  streamingBySession.value = nextStreaming
}

async function refreshSessions() {
  sessions.value = await sessionApi.listSessions()
}

async function refreshSkills() {
  try {
    skills.value = await sessionApi.listSkills()
  } catch {
    skills.value = []
  }
}

function applySessionViews(info: SessionInfo, views: SessionTurnView[]) {
  activeSessionId.value = info.id
  turns.value = turnsFromSessionViews(views)
  if (info.pendingCommand) {
    const current = turns.value[turns.value.length - 1]
    if (current && current.pendingCommand === '') {
      current.pendingCommand = info.pendingCommand
    }
  }
  // Opening a Session lands on its newest Turn; an old scroll offset from
  // another Session would otherwise point at unrelated content.
  void nextTick(scrollChatToBottom)
}

async function loadCurrentSession() {
  workspace.value = await sessionApi.currentWorkspace()
  const { info, turns: views } = await sessionApi.currentSession()
  applySessionViews(info, views)
  await Promise.all([refreshSessions(), refreshSkills()])
}

async function changeWorkspace(path: string) {
  error.value = ''
  acceptingAnswer.value = false
  try {
    const { info, turns: views } = await sessionApi.setWorkspace(path)
    workspace.value = await sessionApi.currentWorkspace()
    applySessionViews(info, views)
    acceptingAnswer.value = streaming.value
    await Promise.all([refreshSessions(), refreshSkills()])
  } catch (err) {
    error.value = err instanceof Error && err.message !== ''
      ? err.message
      : 'The Workspace could not be opened.'
  }
}

async function createSession() {
  error.value = ''
  acceptingAnswer.value = false
  try {
    const created = await sessionApi.createSession()
    activeSessionId.value = created.id
    turns.value = []
    setQueue(created.id, [])
    await refreshSessions()
  } catch (err) {
    error.value = err instanceof Error && err.message !== ''
      ? err.message
      : 'The Session could not be created.'
  }
}

async function switchSession(id: string) {
  if (id === activeSessionId.value) {
    return
  }
  error.value = ''
  acceptingAnswer.value = false
  try {
    const views = await sessionApi.switchSession(id)
    const listed = await sessionApi.listSessions()
    sessions.value = listed
    const info = listed.find((session) => session.id === id) ?? { id, title: '' }
    applySessionViews(info, views)
    acceptingAnswer.value = streaming.value
  } catch (err) {
    error.value = err instanceof Error && err.message !== ''
      ? err.message
      : 'The Session could not be opened.'
  }
}

async function renameSession(id: string, title: string) {
  error.value = ''
  try {
    await sessionApi.renameSession(id, title)
    await refreshSessions()
  } catch (err) {
    error.value = err instanceof Error && err.message !== ''
      ? err.message
      : 'The Session could not be renamed.'
  }
}

async function deleteSession(id: string) {
  error.value = ''
  try {
    await sessionApi.deleteSession(id)
    clearSessionLocalState(id)
    if (id === activeSessionId.value) {
      await loadCurrentSession()
      return
    }
    await refreshSessions()
  } catch (err) {
    error.value = err instanceof Error && err.message !== ''
      ? err.message
      : 'The Session could not be deleted.'
  }
}

function waitingForAnswer(turn: Turn, index: number) {
  return streaming.value
    && index === turns.value.length - 1
    && turn.answer === ''
    && turn.pendingCommand === ''
    && !turnHasRunningTrace(turn)
}

function shellCommand(data: unknown) {
  if (data && typeof data === 'object' && 'Command' in data) {
    const command = (data as { Command?: unknown }).Command
    return typeof command === 'string' ? command : ''
  }
  if (data && typeof data === 'object' && 'command' in data) {
    const command = (data as { command?: unknown }).command
    return typeof command === 'string' ? command : ''
  }
  return ''
}

function shellYolo(data: unknown): boolean {
  if (!data || typeof data !== 'object') {
    return false
  }
  const value = data as Record<string, unknown>
  return value.YOLO === true || value.yolo === true
}

function shellResult(data: unknown): ShellTrace | null {
  if (!data || typeof data !== 'object') {
    return null
  }
  const value = data as Record<string, unknown>
  const command = typeof value.Command === 'string'
    ? value.Command
    : typeof value.command === 'string' ? value.command : ''
  const output = typeof value.Output === 'string'
    ? value.Output
    : typeof value.output === 'string' ? value.output : ''
  const approved = typeof value.Approved === 'boolean'
    ? value.Approved
    : typeof value.approved === 'boolean' ? value.approved : false
  if (command === '') {
    return null
  }
  return { command, approved, ...(shellYolo(value) ? { yolo: true } : {}), output }
}

const shellOutputCap = 32 * 1024

function shellChunk(data: unknown): { command: string, chunk: string } | null {
  if (!data || typeof data !== 'object') {
    return null
  }
  const value = data as Record<string, unknown>
  const command = typeof value.Command === 'string'
    ? value.Command
    : typeof value.command === 'string' ? value.command : ''
  const chunk = typeof value.Chunk === 'string'
    ? value.Chunk
    : typeof value.chunk === 'string' ? value.chunk : ''
  if (command === '' || chunk === '') {
    return null
  }
  return { command, chunk }
}

function appendShellChunk(turn: Turn, command: string, chunk: string) {
  const running = findRunningTrace(turn, command)
  if (!running) {
    return
  }
  const remain = shellOutputCap - running.output.length
  if (remain <= 0) {
    return
  }
  running.output += chunk.length > remain ? chunk.slice(0, remain) : chunk
}

let stopChunk: (() => void) | undefined
let stopReasoningChunk: (() => void) | undefined
let stopError: (() => void) | undefined
let stopShellRequest: (() => void) | undefined
let stopShellChunk: (() => void) | undefined
let stopShellResult: (() => void) | undefined
let stopSkillTrace: (() => void) | undefined

onMounted(() => {
  stopChunk = Events.On('chat:answer-chunk', (event) => {
    const sessionId = eventSessionId(event.data)
    if (sessionId !== '' && sessionId !== activeSessionId.value) {
      return
    }
    if (!acceptingAnswer.value) {
      return
    }
    const chunk = eventChunkText(event.data)
    const current = turns.value[turns.value.length - 1]
    if (current) {
      current.answer += chunk
      maybeScrollToBottom()
    }
  })
  stopReasoningChunk = Events.On('chat:reasoning-chunk', (event) => {
    const sessionId = eventSessionId(event.data)
    if (sessionId !== '' && sessionId !== activeSessionId.value) {
      return
    }
    if (!acceptingAnswer.value) {
      return
    }
    const payload = eventReasoningChunk(event.data)
    const current = turns.value[turns.value.length - 1]
    if (current && payload) {
      const blocks = [...current.reasoningBlocks]
      blocks[payload.step] = (blocks[payload.step] ?? '') + payload.chunk
      current.reasoningBlocks = blocks
      maybeScrollToBottom()
    }
  })
  stopError = Events.On('chat:provider-error', (event) => {
    const sessionId = eventSessionId(event.data)
    if (sessionId !== '' && sessionId !== activeSessionId.value) {
      return
    }
    if (!acceptingAnswer.value) {
      return
    }
    const message = eventErrorText(event.data)
    error.value = message !== '' ? message : 'The answer did not arrive.'
    maybeScrollToBottom()
    if (message === 'The answer was empty') {
      const current = turns.value[turns.value.length - 1]
      if (current && current.answer.trim() === '') {
        current.answer = ''
      }
    }
  })
  stopShellRequest = Events.On('chat:shell-request', (event) => {
    const sessionId = eventSessionId(event.data)
    void refreshSessions().catch(() => {
      // Panel refresh is best-effort while a Session waits on shell.
    })
    if (sessionId !== '' && sessionId !== activeSessionId.value) {
      return
    }
    const current = turns.value[turns.value.length - 1]
    if (current) {
      const command = shellCommand(event.data)
      if (shellYolo(event.data)) {
        // YOLO mode approves the request without a decision, so the trace starts Running here.
        current.pendingCommand = ''
        current.traces.push({ command, approved: true, yolo: true, output: '', running: true })
        maybeScrollToBottom()
      } else {
        current.pendingCommand = command
        maybeScrollToBottom()
      }
    }
  })
  stopShellChunk = Events.On('chat:shell-chunk', (event) => {
    const sessionId = eventSessionId(event.data)
    if (sessionId !== '' && sessionId !== activeSessionId.value) {
      return
    }
    const current = turns.value[turns.value.length - 1]
    const payload = shellChunk(event.data)
    if (current && payload) {
      appendShellChunk(current, payload.command, payload.chunk)
      maybeScrollToBottom()
    }
  })
  stopShellResult = Events.On('chat:shell-result', (event) => {
    const sessionId = eventSessionId(event.data)
    void refreshSessions().catch(() => {
      // Panel refresh is best-effort after a shell decision.
    })
    if (sessionId !== '' && sessionId !== activeSessionId.value) {
      return
    }
    const current = turns.value[turns.value.length - 1]
    const result = shellResult(event.data)
    if (current && result) {
      current.pendingCommand = ''
      const running = findRunningTrace(current, result.command)
      if (running) {
        running.approved = result.approved
        running.output = result.output
        if (result.yolo) {
          running.yolo = true
        }
        running.running = false
      } else {
        current.traces.push(result)
      }
      maybeScrollToBottom()
    }
  })
  stopSkillTrace = Events.On('chat:skill-trace', (event) => {
    const sessionId = eventSessionId(event.data)
    if (sessionId !== '' && sessionId !== activeSessionId.value) {
      return
    }
    if (!acceptingAnswer.value) {
      return
    }
    const skill = eventSkillName(event.data)
    const current = turns.value[turns.value.length - 1]
    if (current && skill !== '') {
      current.traces.push({ kind: 'skill', skill })
      maybeScrollToBottom()
    }
  })
  void sessionApi.yoloMode().then((enabled) => {
    yolo.value = enabled
  }).catch(() => {
    // The checkbox stays unchecked when the backend state cannot be read.
  })
  void loadCurrentSession().catch((err) => {
    if (error.value === '') {
      error.value = err instanceof Error && err.message !== ''
        ? err.message
        : 'Sessions could not be loaded.'
    }
  })
})

onUnmounted(() => {
  stopChunk?.()
  stopReasoningChunk?.()
  stopError?.()
  stopShellRequest?.()
  stopShellChunk?.()
  stopShellResult?.()
  stopSkillTrace?.()
})

function removeQueued(index: number) {
  const sessionId = activeSessionId.value
  const items = [...queueFor(sessionId)]
  items.splice(index, 1)
  setQueue(sessionId, items)
}

async function askQuestions(questions: string[], fromQueue = false) {
  const sessionId = activeSessionId.value
  const text = questions.join('\n')
  turns.value.push({ question: text, answer: '', reasoningBlocks: [], pendingCommand: '', traces: [] })
  maybeScrollToBottom()
  if (!fromQueue) {
    error.value = ''
  }
  setSessionStreaming(sessionId, true)
  acceptingAnswer.value = true
  canceledBySession[sessionId] = false
  const turn = (nextTurnBySession[sessionId] ?? 0) + 1
  nextTurnBySession[sessionId] = turn
  currentTurnBySession[sessionId] = turn
  try {
    if (fromQueue) {
      await Call.ByName('main.ChatService.AskQueuedTurn', questions, turn)
    } else {
      await Call.ByName('main.ChatService.AskTurn', questions[0], turn)
    }
  } catch (err) {
    if (activeSessionId.value === sessionId && error.value === '') {
      error.value = err instanceof Error && err.message !== ''
        ? err.message
        : 'The answer did not arrive.'
    }
  } finally {
    setSessionStreaming(sessionId, false)
    if (activeSessionId.value === sessionId) {
      acceptingAnswer.value = false
      const current = turns.value[turns.value.length - 1]
      if (current) {
        current.pendingCommand = ''
      }
    }
    void refreshSessions().catch(() => {
      // Panel refresh is best-effort after a Turn finishes.
    })
  }
}

async function flushQueued() {
  const sessionId = activeSessionId.value
  while ((queuedBySession.value[sessionId] ?? []).length > 0) {
    if (activeSessionId.value !== sessionId) {
      return
    }
    const items = [...queueFor(sessionId)]
    setQueue(sessionId, [])
    await askQuestions(items, true)
    if (activeSessionId.value !== sessionId) {
      return
    }
    if (releasingBySession[sessionId]) {
      releasingBySession[sessionId] = false
      canceledBySession[sessionId] = false
      continue
    }
    if (canceledBySession[sessionId]) {
      return
    }
  }
}

async function afterTurn(sessionId: string) {
  if (activeSessionId.value !== sessionId) {
    return
  }
  if (releasingBySession[sessionId] || !canceledBySession[sessionId]) {
    releasingBySession[sessionId] = false
    canceledBySession[sessionId] = false
    await flushQueued()
  }
}

async function sendQuestion() {
  const text = question.value.trim()
  if (text === '') {
    return
  }
  const sessionId = activeSessionId.value
  question.value = ''
  await askQuestions([text])
  await afterTurn(sessionId)
}

async function toggleYolo(event: Event) {
  const target = event.target
  if (!(target instanceof HTMLInputElement)) {
    return
  }
  const enabled = target.checked
  yolo.value = enabled
  if (enabled) {
    const current = turns.value[turns.value.length - 1]
    if (current && current.pendingCommand !== '') {
      // Enabling YOLO mode approves the waiting request, so show it Running now.
      const command = current.pendingCommand
      current.pendingCommand = ''
      current.traces.push({ command, approved: true, yolo: true, output: '', running: true })
      maybeScrollToBottom()
    }
  }
  try {
    await sessionApi.setYoloMode(enabled)
  } catch {
    yolo.value = !enabled
  }
}

async function approveCommand() {
  const current = turns.value[turns.value.length - 1]
  if (!current || current.pendingCommand === '') {
    return
  }
  // Leave "awaiting decision" immediately: show the Tool-trace collapsible as Running
  // while the host runs (shell-result arrives only after it finishes).
  const command = current.pendingCommand
  current.pendingCommand = ''
  current.traces.push({ command, approved: true, output: '', running: true })
  maybeScrollToBottom()
  void refreshSessions().catch(() => {
    // Panel refresh is best-effort after Approve.
  })
  try {
    await Call.ByName('main.ChatService.Approve')
  } catch {
    // Approval is silent if the pending command is already gone.
    const running = findRunningTrace(current, command)
    if (running) {
      current.traces = current.traces.filter((trace) => trace !== running)
      current.pendingCommand = command
    }
  }
}

async function rejectCommand() {
  const current = turns.value[turns.value.length - 1]
  if (current) {
    current.pendingCommand = ''
  }
  void refreshSessions().catch(() => {
    // Panel refresh is best-effort after Reject.
  })
  try {
    await Call.ByName('main.ChatService.Reject')
  } catch {
    // Rejection is silent if the pending command is already gone.
  }
}

async function cancelAnswer() {
  const sessionId = activeSessionId.value
  if (!(streamingBySession.value[sessionId] ?? false)) {
    return
  }
  const turn = currentTurnBySession[sessionId] ?? 0
  try {
    const canceled = await Call.ByName('main.ChatService.CancelTurn', turn)
    if (canceled) {
      acceptingAnswer.value = false
      canceledBySession[sessionId] = true
      const current = turns.value[turns.value.length - 1]
      if (current) {
        current.pendingCommand = ''
        for (const trace of current.traces) {
          if (!isSkillTrace(trace) && trace.running) {
            trace.running = false
          }
        }
      }
    }
  } catch {
    // Cancel is silent: a finished or already-stopped turn stays usable.
  }
}

function scrollChatToBottom() {
  const container = chatContainer.value
  if (container) {
    container.scrollTop = container.scrollHeight
  }
}

function maybeScrollToBottom() {
  const container = chatContainer.value
  if (!container) {
    return
  }
  // Read layout before the queued DOM update grows the transcript, so the
  // check reflects where the reader was, not where the new content pushed them.
  // The small tolerance absorbs sub-pixel rounding at the bottom edge.
  if (container.scrollHeight - container.scrollTop - container.clientHeight > 4) {
    return
  }
  void nextTick(scrollChatToBottom)
}

function submitForm() {
  const sessionId = activeSessionId.value
  const text = question.value.trim()
  if (streaming.value) {
    if (text !== '') {
      setQueue(sessionId, [...queueFor(sessionId), text])
      question.value = ''
      return
    }
    if (queued.value.length === 0) {
      return
    }
    releasingBySession[sessionId] = true
    void cancelAnswer()
    return
  }
  if (text !== '') {
    void sendQuestion()
    return
  }
  if (queued.value.length === 0) {
    return
  }
  canceledBySession[sessionId] = false
  void flushQueued()
}

function acceptSkill(skill: SkillInfo) {
  syncCursorFromElement(questionInput.value?.$el as EventTarget | null | undefined)
  const token = skillToken.value
  if (!token) {
    return
  }
  const value = question.value
  const before = value.slice(0, token.start)
  let after = value.slice(token.end)
  const insertion = after === '' || /^\s/.test(after)
    ? `/${skill.name} `
    : `/${skill.name}`
  if (after.startsWith(' ')) {
    after = after.slice(1)
  }
  question.value = `${before}${insertion}${after}`
  const cursor = before.length + insertion.length
  cursorPosition.value = cursor
  skillPickerDismissed.value = true
  focusedSkillIndex.value = 0
  void nextTick(() => {
    const target = questionInput.value?.$el
    if (target instanceof HTMLTextAreaElement) {
      target.focus()
      target.selectionStart = cursor
      target.selectionEnd = cursor
    }
  })
}

function moveSkillFocus(delta: number) {
  const total = matchingSkills.value.length
  if (total === 0) {
    return
  }
  focusedSkillIndex.value = (focusedSkillIndex.value + delta + total) % total
}

function onComposerKeydown(event: KeyboardEvent) {
  if (event.isComposing) {
    return
  }
  syncCursorFromElement(event.target)
  const token = skillToken.value
  if (token !== null) {
    if (skillPickerOpen.value && event.key === 'ArrowDown') {
      event.preventDefault()
      moveSkillFocus(1)
      return
    }
    if (skillPickerOpen.value && event.key === 'ArrowUp') {
      event.preventDefault()
      moveSkillFocus(-1)
      return
    }
    if (skillPickerOpen.value && event.key === 'Escape') {
      event.preventDefault()
      skillPickerDismissed.value = true
      return
    }
    if (event.key === 'Tab') {
      event.preventDefault()
      if (skillPickerOpen.value) {
        const skill = focusedSkill.value
        if (skill) {
          acceptSkill(skill)
        }
      }
      return
    }
    if (
      skillPickerOpen.value
      && event.key === 'Enter'
      && !event.ctrlKey
      && !event.metaKey
      && !event.shiftKey
    ) {
      const exact = skills.value.some((skill) => skill.name === token.query)
      if (!exact) {
        const skill = focusedSkill.value
        if (skill) {
          event.preventDefault()
          acceptSkill(skill)
          return
        }
      }
    }
  }
  if (event.key !== 'Enter') {
    return
  }
  if (event.ctrlKey || event.metaKey) {
    event.preventDefault()
    const target = event.target
    if (!(target instanceof HTMLTextAreaElement)) {
      return
    }
    const start = target.selectionStart
    const end = target.selectionEnd
    const value = question.value
    question.value = `${value.slice(0, start)}\n${value.slice(end)}`
    void nextTick(() => {
      const cursor = start + 1
      target.selectionStart = cursor
      target.selectionEnd = cursor
    })
    return
  }
  if (event.shiftKey) {
    // Browser default inserts a newline; do not submit.
    return
  }
  event.preventDefault()
  submitForm()
}
</script>

<template>
  <div class="flex h-screen bg-background text-foreground">
    <SessionPanel
      :sessions="sessions"
      :active-id="activeSessionId"
      :disabled="false"
      :workspace="workspace"
      @create="createSession"
      @switch="switchSession"
      @rename="renameSession"
      @delete="deleteSession"
      @workspace="changeWorkspace"
    />
    <div class="flex min-w-0 flex-1 flex-col">
    <div
      ref="chatContainer"
      class="flex-1 overflow-y-auto px-4 py-6"
      data-chat-transcript
      aria-label="Chat"
    >
      <div
        v-for="(turn, index) in turns"
        :key="index"
        class="mb-6 space-y-2"
      >
        <p
          class="whitespace-pre-wrap font-medium"
          data-chat-question
        >
          {{ turn.question }}
        </p>
        <template
          v-for="(reasoning, reasoningIndex) in turn.reasoningBlocks"
          :key="reasoningIndex"
        >
          <details
            v-if="reasoning !== ''"
            class="rounded-md border border-border px-3 py-2"
            data-chat-reasoning
          >
            <summary class="cursor-pointer text-sm">
              Reasoning
            </summary>
            <pre class="mt-2 overflow-x-auto whitespace-pre-wrap text-sm">{{ reasoning }}</pre>
          </details>
        </template>
        <template
          v-for="(trace, traceIndex) in turn.traces"
          :key="traceIndex"
        >
          <div
            v-if="isSkillTrace(trace)"
            class="space-y-2"
            data-chat-skill-trace
          >
            <p class="whitespace-pre-wrap font-mono text-sm">
              {{ trace.skill }}
            </p>
          </div>
          <div
            v-else
            class="space-y-2"
            data-chat-shell-trace
          >
            <p class="whitespace-pre-wrap font-mono text-sm">
              {{ trace.command }}
            </p>
            <p
              v-if="trace.yolo"
              class="text-xs uppercase tracking-wide text-muted-foreground"
              data-chat-yolo-trace
            >
              YOLO
            </p>
            <p
              v-if="!trace.approved"
              class="text-sm text-muted-foreground"
            >
              Rejected
            </p>
            <details
              v-else
              class="rounded-md border border-border px-3 py-2"
              data-chat-shell-output
              :aria-busy="trace.running ? 'true' : undefined"
            >
              <summary class="cursor-pointer text-sm">
                {{ trace.running ? 'Running' : 'Command output' }}
              </summary>
              <pre class="mt-2 overflow-x-auto whitespace-pre-wrap text-sm">{{ trace.output }}</pre>
            </details>
          </div>
        </template>
        <div
          v-if="turn.pendingCommand"
          class="space-y-2 rounded-md border border-border px-3 py-2"
          data-chat-shell-request
        >
          <p class="whitespace-pre-wrap font-mono text-sm">
            {{ turn.pendingCommand }}
          </p>
          <div class="flex gap-2">
            <Button
              type="button"
              data-chat-approve
              @click="approveCommand"
            >
              Approve
            </Button>
            <Button
              type="button"
              variant="outline"
              data-chat-reject
              @click="rejectCommand"
            >
              Reject
            </Button>
          </div>
        </div>
        <div
          v-if="waitingForAnswer(turn, index)"
          data-chat-waiting
          role="status"
          aria-busy="true"
          aria-label="Waiting for the answer"
        >
          <span class="sr-only">Waiting for the answer</span>
          <div
            class="space-y-2 animate-pulse motion-reduce:animate-none"
            aria-hidden="true"
          >
            <div class="h-4 w-full rounded-md bg-muted-foreground/25" />
            <div class="h-4 w-full rounded-md bg-muted-foreground/25" />
            <div class="h-4 w-2/3 rounded-md bg-muted-foreground/25" />
          </div>
        </div>
        <p
          v-else-if="turn.answer !== ''"
          class="whitespace-pre-wrap text-muted-foreground"
          data-chat-answer
        >
          {{ turn.answer }}
        </p>
      </div>
      <p
        v-if="error"
        class="whitespace-pre-wrap text-destructive"
        data-chat-error
        role="alert"
      >
        {{ error }}
      </p>
    </div>
    <form
      class="border-t border-border p-4"
      @submit.prevent="submitForm"
    >
      <ul
        v-if="queued.length"
        class="mb-3 space-y-2"
        data-chat-queue
        aria-label="Queued questions"
      >
        <li
          v-for="(item, index) in queued"
          :key="index"
          class="flex items-start gap-2 rounded-md border border-border px-3 py-2"
        >
          <p class="min-w-0 flex-1 whitespace-pre-wrap text-sm">
            {{ item }}
          </p>
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            :aria-label="`Remove queued question: ${item}`"
            data-chat-queue-remove
            @click="removeQueued(index)"
          >
            ×
          </Button>
        </li>
      </ul>
      <label class="sr-only" for="question">Question</label>
      <div class="flex items-end gap-2">
        <div class="relative flex-1">
          <ul
            v-if="skillPickerOpen"
            id="skill-picker"
            ref="skillPickerList"
            class="absolute bottom-full left-0 mb-2 max-h-64 w-full overflow-y-auto rounded-md border border-border bg-background p-1 shadow-md"
            role="listbox"
            aria-label="Skills"
            data-skill-picker
          >
            <li
              v-for="(skill, index) in matchingSkills"
              :key="skill.name"
              role="option"
              :aria-selected="index === focusedSkillIndex"
              :data-skill-option="skill.name"
              class="cursor-pointer scroll-my-1 rounded-sm px-2 py-1.5"
              :class="index === focusedSkillIndex ? 'bg-muted' : ''"
              @mousedown.prevent
              @click="acceptSkill(skill)"
            >
              <p class="truncate text-sm font-medium">{{ skill.name }}</p>
              <p
                class="truncate text-xs text-muted-foreground"
                :title="skill.description"
              >{{ skill.description }}</p>
            </li>
          </ul>
          <Textarea
            id="question"
            ref="questionInput"
            v-model="question"
            class="min-h-16 w-full resize-none"
            placeholder="Ask a question"
            autocomplete="off"
            :aria-controls="skillPickerOpen ? 'skill-picker' : undefined"
            :aria-expanded="skillPickerOpen ? 'true' : 'false'"
            aria-autocomplete="list"
            @input="syncCursorPosition"
            @click="syncCursorPosition"
            @keyup="syncCursorPosition"
            @select="syncCursorPosition"
            @keydown="onComposerKeydown"
          />
        </div>
        <label
          class="flex cursor-pointer items-center gap-1.5 pb-2 text-sm"
          :class="yolo ? 'font-medium text-destructive' : 'text-muted-foreground'"
        >
          <input
            type="checkbox"
            class="size-4 cursor-pointer accent-destructive"
            data-chat-yolo
            :checked="yolo"
            @change="toggleYolo"
          >
          yolo
        </label>
        <Button
          v-if="streaming"
          type="button"
          variant="outline"
          data-chat-cancel
          @click="cancelAnswer"
        >
          Cancel
        </Button>
        <Button type="submit" :disabled="!canSend">
          Send
        </Button>
      </div>
    </form>
    </div>
  </div>
</template>
