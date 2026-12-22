import { useMemo, useRef } from 'react'
import { Button, Space, Tag, Typography } from 'antd'
import CodeMirror, { EditorView } from '@uiw/react-codemirror'
import type { ReactCodeMirrorRef } from '@uiw/react-codemirror'
import { json, jsonParseLinter } from '@codemirror/lang-json'
import { linter, lintGutter } from '@codemirror/lint'

const { Text } = Typography

/** 只判断是否为合法 JSON（对象或数组），不做转换。 */
export function isJsonText(text?: string | null): boolean {
  if (!text) return false
  const t = text.trim()
  if (!(t.startsWith('{') || t.startsWith('['))) return false
  try { JSON.parse(t); return true } catch { return false }
}

/**
 * 按原文逐字符缩进，不经过 JSON.parse/stringify，
 * 所以大整数、键顺序、数字写法、•••• 掩码都保持原样。
 */
export function formatJsonText(text: string, indent = 2): string {
  const src = text.trim()
  const pad = (n: number) => ' '.repeat(n * indent)
  let out = ''
  let level = 0
  let inStr = false
  for (let i = 0; i < src.length; i++) {
    const c = src[i]
    if (inStr) {
      out += c
      if (c === '\\') { out += src[i + 1] ?? ''; i++ }
      else if (c === '"') inStr = false
      continue
    }
    if (c === '"') { inStr = true; out += c; continue }
    if (c === ' ' || c === '\n' || c === '\r' || c === '\t') continue
    if (c === '{' || c === '[') {
      const close = c === '{' ? '}' : ']'
      let j = i + 1
      while (j < src.length && /\s/.test(src[j])) j++
      if (src[j] === close) { out += c + close; i = j; continue }
      level++
      out += c + '\n' + pad(level)
      continue
    }
    if (c === '}' || c === ']') {
      level = Math.max(0, level - 1)
      out += '\n' + pad(level) + c
      continue
    }
    if (c === ',') { out += ',\n' + pad(level); continue }
    if (c === ':') { out += ': '; continue }
    out += c
  }
  return out
}

const lightTheme = EditorView.theme({
  '&': { fontSize: '12px', backgroundColor: '#f7f9fc' },
  '.cm-content': { fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', lineHeight: '1.5' },
  '.cm-gutters': { backgroundColor: '#f0f3f8', borderRight: '1px solid #e6ebf2', color: '#8c8c8c' },
  '&.cm-focused': { outline: 'none' },
})

type Props = {
  value?: string | null
  onChange?: (next: string) => void
  readOnly?: boolean
  minHeight?: string
  maxHeight?: string
  placeholder?: string
  className?: string
}

export default function JsonBody({ value, onChange, readOnly, minHeight = '120px', maxHeight = '360px', placeholder, className }: Props) {
  const text = value ?? ''
  const isJson = useMemo(() => isJsonText(text), [text])
  // 只读时把合法 JSON 美化后展示；可编辑时直接显示用户的实际内容，不改动。
  const shown = readOnly && isJson ? formatJsonText(text) : text
  const extensions = useMemo(() => {
    const list = [lightTheme, EditorView.lineWrapping]
    if (isJson) {
      list.push(json())
      if (!readOnly) list.push(linter(jsonParseLinter()), lintGutter())
    }
    return list
  }, [isJson, readOnly])

  const editorRef = useRef<ReactCodeMirrorRef>(null)
  const formatted = isJson ? formatJsonText(text) : text
  // 直接改编辑器内容：输入后 200ms 内 CodeMirror 会推迟外部 value 更新，直接 dispatch 可立即生效。
  const applyFormat = () => {
    const view = editorRef.current?.view
    if (view) {
      view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: formatted } })
    }
    onChange?.(formatted)
  }
  const canFormat = !readOnly && isJson && formatted !== text

  return (
    <div className={'json-body ' + (className || '')}>
      <div className="json-body-bar">
        <Space size={8}>
          {isJson ? <Tag color="blue" style={{ marginInlineEnd: 0 }}>JSON</Tag> : (text ? <Tag style={{ marginInlineEnd: 0 }}>原文</Tag> : null)}
          {readOnly && isJson ? <Text type="secondary" style={{ fontSize: 12 }}>已美化</Text> : null}
        </Space>
        {!readOnly && isJson ? (
          <Button size="small" disabled={!canFormat} onClick={applyFormat}>格式化</Button>
        ) : null}
      </div>
      <CodeMirror
        ref={editorRef}
        value={shown}
        minHeight={minHeight}
        maxHeight={maxHeight}
        extensions={extensions}
        editable={!readOnly}
        readOnly={!!readOnly}
        placeholder={placeholder}
        basicSetup={{
          lineNumbers: true,
          foldGutter: isJson,
          highlightActiveLine: !readOnly,
          highlightActiveLineGutter: !readOnly,
          autocompletion: false,
        }}
        onChange={readOnly ? undefined : (v) => onChange?.(v)}
      />
    </div>
  )
}

