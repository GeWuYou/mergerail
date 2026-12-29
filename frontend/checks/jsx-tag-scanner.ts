export function lineNumberAt(content: string, index: number): number {
  let line = 1
  for (let i = 0; i < index && i < content.length; i += 1) {
    if (content.charCodeAt(i) === 10) line += 1
  }
  return line
}

export function findSingleArgFormatRelativeTimeCalls(content: string): number[] {
  const lines: number[] = []
  const re = /\bformatRelativeTime\s*\(/g
  let match: RegExpExecArray | null
  while ((match = re.exec(content)) !== null) {
    const startIdx = match.index
    const before = content.slice(Math.max(0, startIdx - 20), startIdx)
    if (/\bfunction\s+$/.test(before)) continue

    let idx = re.lastIndex
    let depth = 1
    let topLevelCommas = 0
    let hasContent = false
    let quote: string | null = null

    while (idx < content.length && depth > 0) {
      const ch = content[idx]
      if (quote) {
        if (ch === '\\') {
          idx += 2
          continue
        }
        if (ch === quote) quote = null
      } else if (ch === '\'' || ch === '"' || ch === '`') {
        quote = ch
        hasContent = true
      } else if (ch === '(' || ch === '[' || ch === '{') {
        depth += 1
        hasContent = true
      } else if (ch === ')' || ch === ']' || ch === '}') {
        depth -= 1
      } else if (ch === ',' && depth === 1) {
        topLevelCommas += 1
      } else if (!/\s/.test(ch)) {
        hasContent = true
      }
      idx += 1
    }

    if (depth === 0 && hasContent && topLevelCommas === 0) {
      lines.push(lineNumberAt(content, startIdx))
    }
  }
  return lines
}

export interface JsxOpeningTag {
  tag: string
  start: number
  attrs: Map<string, string>
}

function skipBracedExpression(raw: string, start: number): number {
  let i = start + 1
  let depth = 1
  let quote: string | null = null
  while (i < raw.length && depth > 0) {
    const ch = raw[i]
    if (quote) {
      if (ch === '\\') {
        i += 2
        continue
      }
      if (ch === quote) quote = null
    } else if (ch === '\'' || ch === '"' || ch === '`') {
      quote = ch
    } else if (ch === '{') {
      depth += 1
    } else if (ch === '}') {
      depth -= 1
    }
    i += 1
  }
  return i
}

function parseTopLevelJsxAttrs(raw: string): Map<string, string> {
  const attrs = new Map<string, string>()
  let i = 0
  while (i < raw.length) {
    while (i < raw.length && /[\s/]/.test(raw[i])) i += 1
    if (i >= raw.length) break
    if (raw[i] === '{') {
      i = skipBracedExpression(raw, i)
      continue
    }
    const nameStart = i
    while (i < raw.length && /[A-Za-z0-9_:-]/.test(raw[i])) i += 1
    const name = raw.slice(nameStart, i)
    if (!name) {
      i += 1
      continue
    }
    while (i < raw.length && /\s/.test(raw[i])) i += 1
    if (raw[i] !== '=') {
      attrs.set(name, 'true')
      continue
    }
    i += 1
    while (i < raw.length && /\s/.test(raw[i])) i += 1
    if (i >= raw.length) break
    const valStart = i
    if (raw[i] === '"' || raw[i] === '\'') {
      const q = raw[i]
      i += 1
      while (i < raw.length) {
        if (raw[i] === '\\') {
          i += 2
          continue
        }
        if (raw[i] === q) {
          i += 1
          break
        }
        i += 1
      }
      attrs.set(name, raw.slice(valStart, i))
    } else if (raw[i] === '{') {
      i = skipBracedExpression(raw, i)
      attrs.set(name, raw.slice(valStart, i))
    } else {
      while (i < raw.length && !/[\s/>]/.test(raw[i])) i += 1
      attrs.set(name, raw.slice(valStart, i))
    }
  }
  return attrs
}

export function extractJsxOpeningTags(content: string, tagNames: readonly string[]): JsxOpeningTag[] {
  const re = new RegExp(`<(${tagNames.join('|')})(?=[\\s/>])`, 'g')
  const tags: JsxOpeningTag[] = []
  let m: RegExpExecArray | null
  while ((m = re.exec(content)) !== null) {
    let i = m.index + m[0].length
    let braceDepth = 0
    let quote: string | null = null
    while (i < content.length) {
      const ch = content[i]
      if (quote) {
        if (ch === '\\') {
          i += 2
          continue
        }
        if (ch === quote) quote = null
      } else if (ch === '\'' || ch === '"' || ch === '`') {
        quote = ch
      } else if (ch === '{') {
        braceDepth += 1
      } else if (ch === '}') {
        if (braceDepth > 0) braceDepth -= 1
      } else if (ch === '>' && braceDepth === 0) {
        const rawAttrs = content.slice(m.index + m[0].length, i)
        tags.push({ tag: m[1], start: m.index, attrs: parseTopLevelJsxAttrs(rawAttrs) })
        break
      }
      i += 1
    }
  }
  return tags
}
