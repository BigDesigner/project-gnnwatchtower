import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const src = fileURLToPath(new URL('../src', import.meta.url))
const files = fs.readdirSync(src, { recursive: true }).filter(f => /\.(vue|js)$/.test(f)).map(f => fs.readFileSync(path.join(src, f), 'utf8'))

// The icon font is a subset: a name missing from it would be shown as plain text.
// To add icons, extend fonts/icons.txt and replace the font file with
// https://fonts.googleapis.com/css2?family=Material+Symbols+Outlined&icon_names=<names joined by commas>
export function usedIcons() {
  const names = new Set()
  for (const s of files) {
    for (const [, text] of s.matchAll(/material-symbols-outlined[^<]*>\s*([^<]*?)\s*<\/span>/g)) {
      if (!text.includes('{{')) names.add(text)
      else for (const [, name] of (text.includes('?') ? text.slice(text.indexOf('?')) : '').matchAll(/'([a-z_0-9]+)'/g)) names.add(name)
    }
    for (const [, name] of s.matchAll(/icon: *['"]([a-z_0-9]+)['"]/g)) names.add(name)
  }
  return [...names].sort()
}

test('every icon in the interface is in the bundled font', () => {
  const bundled = fs.readFileSync(path.join(src, 'assets/fonts/icons.txt'), 'utf8').trim().split('\n')
  assert.deepEqual(usedIcons().filter(n => !bundled.includes(n)), [])
})

test('the interface makes no third-party font requests', () => {
  const all = [...files, fs.readFileSync(path.join(src, '../index.html'), 'utf8'), fs.readFileSync(path.join(src, 'assets/fonts.css'), 'utf8')]
  assert.ok(!all.some(s => /fonts\.(googleapis|gstatic)\.com/.test(s)))
})
