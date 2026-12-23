// Fails when a component hard-codes a colour instead of using the theme in src/index.css:
// Tailwind palette classes (bg-red-500, text-amber-700, bg-black/50, ...) or hex/rgb values.
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'

const palette = 'slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|black|white'
const rules = [
  new RegExp(`\\b(?:bg|text|border|ring|outline|fill|stroke|from|to|via|shadow|decoration|divide|placeholder|caret|accent)-(?:${palette})(?:-\\d{2,3})?(?:\\/\\d+)?\\b`),
  /#[0-9a-fA-F]{3,8}\b/,
  /\brgba?\(/,
]

function files(dir) {
  return readdirSync(dir).flatMap((f) => {
    const p = join(dir, f)
    return statSync(p).isDirectory() ? files(p) : /\.(tsx?|jsx?)$/.test(f) ? [p] : []
  })
}

let bad = 0
for (const f of files('src')) {
  readFileSync(f, 'utf8').split('\n').forEach((line, i) => {
    if (rules.some((r) => r.test(line))) {
      console.error(`${f}:${i + 1}: hard-coded colour; use a theme colour from src/index.css\n    ${line.trim()}`)
      bad++
    }
  })
}
if (bad > 0) process.exit(1)
console.log('check-colors: no hard-coded colours')
