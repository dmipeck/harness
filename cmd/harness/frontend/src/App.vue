<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Call, Events } from '@wailsio/runtime'
import SessionPanel from '@/components/SessionPanel.vue'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { createSessionApi } from '@/lib/sessionApi'
import {
  turnsFromSessionViews,
  type SessionInfo,
  type SessionTraceView,
} from '@/lib/sessions'

type ShellTrace = SessionTraceView

type Turn = {
  question: string
  answer: string
  pendingCommand: string
  traces: ShellTrace[]
}

const sessionApi = createSessionApi((methodName, ...args) => Call.ByName(methodName, ...args))

const question = ref('')
const turns = ref<Turn[]>([])
const queued = ref<string[]>([])
const streaming = ref(false)
const error = ref('')
const acceptingAnswer = ref(false)
const sessions = ref<SessionInfo[]>([])
const activeSessionId = ref('')
const workspace = ref('')
const canSend = computed(() => question.value.trim() !== '' || queued.value.length > 0)
const sessionBusy = computed(() => streaming.value)
let nextTurn = 0
let currentTurn = 0
let canceledThisTurn = false
let releasingQueue = false

async function refreshSessions() {
  sessions.value = await sessionApi.listSessions()
}

async function loadCurrentSession() {
  workspace.value = await sessionApi.currentWorkspace()
  const { info, turns: views } = await sessionApi.currentSession()
  activeSessionId.value = info.id
  turns.value = turnsFromSessionViews(views)
  await refreshSessions()
}

async function changeWorkspace(path: string) {
  if (sessionBusy.value) {
    return
  }
  error.value = ''
  queued.value = []
  try {
    const { info, turns: views } = await sessionApi.setWorkspace(path)
    workspace.value = await sessionApi.currentWorkspace()
    activeSessionId.value = info.id
    turns.value = turnsFromSessionViews(views)
    await refreshSessions()
  } catch (err) {
    error.value = err instanceof Error && err.message !== ''
      ? err.message
      : 'The Workspace could not be opened.'
  }
}

async function createSession() {
  if (sessionBusy.value) {
    return
  }
  error.value = ''
  queued.value = []
  try {
    const created = await sessionApi.createSession()
    activeSessionId.value = created.id
    turns.value = []
    await refreshSessions()
  } catch (err) {
    error.value = err instanceof Error && err.message !== ''
      ? err.message
      : 'The Session could not be created.'
  }
}

async function switchSession(id: string) {
  if (sessionBusy.value || id === activeSessionId.value) {
    return
  }
  error.value = ''
  queued.value = []
  try {
    const views = await sessionApi.switchSession(id)
    activeSessionId.value = id
    turns.value = turnsFromSessionViews(views)
    await refreshSessions()
  } catch (err) {
    error.value = err instanceof Error && err.message !== ''
      ? err.message
      : 'The Session could not be opened.'
  }
}

async function renameSession(id: string, title: string) {
  if (sessionBusy.value) {
    return
  }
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
  if (sessionBusy.value) {
    return
  }
  error.value = ''
  queued.value = []
  try {
    await sessionApi.deleteSession(id)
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
  return streaming.value && index === turns.value.length - 1 && turn.answer === '' && turn.pendingCommand === ''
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
  return { command, approved, output }
}

let stopChunk: (() => void) | undefined
let stopError: (() => void) | undefined
let stopShellRequest: (() => void) | undefined
let stopShellResult: (() => void) | undefined

onMounted(() => {
  stopChunk = Events.On('chat:answer-chunk', (event) => {
    if (!acceptingAnswer.value) {
      return
    }
    const chunk = typeof event.data === 'string' ? event.data : ''
    const current = turns.value[turns.value.length - 1]
    if (current) {
      current.answer += chunk
    }
  })
  stopError = Events.On('chat:provider-error', (event) => {
    const message = typeof event.data === 'string' && event.data !== ''
      ? event.data
      : 'The answer did not arrive.'
    error.value = message
    if (message === 'The answer was empty') {
      const current = turns.value[turns.value.length - 1]
      if (current && current.answer.trim() === '') {
        current.answer = ''
      }
    }
  })
  stopShellRequest = Events.On('chat:shell-request', (event) => {
    const current = turns.value[turns.value.length - 1]
    if (current) {
      current.pendingCommand = shellCommand(event.data)
    }
  })
  stopShellResult = Events.On('chat:shell-result', (event) => {
    const current = turns.value[turns.value.length - 1]
    const result = shellResult(event.data)
    if (current && result) {
      current.pendingCommand = ''
      current.traces.push(result)
    }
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
  stopError?.()
  stopShellRequest?.()
  stopShellResult?.()
})

function removeQueued(index: number) {
  queued.value.splice(index, 1)
}

async function askQuestions(questions: string[], fromQueue = false) {
  const text = questions.join('\n')
  turns.value.push({ question: text, answer: '', pendingCommand: '', traces: [] })
  if (!fromQueue) {
    error.value = ''
  }
  streaming.value = true
  acceptingAnswer.value = true
  canceledThisTurn = false
  const turn = ++nextTurn
  currentTurn = turn
  try {
    if (fromQueue) {
      await Call.ByName('main.ChatService.AskQueuedTurn', questions, turn)
    } else {
      await Call.ByName('main.ChatService.AskTurn', questions[0], turn)
    }
  } catch (err) {
    if (error.value === '') {
      error.value = err instanceof Error && err.message !== ''
        ? err.message
        : 'The answer did not arrive.'
    }
  } finally {
    acceptingAnswer.value = false
    streaming.value = false
    const current = turns.value[turns.value.length - 1]
    if (current) {
      current.pendingCommand = ''
    }
    void refreshSessions().catch(() => {
      // Panel refresh is best-effort after a Turn finishes.
    })
  }
}

async function flushQueued() {
  while (queued.value.length > 0) {
    const items = queued.value.splice(0, queued.value.length)
    await askQuestions(items, true)
    if (releasingQueue) {
      releasingQueue = false
      canceledThisTurn = false
      continue
    }
    if (canceledThisTurn) {
      return
    }
  }
}

async function afterTurn() {
  if (releasingQueue || !canceledThisTurn) {
    releasingQueue = false
    canceledThisTurn = false
    await flushQueued()
  }
}

async function sendQuestion() {
  const text = question.value.trim()
  if (text === '') {
    return
  }
  question.value = ''
  await askQuestions([text])
  await afterTurn()
}

async function approveCommand() {
  try {
    await Call.ByName('main.ChatService.Approve')
  } catch {
    // Approval is silent if the pending command is already gone.
  }
}

async function rejectCommand() {
  try {
    await Call.ByName('main.ChatService.Reject')
  } catch {
    // Rejection is silent if the pending command is already gone.
  }
}

async function cancelAnswer() {
  if (!streaming.value) {
    return
  }
  try {
    const canceled = await Call.ByName('main.ChatService.CancelTurn', currentTurn)
    if (canceled) {
      acceptingAnswer.value = false
      canceledThisTurn = true
      const current = turns.value[turns.value.length - 1]
      if (current) {
        current.pendingCommand = ''
      }
    }
  } catch {
    // Cancel is silent: a finished or already-stopped turn stays usable.
  }
}

function submitForm() {
  const text = question.value.trim()
  if (streaming.value) {
    if (text !== '') {
      queued.value.push(text)
      question.value = ''
      return
    }
    if (queued.value.length === 0) {
      return
    }
    releasingQueue = true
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
  canceledThisTurn = false
  void flushQueued()
}
</script>

<template>
  <div class="flex h-screen bg-background text-foreground">
    <SessionPanel
      :sessions="sessions"
      :active-id="activeSessionId"
      :disabled="sessionBusy"
      :workspace="workspace"
      @create="createSession"
      @switch="switchSession"
      @rename="renameSession"
      @delete="deleteSession"
      @workspace="changeWorkspace"
    />
    <div class="flex min-w-0 flex-1 flex-col">
    <div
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
        <div
          v-for="(trace, traceIndex) in turn.traces"
          :key="traceIndex"
          class="space-y-2"
          data-chat-shell-trace
        >
          <p class="whitespace-pre-wrap font-mono text-sm">
            {{ trace.command }}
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
          >
            <summary class="cursor-pointer text-sm">
              Command output
            </summary>
            <pre class="mt-2 overflow-x-auto whitespace-pre-wrap text-sm">{{ trace.output }}</pre>
          </details>
        </div>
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
        <Textarea
          id="question"
          v-model="question"
          class="min-h-16 flex-1 resize-none"
          placeholder="Ask a question"
          autocomplete="off"
        />
        <Button
          v-if="streaming"
          type="button"
          variant="outline"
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
