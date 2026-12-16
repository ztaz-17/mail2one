import { useEffect, useRef } from 'react'
import { useTheme } from '../../theme'
import { isMobileViewport } from '../../lib/viewport'

// Стили письма живут внутри Shadow DOM, чтобы разметка письма не текла
// в интерфейс, а интерфейс не ломал вёрстку письма.
// Письмо внутри shadow всегда рисуем в светлой палитре: в тёмной теме
// контейнер инвертируется фильтром, а картинки внутри counter-invert.
const EMAIL_CSS = `
  :host { display: block; }
  * { box-sizing: border-box; }
  .mail-fit { width: 100%; overflow: hidden; }
  .mail-content { width: 100%; }
  body, div, p, span, td, th, li {
    font-family: inherit;
    font-size: 14px;
    line-height: 1.5;
    color: #16181d;
    overflow-wrap: anywhere;
  }
  img { max-width: 100%; height: auto; }
  table { max-width: 100%; border-collapse: collapse; }
  a { color: #1f5fbf; }
  blockquote {
    margin: 8px 0 8px 12px;
    padding-left: 12px;
    border-left: 3px solid #c9ced8;
    color: #5f6672;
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
  /* align="center" у ячеек и блоков центрирует не только текст, но и
     таблицы-обёртки; в просмотре письмо должно идти слева, как тема. */
  td[align="center"], th[align="center"], div[align="center"], p[align="center"] {
    text-align: left !important;
  }
  /* Ночная тема: контейнер письма инвертирован, поэтому картинки, видео и
     svg возвращаем в естественные цвета. */
  :host(.is-dark) img,
  :host(.is-dark) video,
  :host(.is-dark) svg,
  :host(.is-dark) canvas {
    filter: invert(1) hue-rotate(180deg);
  }
`

interface HtmlBodyProps {
  html: string
}

/** Рендер очищенного HTML письма в изолированном Shadow DOM. */
export function HtmlBody({ html }: HtmlBodyProps) {
  const hostRef = useRef<HTMLDivElement>(null)
  const { resolved } = useTheme()

  useEffect(() => {
    const host = hostRef.current
    if (!host) return
    const root = host.shadowRoot ?? host.attachShadow({ mode: 'open' })
    root.innerHTML =
      '<style>' + EMAIL_CSS + '</style><div class="mail-fit"><div class="mail-content">' + html + '</div></div>'
    const fit = root.querySelector<HTMLElement>('.mail-fit')
    const content = root.querySelector<HTMLElement>('.mail-content')
    if (!fit || !content) return
    let frame = 0
    let disposed = false

    // Широкие фиксированные рассылки (600px и больше) на телефоне
    // уменьшаем целиком, чтобы письмо влезало в экран, а не обрезалось.
    const applyFit = () => {
      if (disposed) return
      const available = host.clientWidth
      if (!isMobileViewport() || available <= 0) {
        content.style.transform = ''
        content.style.transformOrigin = ''
        content.style.width = ''
        fit.style.height = ''
        return
      }
      content.style.transform = 'none'
      content.style.transformOrigin = ''
      content.style.width = ''
      fit.style.height = ''
      const natural = content.scrollWidth
      if (natural <= available + 1) return
      const scale = available / natural
      content.style.width = natural + 'px'
      content.style.transformOrigin = 'top left'
      content.style.transform = 'scale(' + scale + ')'
      fit.style.height = Math.ceil(content.offsetHeight * scale) + 'px'
    }
    const schedule = () => {
      if (disposed || frame) return
      frame = window.requestAnimationFrame(() => {
        frame = 0
        applyFit()
      })
    }
    const onLoad = () => schedule()
    const observer = new ResizeObserver(schedule)
    observer.observe(content)
    root.addEventListener('load', onLoad, true)
    root.addEventListener('error', onLoad, true)
    window.addEventListener('resize', schedule)
    schedule()
    return () => {
      disposed = true
      if (frame) window.cancelAnimationFrame(frame)
      observer.disconnect()
      root.removeEventListener('load', onLoad, true)
      root.removeEventListener('error', onLoad, true)
      window.removeEventListener('resize', schedule)
    }
  }, [html])

  return <div ref={hostRef} className={'mail-html' + (resolved === 'dark' ? ' is-dark' : '')} />
}
