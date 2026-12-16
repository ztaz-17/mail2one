import { useEffect, useState } from 'react'

/** Единый порог мобильной раскладки для JS и CSS (медиазапросы в теме — 920px). */
export const MOBILE_BREAKPOINT = 920
export const MOBILE_QUERY = `(max-width: ${MOBILE_BREAKPOINT}px)`

export function isMobileViewport(): boolean {
  return typeof window !== 'undefined' && window.matchMedia(MOBILE_QUERY).matches
}

/** Реактивное состояние мобильного порога для обработчиков строк. */
export function useIsMobileViewport(): boolean {
  const [mobile, setMobile] = useState(isMobileViewport)

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
    const media = window.matchMedia(MOBILE_QUERY)
    const update = () => setMobile(media.matches)
    update()
    media.addEventListener('change', update)
    return () => media.removeEventListener('change', update)
  }, [])

  return mobile
}
