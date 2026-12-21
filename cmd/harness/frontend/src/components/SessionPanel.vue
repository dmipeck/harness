<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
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
  rename: [id: string, title: string]
  delete: [id: string]
  workspace: [path: string]
}>()

const renamingId = ref('')
const renameDraft = ref('')
const workspaceDraft = ref(props.workspace)
watch(
  () => props.workspace,
  (value) => {
    workspaceDraft.value = value
  },
)

async function startRename(session: SessionInfo) {
  renamingId.value = session.id
  renameDraft.value = session.title
  await nextTick()
  const input = document.querySelector<HTMLInputElement>(
    `[data-session-rename-input="${session.id}"]`,
  )
  input?.focus()
  input?.select()
}

function cancelRename() {
  renamingId.value = ''
  renameDraft.value = ''
}

function commitRename(id: string) {
  if (renamingId.value !== id) {
    return
  }
  const title = renameDraft.value.trim()
  cancelRename()
  emit('rename', id, title)
}

function onRenameKeydown(event: KeyboardEvent, id: string) {
  if (event.key === 'Enter') {
    event.preventDefault()
    commitRename(id)
  }
  if (event.key === 'Escape') {
    event.preventDefault()
    cancelRename()
  }
}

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
    class="flex h-full w-64 shrink-0 flex-col border-r border-border bg-sidebar text-sidebar-foreground"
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
        <li
          v-for="session in sessions"
          :key="session.id"
          class="group rounded-md"
          :class="session.id === activeId
            ? 'bg-sidebar-accent text-sidebar-accent-foreground'
            : ''"
          :data-session-item="session.id"
          :data-session-active="session.id === activeId ? 'true' : 'false'"
          :data-session-busy="session.busy ? 'true' : 'false'"
          :data-session-pending-command="session.pendingCommand ? 'true' : 'false'"
        >
          <div
            v-if="renamingId === session.id"
            class="flex items-center gap-1 px-1 py-1"
          >
            <input
              class="min-w-0 flex-1 rounded-md border border-border bg-background px-2 py-1 text-sm text-foreground"
              :data-session-rename-input="session.id"
              :value="renameDraft"
              :disabled="disabled"
              aria-label="Rename Session"
              @input="renameDraft = ($event.target as HTMLInputElement).value"
              @keydown="onRenameKeydown($event, session.id)"
              @blur="commitRename(session.id)"
            >
          </div>
          <div
            v-else
            class="flex items-start gap-1"
          >
            <button
              type="button"
              class="min-w-0 flex-1 rounded-md px-2 py-1.5 text-left text-sm hover:bg-sidebar-accent hover:text-sidebar-accent-foreground disabled:opacity-50"
              :disabled="disabled || session.id === activeId"
              @click="emit('switch', session.id)"
            >
              <span class="flex items-start gap-2">
                <span
                  class="min-w-0 flex-1 line-clamp-2 break-words"
                  data-session-title
                >{{ sessionLabel(session) }}</span>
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
            <div class="flex shrink-0 items-center gap-0.5 py-1 pr-1">
              <Button
                type="button"
                size="sm"
                variant="ghost"
                class="h-7 px-1.5 text-xs"
                :data-session-rename="session.id"
                :disabled="disabled"
                :aria-label="`Rename Session ${sessionLabel(session)}`"
                @click="startRename(session)"
              >
                Rename
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                class="h-7 px-1.5 text-xs"
                :data-session-delete="session.id"
                :disabled="disabled"
                :aria-label="`Delete Session ${sessionLabel(session)}`"
                @click="emit('delete', session.id)"
              >
                Delete
              </Button>
            </div>
          </div>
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
