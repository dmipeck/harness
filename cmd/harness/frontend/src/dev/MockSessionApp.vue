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
  seed?: {
    id: string
    title: string
    turns: {
      question: string
      answer: string
      traces: SessionTraceView[]
    }[]
  }[]
}>()

const store = createMockSessionStore(props.seed)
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
  activeSessionId.value = id
  turns.value = turnsFromSessionViews(views)
  refresh()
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
    </div>
  </div>
</template>
