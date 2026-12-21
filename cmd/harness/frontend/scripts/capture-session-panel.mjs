// Dev-only screenshot helper. Requires: npm i -D puppeteer-core
// Usage: npm run dev (port 9245) then node scripts/capture-session-panel.mjs
import fs from 'node:fs'
import path from 'node:path'
import puppeteer from 'puppeteer-core'

const base = process.env.SESSION_DEMO_URL ?? 'http://127.0.0.1:9245/session-demo.html'
const outDir = process.env.ARTIFACT_DIR ?? '/opt/cursor/artifacts'
const mediaDir = process.env.MEDIA_DIR ?? '/cursor/stores/bc-f8546e82-0a33-4dcb-a1c9-0351b06adb21/media'
const mode = process.env.CAPTURE_MODE ?? 'all'

fs.mkdirSync(outDir, { recursive: true })
fs.mkdirSync(mediaDir, { recursive: true })

async function saveShot(page, name) {
  const dest = path.join(outDir, name)
  await page.screenshot({ path: dest, fullPage: true })
  fs.copyFileSync(dest, path.join(mediaDir, name))
  console.log('wrote', dest)
}

const browser = await puppeteer.launch({
  executablePath: process.env.CHROME_PATH ?? '/usr/local/bin/google-chrome',
  headless: true,
  args: ['--no-sandbox', '--disable-gpu', '--window-size=1100,720'],
  defaultViewport: { width: 1100, height: 720 },
})

try {
  const page = await browser.newPage()

  if (mode === 'all' || mode === 'list') {
    // Create / list / switch in one composed shot after interactions.
    await page.goto(`${base}?mode=switch`, { waitUntil: 'networkidle0' })
    await page.waitForSelector('[data-session-panel]')
    await page.click('[data-session-create]')
    await page.waitForFunction(() => {
      return document.querySelectorAll('[data-session-item]').length >= 3
    })
    // Switch back to the first Session so chat shows its Turns.
    const first = await page.$('[data-session-item="session-alpha"] button')
    if (first) {
      await first.click()
      await page.waitForFunction(() => {
        const q = document.querySelector('[data-chat-question]')
        return q && q.textContent.includes('What is a Session?')
      })
    }
    await saveShot(page, 'session-panel-create-list-switch.png')
  }

  if (mode === 'all' || mode === 'resume') {
    // Resume-after-relaunch: reopen with seeded Sessions (latest/first shows Turns).
    await page.goto(`${base}?mode=resume`, { waitUntil: 'networkidle0' })
    await page.waitForSelector('[data-session-panel]')
    await page.waitForSelector('[data-chat-question]')
    await saveShot(page, 'session-resume-relaunch.png')
  }

  if (mode === 'all' || mode === 'rename-delete') {
    await page.goto(`${base}?mode=switch`, { waitUntil: 'networkidle0' })
    await page.waitForSelector('[data-session-panel]')
    await page.click('[data-session-rename="session-alpha"]')
    await page.waitForSelector('[data-session-rename-input="session-alpha"]')
    await page.click('[data-session-rename-input="session-alpha"]', { clickCount: 3 })
    await page.type('[data-session-rename-input="session-alpha"]', 'Renamed Workspace Session')
    await page.keyboard.press('Enter')
    await page.waitForFunction(() => {
      const item = document.querySelector('[data-session-item="session-alpha"] [data-session-title]')
      return item && item.textContent.includes('Renamed Workspace Session')
    })
    await saveShot(page, 'session-panel-rename.png')

    await page.click('[data-session-delete="session-beta"]')
    await page.waitForFunction(() => {
      return !document.querySelector('[data-session-item="session-beta"]')
    })
    await page.waitForFunction(() => {
      const titles = [...document.querySelectorAll('[data-session-title]')].map((el) => el.textContent)
      return titles.includes('Renamed Workspace Session') && !titles.includes('List Workspace files')
    })
    await saveShot(page, 'session-panel-delete.png')
  }

  if (mode === 'all' || mode === 'busy') {
    // Busy indicator on a Session with a Turn in flight.
    await page.goto(`${base}?mode=busy`, { waitUntil: 'networkidle0' })
    await page.waitForSelector('[data-session-busy-indicator]')
    await saveShot(page, 'session-panel-busy.png')
  }

  if (mode === 'all' || mode === 'pending') {
    // Pending-command indicator on an inactive Session.
    await page.goto(`${base}?mode=pending`, { waitUntil: 'networkidle0' })
    await page.waitForSelector('[data-session-pending-indicator]')
    await saveShot(page, 'session-panel-pending-command.png')
  }
} finally {
  await browser.close()
}
