<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Call, Events } from '@wailsio/runtime'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'

type Turn = {
  question: string
  answer: string
}

const question = ref('')
const turns = ref<Turn[]>([])
const queued = ref<string[]>([])
const streaming = ref(false)
const error = ref('')
const acceptingAnswer = ref(false)
const canSend = computed(() => question.value.trim() !== '' || queued.value.length > 0)
let nextTurn = 0
let currentTurn = 0
let canceledThisTurn = false
let releasingQueue = false

function waitingForAnswer(turn: Turn, index: number) {
  return streaming.value && index === turns.value.length - 1 && turn.answer === ''
}

let stopChunk: (() => void) | undefined
let stopError: (() => void) | undefined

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
})

onUnmounted(() => {
  stopChunk?.()
  stopError?.()
})

function removeQueued(index: number) {
  queued.value.splice(index, 1)
}

async function askQuestions(questions: string[], fromQueue = false) {
  const text = questions.join('\n')
  turns.value.push({ question: text, answer: '' })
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

async function cancelAnswer() {
  if (!streaming.value) {
    return
  }
  try {
    const canceled = await Call.ByName('main.ChatService.CancelTurn', currentTurn)
    if (canceled) {
      acceptingAnswer.value = false
      canceledThisTurn = true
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
  <div class="flex h-screen flex-col bg-background text-foreground">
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
          v-else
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
</template>
