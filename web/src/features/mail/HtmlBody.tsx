import { useEffect, useRef } from 'react'
import { useTheme } from '../../theme'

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

    // Широкие фиксированные рассылки (600px и больше) уменьшаем целиком,
    // когда контейнер письма уже его естественной ширины. Это не только
    // телефон: на планшете/телефоне в альбомной ориентации или в узком окне
    // десктопа панель чтения тоже может быть уже рассылки. Раньше условие
    // было привязано к isMobileViewport, и в окне 921-960px письмо вылезало.
    const applyFit = () => {
      if (disposed) return
      content.style.transform = 'none'
      content.style.transformOrigin = ''
      content.style.width = ''
      fit.style.height = ''
      // Доступная ширина - контентная область .mail-fit (у .mail-html могут
      // быть боковые поля), но не шире панели чтения: если предок растянулся
      // под содержимое, всё равно вписываем в экран.
      let available = fit.clientWidth
      const pane = host.closest('.reading-pane') as HTMLElement | null
      if (pane && pane.clientWidth > 0) {
        const paneRect = pane.getBoundingClientRect()
        const fitRect = fit.getBoundingClientRect()
        const gutter = Math.max(0, fitRect.left - paneRect.left)
        const paneAvailable = Math.max(0, pane.clientWidth - gutter)
        if (paneAvailable > 0 && available > paneAvailable) available = paneAvailable
      }
      if (available <= 0) {
        content.style.transform = ''
        content.style.transformOrigin = ''
        content.style.width = ''
        fit.style.height = ''
        return
      }
      const natural = content.scrollWidth
      if (natural <= available + 1) {
        content.style.transform = ''
        content.style.transformOrigin = ''
        content.style.width = ''
        fit.style.height = ''
        return
      }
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
    // Ширина хоста меняется при повороте, показе панели чтения и смене
    // раскладки: без наблюдения за ним масштаб мог остаться от старой ширины.
    observer.observe(host)
    root.addEventListener('load', onLoad, true)
    root.addEventListener('error', onLoad, true)
    window.addEventListener('resize', schedule)
    window.addEventListener('orientationchange', schedule)
    window.visualViewport?.addEventListener('resize', schedule)
    schedule()
    return () => {
      disposed = true
      if (frame) window.cancelAnimationFrame(frame)
      observer.disconnect()
      root.removeEventListener('load', onLoad, true)
      root.removeEventListener('error', onLoad, true)
      window.removeEventListener('resize', schedule)
      window.removeEventListener('orientationchange', schedule)
      window.visualViewport?.removeEventListener('resize', schedule)
    }
  }, [html])

  return <div ref={hostRef} className={'mail-html' + (resolved === 'dark' ? ' is-dark' : '')} />
}
