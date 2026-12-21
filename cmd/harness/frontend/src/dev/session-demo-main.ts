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
    : mode === 'busy'
      ? [
          {
            id: 'session-open',
            title: 'What is harness?',
            turns: [
              {
                question: 'What is harness?',
                answer: 'The Wails chat window.',
                traces: [],
              },
            ],
          },
          {
            id: 'session-busy',
            title: 'Summarize the README',
            busy: true,
            turns: [
              {
                question: 'Summarize the README',
                answer: '',
                traces: [],
              },
            ],
          },
        ]
      : mode === 'pending'
        ? [
            {
              id: 'session-open',
              title: 'What is a Turn?',
              turns: [
                {
                  question: 'What is a Turn?',
                  answer: 'One question and its answer in a Session.',
                  traces: [],
                },
              ],
            },
            {
              id: 'session-pending',
              title: 'List Workspace files',
              busy: true,
              pendingCommand: 'ls -la',
              turns: [
                {
                  question: 'List Workspace files',
                  answer: '',
                  traces: [],
                },
              ],
            },
          ]
        : undefined

createApp({
  render: () => h(MockSessionApp, { seed }),
}).mount('#app')
