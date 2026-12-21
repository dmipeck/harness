<script setup lang="ts">
import { ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { sessionLabel, type SessionInfo } from '@/lib/sessions'

const props = defineProps<{
  sessions: SessionInfo[]
  activeId: string
  disabled: boolean
  workspace: string
}>()

const emit = defineEmits<{
  create: []
  switch: [id: string]
  workspace: [path: string]
}>()

const workspaceDraft = ref(props.workspace)
watch(
  () => props.workspace,
  (value) => {
    workspaceDraft.value = value
  },
)

function applyWorkspace() {
  const path = workspaceDraft.value.trim()
  if (path === '' || path === props.workspace) {
    return
  }
  emit('workspace', path)
}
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
            :disabled="disabled || session.id === activeId"
            @click="emit('switch', session.id)"
          >
            <span class="line-clamp-2 break-words">{{ sessionLabel(session) }}</span>
          </button>
        </li>
      </ul>
    </div>
    <form
      class="space-y-2 border-t border-sidebar-border px-3 py-3"
      data-workspace-picker
      @submit.prevent="applyWorkspace"
    >
      <label class="block text-xs font-medium text-muted-foreground" for="workspace-path">
        Workspace
      </label>
      <input
        id="workspace-path"
        v-model="workspaceDraft"
        type="text"
        class="w-full rounded-md border border-input bg-background px-2 py-1.5 text-xs"
        data-workspace-path
        :disabled="disabled"
        autocomplete="off"
      >
      <Button
        type="submit"
        size="sm"
        variant="outline"
        class="w-full"
        data-workspace-apply
        :disabled="disabled || workspaceDraft.trim() === '' || workspaceDraft.trim() === workspace"
      >
        Open Workspace
      </Button>
    </form>
  </aside>
</template>
