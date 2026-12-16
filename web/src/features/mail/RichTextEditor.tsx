import { useEffect, useRef } from 'react'
import type { ClipboardEvent } from 'react'
import { useI18n } from '../../i18n'

// Форматированный редактор тела письма. Работает на contenteditable: так
// сохраняются привычные Ctrl+B/I/U, вставка и мобильная клавиатура без
// сторонних библиотек и без выхода за CSP. Внешний HTML очищается на сервере
// перед отправкой (sanitizeOutgoingHTML), а вставка из буфера идёт простым
// текстом, чтобы не тащить в письмо чужие стили и скрипты.

export function escapeHTML(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

export function plainTextToHTML(text: string): string {
  if (!text) return ''
  return text
    .replace(/\r\n/g, '\n')
    .split('\n')
    .map((line) => (line.trim() === '' ? '<div><br></div>' : '<div>' + escapeHTML(line) + '</div>'))
    .join('')
}

export function appendPlainHTML(html: string, plain: string): string {
  if (!plain) return html
  const block = plainTextToHTML(plain)
  if (!html.trim()) return block
  return html + '<div><br></div>' + block
}

// Убирает подпись/шаблон, добавленные в конец HTML. Если пользователь успел
// дописать что-то после подписи, суффикс не совпадёт и останется как есть:
// текстовая версия ведёт себя так же.
export function removePlainHTMLSuffix(html: string, plain: string): string {
  if (!plain) return html
  const block = plainTextToHTML(plain)
  if (!html.endsWith(block)) return html
  let next = html.slice(0, -block.length)
  if (next.endsWith('<div><br></div>')) next = next.slice(0, -'<div><br></div>'.length)
  return next
}

function normalizeLink(raw: string): string {
  const value = raw.trim()
  if (!value) return ''
  if (/^(javascript|data|vbscript):/i.test(value)) return ''
  if (/^(https?:|mailto:)/i.test(value)) return value
  // Другие схемы в письме не нужны; похожее на домен дополняем https://.
  if (/^[a-z][a-z0-9+.-]*:/i.test(value)) return ''
  return 'https://' + value.replace(/^\/\//, '')
}

function moveCaretToEnd(editor: HTMLElement) {
  const selection = window.getSelection()
  if (!selection) return
  const range = document.createRange()
  range.selectNodeContents(editor)
  range.collapse(false)
  selection.removeAllRanges()
  selection.addRange(range)
}

interface RichTextEditorProps {
  value: string
  onChange: (html: string, text: string) => void
  placeholder?: string
  ariaLabel?: string
}

export function RichTextEditor({ value, onChange, placeholder, ariaLabel }: RichTextEditorProps) {
  const { t } = useI18n()
  const editorRef = useRef<HTMLDivElement>(null)
  const lastHTMLRef = useRef<string | null>(null)
  const onChangeRef = useRef(onChange)
  onChangeRef.current = onChange

  const syncFromEditor = () => {
    const editor = editorRef.current
    if (!editor) return
    const text = (editor.innerText || '')
      .replace(/\u00a0/g, ' ')
      .replace(/\r\n/g, '\n')
      .replace(/\n+$/g, '')
    const empty = text.trim() === '' && !editor.querySelector('img, table, hr')
    const html = empty ? '' : editor.innerHTML
    lastHTMLRef.current = html
    onChangeRef.current(html, empty ? '' : text)
  }

  // Внешнее изменение (подпись, шаблон, открытие черновика): обновляем DOM.
  // Пока пользователь печатает, value приходит тем же html, что мы отдали, и
  // редактор не перерисовывается, поэтому курсор не прыгает.
  useEffect(() => {
    const editor = editorRef.current
    if (!editor || value === lastHTMLRef.current) return
    lastHTMLRef.current = value
    if (editor.innerHTML === value) return
    editor.innerHTML = value
    if (document.activeElement === editor || editor.contains(document.activeElement)) moveCaretToEnd(editor)
  }, [value])

  const run = (command: string, arg?: string) => {
    const editor = editorRef.current
    if (!editor) return
    if (!editor.contains(document.activeElement)) editor.focus()
    document.execCommand('styleWithCSS', false, 'false')
    document.execCommand(command, false, arg)
    syncFromEditor()
  }

  const toggleQuote = () => {
    const editor = editorRef.current
    if (!editor) return
    if (!editor.contains(document.activeElement)) editor.focus()
    const current = String(document.queryCommandValue('formatBlock') || '').toLowerCase()
    document.execCommand('formatBlock', false, current === 'blockquote' ? 'div' : 'blockquote')
    syncFromEditor()
  }

  const addLink = () => {
    const editor = editorRef.current
    if (!editor) return
    const selection = window.getSelection()
    if (!selection || selection.isCollapsed || !editor.contains(selection.anchorNode)) return
    if (!editor.contains(document.activeElement)) editor.focus()
    const answer = window.prompt(t('compose.link_prompt'), 'https://')
    if (answer === null) return
    const url = normalizeLink(answer)
    if (!url) return
    document.execCommand('createLink', false, url)
    syncFromEditor()
  }

  const clearFormat = () => {
    const editor = editorRef.current
    if (!editor) return
    if (!editor.contains(document.activeElement)) editor.focus()
    document.execCommand('removeFormat', false)
    document.execCommand('unlink', false)
    document.execCommand('formatBlock', false, 'div')
    syncFromEditor()
  }

  const onPaste = (event: ClipboardEvent<HTMLDivElement>) => {
    // Вставляем только текст: чужие стили, картинки и скрипты в письмо не
    // попадают. Форматирование при необходимости включается кнопками.
    event.preventDefault()
    const text = event.clipboardData.getData('text/plain')
    if (text) document.execCommand('insertText', false, text)
    syncFromEditor()
  }

  const button = (title: string, label: string, onClick: () => void) => (
    <button
      type="button"
      className="rich-editor-button"
      title={title}
      aria-label={title}
      onMouseDown={(event) => event.preventDefault()}
      onClick={onClick}
    >
      {label}
    </button>
  )

  return (
    <div className="rich-editor-wrap">
      <div className="rich-editor-toolbar" role="toolbar" aria-label={t('compose.format')}>
        {button(t('compose.bold'), 'Ж', () => run('bold'))}
        {button(t('compose.italic'), 'К', () => run('italic'))}
        {button(t('compose.underline'), 'Ч', () => run('underline'))}
        {button(t('compose.bullet_list'), '•', () => run('insertUnorderedList'))}
        {button(t('compose.numbered_list'), '1.', () => run('insertOrderedList'))}
        {button(t('compose.quote'), '«»', toggleQuote)}
        {button(t('compose.link'), 'Ссылка', addLink)}
        {button(t('compose.clear_format'), 'Tx', clearFormat)}
      </div>
      <div
        ref={editorRef}
        className="rich-editor"
        contentEditable
        suppressContentEditableWarning
        role="textbox"
        aria-multiline="true"
        aria-label={ariaLabel ?? t('compose.body')}
        data-rich-editor="true"
        data-placeholder={placeholder ?? ''}
        dir="auto"
        onInput={syncFromEditor}
        onPaste={onPaste}
      />
    </div>
  )
}
