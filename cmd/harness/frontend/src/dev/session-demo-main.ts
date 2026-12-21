import { createApp, h } from 'vue'
import '../style.css'
import MockSessionApp from './MockSessionApp.vue'

const params = new URLSearchParams(window.location.search)
const mode = params.get('mode') ?? 'fresh'

const seed =
  mode === 'resume' || mode === 'switch'
    ? [
        {
          id: 'session-alpha',
          title: 'What is a Session?',
          turns: [
            {
              question: 'What is a Session?',
              answer: 'A saved conversation for one Workspace.',
              traces: [],
            },
          ],
        },
        {
          id: 'session-beta',
          title: 'List Workspace files',
          turns: [
            {
              question: 'List Workspace files',
              answer: 'Here are the files in the Workspace.',
              traces: [
                { command: 'ls', approved: true, output: 'README.md\nGLOSSARY.md\n' },
              ],
            },
          ],
        },
      ]
    : undefined

createApp({
  render: () => h(MockSessionApp, { seed }),
}).mount('#app')
