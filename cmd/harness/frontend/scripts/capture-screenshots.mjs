// Screenshot seam for UI changes. Serves the mocked demo app, renders seeded
// states in headless Chromium, and writes PNGs for a PR body's Evidence section.
// Usage: npm run screenshots -- [state-name ...]
import { spawnSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import puppeteer from 'puppeteer-core'
import { createServer } from 'vite'

const frontendDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const outDir = path.resolve(process.env.ARTIFACT_DIR ?? path.join(frontendDir, 'screenshots'))

function findChromium() {
  if (process.env.CHROME_PATH) {
    return process.env.CHROME_PATH
  }
  for (const name of ['chromium', 'chromium-browser', 'google-chrome', 'google-chrome-stable']) {
    const found = spawnSync('which', [name], { encoding: 'utf8' })
    if (found.status === 0 && found.stdout.trim() !== '') {
      return found.stdout.trim()
    }
  }
  throw new Error('No Chromium found; set CHROME_PATH to a Chromium or Chrome binary')
}

function demoUrl(base, mode) {
  return new URL(`session-demo.html?mode=${mode}`, base).href
}

async function waitForText(page, selector, text) {
  await page.waitForFunction(
    (sel, want) => {
      const el = document.querySelector(sel)
      return el && el.textContent.includes(want)
    },
    {},
    selector,
    text,
  )
}

const states = [
  {
    name: 'session-panel-create-list-switch',
    async run(page, base, shot) {
      // Create / list / switch composed into one frame after the interactions.
      await page.goto(demoUrl(base, 'switch'), { waitUntil: 'networkidle0' })
      await page.waitForSelector('[data-session-panel]')
      await page.click('[data-session-create]')
      await page.waitForFunction(() => document.querySelectorAll('[data-session-item]').length >= 3)
      // Switch back to the first Session so chat shows its Turns.
      const first = await page.$('[data-session-item="session-alpha"] button')
      if (first) {
        await first.click()
        await waitForText(page, '[data-chat-question]', 'What is a Session?')
      }
      await shot()
    },
  },
  {
    name: 'session-resume-relaunch',
    async run(page, base, shot) {
      // Resume after relaunch: seeded Sessions, latest opens with its Turns.
      await page.goto(demoUrl(base, 'resume'), { waitUntil: 'networkidle0' })
      await page.waitForSelector('[data-session-panel]')
      await page.waitForSelector('[data-chat-question]')
      await shot()
    },
  },
  {
    name: 'session-panel-rename',
    async run(page, base, shot) {
      await page.goto(demoUrl(base, 'switch'), { waitUntil: 'networkidle0' })
      await page.waitForSelector('[data-session-panel]')
      await page.click('[data-session-rename="session-alpha"]')
      await page.waitForSelector('[data-session-rename-input="session-alpha"]')
      await page.click('[data-session-rename-input="session-alpha"]', { clickCount: 3 })
      await page.type('[data-session-rename-input="session-alpha"]', 'Renamed Workspace Session')
      await page.keyboard.press('Enter')
      await waitForText(page, '[data-session-item="session-alpha"] [data-session-title]', 'Renamed Workspace Session')
      await shot()
    },
  },
  {
    name: 'session-panel-delete',
    async run(page, base, shot) {
      await page.goto(demoUrl(base, 'switch'), { waitUntil: 'networkidle0' })
      await page.waitForSelector('[data-session-panel]')
      await page.click('[data-session-delete="session-beta"]')
      await page.waitForFunction(() => !document.querySelector('[data-session-item="session-beta"]'))
      await shot()
    },
  },
  {
    name: 'session-panel-busy',
    async run(page, base, shot) {
      // Busy indicator on a Session with a Turn in flight.
      await page.goto(demoUrl(base, 'busy'), { waitUntil: 'networkidle0' })
      await page.waitForSelector('[data-session-busy-indicator]')
      await shot()
    },
  },
  {
    name: 'yolo-mode-off',
    async run(page, base, shot) {
      // Gated request: the composer checkbox is off and Approve/Reject waits.
      await page.goto(demoUrl(base, 'yolo-off'), { waitUntil: 'networkidle0' })
      await page.waitForSelector('[data-chat-shell-request]')
      await shot()
    },
  },
  {
    name: 'yolo-mode-on',
    async run(page, base, shot) {
      // YOLO mode on: the checkbox warns, the YOLO traces are marked, no prompt.
      await page.goto(demoUrl(base, 'yolo-on'), { waitUntil: 'networkidle0' })
      await page.waitForFunction(() => document.querySelector('[data-mock-yolo]')?.checked === true)
      await page.waitForSelector('[data-mock-yolo-trace]')
      await shot()
    },
  },
  {
    name: 'session-panel-pending-command',
    async run(page, base, shot) {
      // Pending-command indicator on an inactive Session.
      await page.goto(demoUrl(base, 'pending'), { waitUntil: 'networkidle0' })
      await page.waitForSelector('[data-session-pending-indicator]')
      await shot()
    },
  },
]

const wanted = process.argv.slice(2)
const selected = wanted.length === 0
  ? states
  : states.filter((state) => wanted.some((name) => state.name.includes(name)))
if (selected.length === 0) {
  throw new Error(`No screenshot state matches: ${wanted.join(', ')}`)
}

fs.mkdirSync(outDir, { recursive: true })
const server = await createServer({
  root: frontendDir,
  logLevel: 'error',
  server: { port: 0, strictPort: false },
})
let browser
try {
  await server.listen()
  const base = server.resolvedUrls.local[0]
  browser = await puppeteer.launch({
    executablePath: findChromium(),
    headless: true,
    args: ['--no-sandbox', '--disable-gpu', '--window-size=1100,720'],
    defaultViewport: { width: 1100, height: 720 },
  })
  for (const state of selected) {
    const page = await browser.newPage()
    const dest = path.join(outDir, `${state.name}.png`)
    try {
      await state.run(page, base, async () => {
        await page.screenshot({ path: dest, fullPage: true })
        console.log('wrote', dest)
      })
    } finally {
      await page.close()
    }
  }
} finally {
  await browser?.close()
  await server.close()
}
