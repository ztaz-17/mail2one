import { useEffect, useRef } from 'react'

// Стили письма живут внутри Shadow DOM, чтобы разметка письма не текла
// в интерфейс, а интерфейс не ломал вёрстку письма.
// Цвета берём из переменных темы: они наследуются внутрь Shadow DOM.
const EMAIL_CSS = `
  :host { display: block; }
  * { box-sizing: border-box; }
  body, div, p, span, td, th, li {
    font-family: inherit;
    font-size: 14px;
    line-height: 1.5;
    color: var(--color-text);
    overflow-wrap: anywhere;
  }
  img { max-width: 100%; height: auto; }
  table { max-width: 100%; border-collapse: collapse; }
  a { color: var(--color-link); }
  blockquote {
    margin: 8px 0 8px 12px;
    padding-left: 12px;
    border-left: 3px solid var(--color-border-strong);
    color: var(--color-text-muted);
  }
  pre { white-space: pre-wrap; overflow-wrap: anywhere; }
  /* Письмо начинается слева, на одной линии с темой и кнопками: убираем
     центрирование обёрток, которое рассылки прописывают себе сами. */
  table[align="center"] { margin-left: 0 !important; margin-right: 0 !important; }
  [style*="margin:0px auto"], [style*="margin: 0px auto"],
  [style*="margin:0 auto"], [style*="margin: 0 auto"] {
    margin-left: 0 !important;
    margin-right: 0 !important;
  }
`

interface HtmlBodyProps {
  html: string
}

/** Рендер очищенного HTML письма в изолированном Shadow DOM. */
export function HtmlBody({ html }: HtmlBodyProps) {
  const hostRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const host = hostRef.current
    if (!host) return
    const root = host.shadowRoot ?? host.attachShadow({ mode: 'open' })
    root.innerHTML = '<style>' + EMAIL_CSS + '</style>' + html
  }, [html])

  return <div ref={hostRef} className="mail-html" />
}
