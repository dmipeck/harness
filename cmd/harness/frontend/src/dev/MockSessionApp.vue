<script setup lang="ts">
import { onMounted, ref } from 'vue'
import SessionPanel from '@/components/SessionPanel.vue'
import {
  turnsFromSessionViews,
  type SessionInfo,
  type SessionTraceView,
} from '@/lib/sessions'
import { createMockSessionStore } from './mockSessionStore'

type Turn = {
  question: string
  answer: string
  pendingCommand: string
  traces: SessionTraceView[]
}

const props = defineProps<{
  yolo?: boolean
  seed?: {
    id: string
    title: string
    busy?: boolean
    pendingCommand?: string
    turns: {
      question: string
      answer: string
      traces: SessionTraceView[]
    }[]
  }[]
}>()

const store = createMockSessionStore(props.seed)
const yolo = ref(props.yolo ?? false)
const sessions = ref<SessionInfo[]>([])
const activeSessionId = ref('')
const workspace = ref(store.currentWorkspace())
const turns = ref<Turn[]>([])

function refresh() {
  sessions.value = store.listSessions()
}

function loadCurrent() {
  workspace.value = store.currentWorkspace()
  const { info, turns: views } = store.currentSession()
  activeSessionId.value = info.id
  turns.value = turnsFromSessionViews(views)
  if (info.pendingCommand) {
    const current = turns.value[turns.value.length - 1]
    if (current) {
      current.pendingCommand = info.pendingCommand
    }
  }
  refresh()
}

function createSession() {
  const created = store.createSession()
  activeSessionId.value = created.id
  turns.value = []
  refresh()
}

function switchSession(id: string) {
  if (id === activeSessionId.value) {
    return
  }
  const views = store.switchSession(id)
  const listed = store.listSessions()
  sessions.value = listed
  const info = listed.find((session) => session.id === id) ?? { id, title: '' }
  activeSessionId.value = id
  turns.value = turnsFromSessionViews(views)
  if (info.pendingCommand) {
    const current = turns.value[turns.value.length - 1]
    if (current) {
      current.pendingCommand = info.pendingCommand
    }
  }
}

function renameSession(id: string, title: string) {
  store.renameSession(id, title)
  refresh()
}

function deleteSession(id: string) {
  store.deleteSession(id)
  loadCurrent()
}

function changeWorkspace(path: string) {
  const { info, turns: views } = store.setWorkspace(path)
  workspace.value = path
  activeSessionId.value = info.id
  turns.value = turnsFromSessionViews(views)
  refresh()
}

onMounted(() => {
  loadCurrent()
})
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
        class="flex-1 overflow-y-auto px-4 py-6"
        data-chat-transcript
        aria-label="Chat"
      >
        <div
          v-for="(turn, index) in turns"
          :key="index"
          class="mb-6 space-y-2"
        >
          <p class="whitespace-pre-wrap font-medium" data-chat-question>
            {{ turn.question }}
          </p>
          <template
            v-for="(trace, traceIndex) in turn.traces"
            :key="traceIndex"
          >
            <div
              v-if="'skill' in trace && trace.kind === 'skill'"
              class="space-y-2"
            >
              <p class="whitespace-pre-wrap font-mono text-sm">
                {{ trace.skill }}
              </p>
            </div>
            <div
              v-else
              class="space-y-2"
              data-mock-shell-trace
            >
              <p class="whitespace-pre-wrap font-mono text-sm">
                {{ 'command' in trace ? trace.command : '' }}
              </p>
              <p
                v-if="'yolo' in trace && trace.yolo"
                class="text-xs uppercase tracking-wide text-muted-foreground"
                data-mock-yolo-trace
              >
                YOLO
              </p>
              <p
                v-if="'approved' in trace && !trace.approved"
                class="text-sm text-muted-foreground"
              >
                Rejected
              </p>
              <details
                v-else
                class="rounded-md border border-border px-3 py-2"
              >
                <summary class="cursor-pointer text-sm">Command output</summary>
                <pre class="mt-2 overflow-x-auto whitespace-pre-wrap text-sm">{{ 'output' in trace ? trace.output : '' }}</pre>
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
            <p class="text-sm text-muted-foreground">Waiting for Approve or Reject</p>
          </div>
          <p
            v-if="turn.answer !== ''"
            class="whitespace-pre-wrap text-muted-foreground"
            data-chat-answer
          >
            {{ turn.answer }}
          </p>
        </div>
        <p
          v-if="turns.length === 0"
          class="text-sm text-muted-foreground"
          data-session-empty
        >
          Empty Session
        </p>
      </div>
      <form
        class="border-t border-border p-4"
        @submit.prevent
      >
        <label
          class="ml-auto flex w-fit cursor-pointer items-center gap-1.5 text-sm"
          :class="yolo ? 'font-medium text-destructive' : 'text-muted-foreground'"
        >
          <input
            v-model="yolo"
            type="checkbox"
            class="size-4 cursor-pointer accent-destructive"
            data-mock-yolo
          >
          yolo
        </label>
      </form>
    </div>
  </div>
</template>
