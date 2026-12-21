<script setup lang="ts">
import { Button } from '@/components/ui/button'
import { sessionLabel, type SessionInfo } from '@/lib/sessions'

defineProps<{
  sessions: SessionInfo[]
  activeId: string
  disabled: boolean
}>()

const emit = defineEmits<{
  create: []
  switch: [id: string]
}>()
</script>

<template>
  <aside
    class="flex h-full w-56 shrink-0 flex-col border-r border-border bg-sidebar text-sidebar-foreground"
    data-session-panel
    aria-label="Sessions"
  >
    <div class="flex items-center justify-between gap-2 border-b border-sidebar-border px-3 py-3">
      <h1 class="text-sm font-medium">Sessions</h1>
      <Button
        type="button"
        size="sm"
        variant="outline"
        data-session-create
        :disabled="disabled"
        @click="emit('create')"
      >
        New
      </Button>
    </div>
    <div class="flex-1 overflow-y-auto px-2 py-3">
      <p
        class="px-2 pb-2 text-xs font-medium uppercase tracking-wide text-muted-foreground"
        data-session-store="local"
      >
        Local
      </p>
      <ul class="space-y-1" data-session-list>
        <li v-for="session in sessions" :key="session.id">
          <button
            type="button"
            class="w-full rounded-md px-2 py-1.5 text-left text-sm hover:bg-sidebar-accent hover:text-sidebar-accent-foreground disabled:opacity-50"
            :class="session.id === activeId
              ? 'bg-sidebar-accent text-sidebar-accent-foreground'
              : ''"
            :data-session-item="session.id"
            :data-session-active="session.id === activeId ? 'true' : 'false'"
            :data-session-busy="session.busy ? 'true' : 'false'"
            :data-session-pending-command="session.pendingCommand ? 'true' : 'false'"
            :disabled="disabled || session.id === activeId"
            @click="emit('switch', session.id)"
          >
            <span class="flex items-start gap-2">
              <span class="min-w-0 flex-1 line-clamp-2 break-words">{{ sessionLabel(session) }}</span>
              <span
                v-if="session.busy && !session.pendingCommand"
                class="mt-0.5 inline-block size-2 shrink-0 rounded-full bg-amber-500"
                data-session-busy-indicator
                title="Turn in flight"
                aria-label="Busy"
              />
              <span
                v-if="session.pendingCommand"
                class="mt-0.5 inline-block size-2 shrink-0 rounded-full bg-sky-500"
                data-session-pending-indicator
                title="Pending command"
                aria-label="Pending command"
              />
            </span>
          </button>
        </li>
      </ul>
    </div>
  </aside>
</template>
