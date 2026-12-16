import { useEffect, useState } from 'react'

export interface ExternalLinkTarget {
  url: string
  host: string
}

// Ссылки в HTML-письме (Shadow DOM): не пускаем переход сразу, а показываем
// модалку с настоящим доменом. Хук только перехватывает клик и хранит цель;
// саму модалку рисует MailPage.
export function useEmailExternalLink() {
  const [externalLink, setExternalLink] = useState<ExternalLinkTarget | null>(null)

  useEffect(() => {
    const onEmailLink = (event: MouseEvent) => {
      if (event.type === 'auxclick' && event.button !== 1) return
      const path = event.composedPath()
      let anchor: HTMLAnchorElement | null = null
      for (const node of path) {
        if (node instanceof HTMLAnchorElement) {
          anchor = node
          break
        }
      }
      if (!anchor) return
      const root = anchor.getRootNode()
      const host = root instanceof ShadowRoot ? root.host : null
      if (!(host instanceof HTMLElement) || !host.classList.contains('mail-html')) return
      const raw = (anchor.getAttribute('href') || '').trim()
      if (!raw || raw.startsWith('#')) return
      let target: URL
      try {
        target = new URL(anchor.href, window.location.href)
      } catch {
        event.preventDefault()
        event.stopImmediatePropagation()
        return
      }
      const scheme = target.protocol.toLowerCase()
      if (scheme !== 'http:' && scheme !== 'https:') {
        // mailto:/tel: не открывают сайт; остальные схемы (javascript:, data:,
        // vbscript: и т.п.) не пускаем совсем.
        if (scheme !== 'mailto:' && scheme !== 'tel:') {
          event.preventDefault()
          event.stopImmediatePropagation()
        }
        return
      }
      if (!target.hostname) {
        event.preventDefault()
        event.stopImmediatePropagation()
        return
      }
      event.preventDefault()
      event.stopImmediatePropagation()
      setExternalLink({ url: target.href, host: target.hostname })
    }
    window.addEventListener('click', onEmailLink, true)
    window.addEventListener('auxclick', onEmailLink, true)
    return () => {
      window.removeEventListener('click', onEmailLink, true)
      window.removeEventListener('auxclick', onEmailLink, true)
    }
  }, [])

  return { externalLink, closeExternalLink: () => setExternalLink(null) }
}
