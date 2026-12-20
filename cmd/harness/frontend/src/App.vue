<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'

const question = ref('')
const canSend = computed(() => question.value.trim() !== '')

function sendQuestion() {
  if (!canSend.value) {
    return
  }
}
</script>

<template>
  <div class="flex h-screen flex-col bg-background text-foreground">
    <div
      class="flex-1 overflow-y-auto px-4 py-6"
      data-chat-transcript
      aria-label="Chat"
    />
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
        />
        <Button type="submit" :disabled="!canSend">
          Send
        </Button>
      </div>
    </form>
  </div>
</template>
