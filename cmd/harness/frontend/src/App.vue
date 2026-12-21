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
const streaming = ref(false)
const error = ref('')
const canSend = computed(() => question.value.trim() !== '' && !streaming.value)

function waitingForAnswer(turn: Turn, index: number) {
  return streaming.value && index === turns.value.length - 1 && turn.answer === ''
}

let stopChunk: (() => void) | undefined
let stopError: (() => void) | undefined

onMounted(() => {
  stopChunk = Events.On('chat:answer-chunk', (event) => {
    const chunk = typeof event.data === 'string' ? event.data : ''
    const current = turns.value[turns.value.length - 1]
    if (current) {
      current.answer += chunk
    }
  })
  stopError = Events.On('chat:provider-error', (event) => {
    error.value = typeof event.data === 'string' && event.data !== ''
      ? event.data
      : 'The answer did not arrive.'
  })
})

onUnmounted(() => {
  stopChunk?.()
  stopError?.()
})

async function sendQuestion() {
  if (!canSend.value) {
    return
  }
  const text = question.value.trim()
  turns.value.push({ question: text, answer: '' })
  question.value = ''
  error.value = ''
  streaming.value = true
  try {
    await Call.ByName('main.ChatService.Ask', text)
  } catch (err) {
    if (error.value === '') {
      error.value = err instanceof Error && err.message !== ''
        ? err.message
        : 'The answer did not arrive.'
    }
  } finally {
    streaming.value = false
  }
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
      @submit.prevent="sendQuestion"
    >
      <label class="sr-only" for="question">Question</label>
      <div class="flex items-end gap-2">
        <Textarea
          id="question"
          v-model="question"
          class="min-h-16 flex-1 resize-none"
          placeholder="Ask a question"
          autocomplete="off"
          :disabled="streaming"
        />
        <Button type="submit" :disabled="!canSend">
          Send
        </Button>
      </div>
    </form>
  </div>
</template>
