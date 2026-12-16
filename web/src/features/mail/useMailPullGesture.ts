import { useEffect, useRef, useState } from 'react'
import { useI18n } from '../../i18n'
import { isMobileViewport } from '../../lib/viewport'

export interface PullHintState {
  kind: 'refresh' | 'next'
  visible: boolean
  ready: boolean
  busy: boolean
  hasNext: boolean
}

interface UseMailPullGestureOptions {
  nextMessageId: number | null
  onRefresh: (pane: HTMLElement | null) => Promise<void> | void
  onOpenNext: (id: number, pane: HTMLElement | null) => void
  onError: () => void
}

// Жесты на телефоне: потянуть список/письмо вниз — обновить, потянуть письмо
// вверх в конце — открыть следующее. Только UI и тактильные состояния; что
// именно обновлять и какое письмо открывать, решают колбэки из MailPage.
export function useMailPullGesture({ nextMessageId, onRefresh, onOpenNext, onError }: UseMailPullGestureOptions) {
  const { t } = useI18n()
  const [pullHint, setPullHint] = useState<PullHintState | null>(null)
  const pullHintRef = useRef<HTMLDivElement>(null)
  const pullBusyRef = useRef(false)
  const pullRef = useRef({
    nextId: null as number | null,
    refresh: (_pane: HTMLElement | null): Promise<void> | void => undefined,
    openNext: (_id: number, _pane: HTMLElement | null) => undefined as void,
    error: () => undefined as void
  })
  pullRef.current.nextId = nextMessageId
  pullRef.current.refresh = onRefresh
  pullRef.current.openNext = onOpenNext
  pullRef.current.error = onError

  useEffect(() => {
    const TRIGGER = 72
    const HOLD = 46
    let kind: 'refresh' | 'next' | null = null
    let pane: HTMLElement | null = null
    let startX = 0
    let startY = 0
    let pull = 0
    let active = false
    let phase = { kind: null as 'refresh' | 'next' | null, visible: false, ready: false, hasNext: false }

    const releasePull = (target: HTMLElement | null) => {
      if (!target) return
      target.classList.remove('is-pulling')
      target.style.setProperty('--pull-offset', '0px')
    }

    const setPhase = (next: typeof phase) => {
      if (!next.kind) return
      if (phase.kind === next.kind && phase.visible === next.visible && phase.ready === next.ready && phase.hasNext === next.hasNext) return
      phase = next
      setPullHint({ kind: next.kind, visible: next.visible, ready: next.ready, busy: false, hasNext: next.hasNext })
    }

    const positionHint = (target: HTMLElement, targetKind: 'refresh' | 'next', abs: number) => {
      const el = pullHintRef.current
      if (!el) return
      const h = el.offsetHeight || 18
      const pr = target.getBoundingClientRect()
      if (targetKind === 'next') {
        el.style.top = 'auto'
        el.style.bottom = `${Math.max(8, window.innerHeight - pr.bottom + Math.max(0, (abs - h) / 2))}px`
        return
      }
      el.style.bottom = 'auto'
      if (target.classList.contains('mail-list-pane')) {
        const head = target.querySelector('.list-pane-head')?.getBoundingClientRect()
        const top = head ? head.bottom : pr.top
        el.style.top = `${top + Math.max(2, (abs - h) / 2)}px`
      } else {
        el.style.top = `${pr.top + Math.max(2, (abs - h) / 2)}px`
      }
    }

    const applyPull = (target: HTMLElement, targetKind: 'refresh' | 'next', px: number) => {
      target.classList.add('is-pulling')
      target.style.setProperty('--pull-offset', `${targetKind === 'next' ? -px : px}px`)
      positionHint(target, targetKind, px)
    }

    const cancelGesture = () => {
      releasePull(pane)
      active = false
      kind = null
      pane = null
      pull = 0
      phase = { kind: null, visible: false, ready: false, hasNext: false }
      setPullHint(null)
    }

    const isInteractive = (event: TouchEvent) => {
      const path = typeof event.composedPath === 'function' ? event.composedPath() : []
      for (const node of path) {
        if (!(node instanceof Element)) continue
        if (node.matches('a, button, input, textarea, select, summary, label')) return true
      }
      return false
    }

    const onStart = (event: TouchEvent) => {
      if (!isMobileViewport() || pullBusyRef.current || event.touches.length !== 1) return
      const target = event.target instanceof Element ? event.target : null
      if (!target) return
      const list = target.closest<HTMLElement>('.mail-list-pane')
      const reading = target.closest<HTMLElement>('.reading-pane')
      if (list) {
        if (target.closest('.row-check, .row-star, .list-toolbar, .list-search, .list-selection-bar, .mail-list-more')) return
        if (list.scrollTop > 0) return
        if (isInteractive(event) && !target.closest('.row-main')) return
        kind = 'refresh'
        pane = list
      } else if (reading) {
        const atTop = reading.scrollTop <= 0
        const atBottom = reading.scrollTop + reading.clientHeight >= reading.scrollHeight - 2
        if (!atTop && !atBottom) return
        if (target.closest('.reading-toolbar, .reading-quote-toggle, .reading-note, .reading-back, .reading-recipients')) return
        // Шапка, вложения и тело письма: тянем за любое место, кроме кнопок
        // тулбара. Ссылки и кнопки в теле не блокируют жест, иначе в рассылке
        // не за что потянуть.
        kind = atTop && atBottom ? null : atBottom ? 'next' : 'refresh'
        pane = reading
      } else {
        return
      }
      active = true
      startX = event.touches[0].clientX
      startY = event.touches[0].clientY
      pull = 0
      phase = { kind: null, visible: false, ready: false, hasNext: false }
      setPullHint(null)
    }

    const onMove = (event: TouchEvent) => {
      if (!active || !pane || event.touches.length !== 1) return
      const dx = event.touches[0].clientX - startX
      const dy = event.touches[0].clientY - startY
      if (Math.abs(dx) > Math.abs(dy) && Math.abs(dx) > 12) {
        cancelGesture()
        return
      }
      if (!kind) {
        if (Math.abs(dy) < 6) return
        kind = dy < 0 ? 'next' : 'refresh'
      }
      if (kind === 'refresh' && dy <= 0) {
        cancelGesture()
        return
      }
      if (kind === 'next' && dy >= 0) {
        cancelGesture()
        return
      }
      pull = Math.abs(dy)
      if (pull < 6) return
      if (event.cancelable) event.preventDefault()
      const resisted = pull <= TRIGGER ? pull : TRIGGER + (pull - TRIGGER) * 0.35
      const px = Math.min(resisted, 140)
      applyPull(pane, kind, px)
      const ready = pull >= TRIGGER
      const visible = px > 8
      const hasNext = kind === 'next' ? Boolean(pullRef.current.nextId) : false
      if (ready && !phase.ready && typeof navigator.vibrate === 'function') navigator.vibrate(8)
      setPhase({ kind, visible, ready, hasNext })
    }

    const onEnd = () => {
      if (!active) return
      const activePane = pane
      const activeKind = kind
      const dist = pull
      const armed = dist >= TRIGGER
      active = false
      kind = null
      pane = null
      pull = 0
      if (!activePane || !activeKind || !armed) {
        releasePull(activePane)
        phase = { kind: null, visible: false, ready: false, hasNext: false }
        setPullHint(null)
        return
      }
      if (typeof navigator.vibrate === 'function') navigator.vibrate(12)
      if (activeKind === 'refresh') {
        if (pullBusyRef.current) {
          releasePull(activePane)
          setPullHint(null)
          return
        }
        pullBusyRef.current = true
        activePane.classList.add('is-pulling')
        activePane.style.setProperty('--pull-offset', `${HOLD}px`)
        positionHint(activePane, 'refresh', HOLD)
        phase = { kind: 'refresh', visible: true, ready: true, hasNext: false }
        setPullHint({ kind: 'refresh', visible: true, ready: true, busy: true, hasNext: false })
        Promise.resolve(pullRef.current.refresh(activePane))
          .catch(() => pullRef.current.error())
          .finally(() => {
            pullBusyRef.current = false
            releasePull(activePane)
            setPullHint(null)
          })
        return
      }
      const nextId = pullRef.current.nextId
      if (nextId) {
        setPullHint(null)
        pullRef.current.openNext(nextId, activePane)
      } else {
        releasePull(activePane)
        phase = { kind: null, visible: false, ready: false, hasNext: false }
        setPullHint(null)
      }
    }

    const onCancel = () => {
      if (!active) return
      cancelGesture()
    }

    document.addEventListener('touchstart', onStart, { passive: true })
    document.addEventListener('touchmove', onMove, { passive: false })
    document.addEventListener('touchend', onEnd, { passive: true })
    document.addEventListener('touchcancel', onCancel, { passive: true })
    return () => {
      document.removeEventListener('touchstart', onStart)
      document.removeEventListener('touchmove', onMove)
      document.removeEventListener('touchend', onEnd)
      document.removeEventListener('touchcancel', onCancel)
    }
  }, [])

  let pullHintText = ''
  if (pullHint?.visible) {
    if (pullHint.busy) {
      pullHintText = t('pull.refreshing')
    } else if (pullHint.kind === 'refresh') {
      pullHintText = t(pullHint.ready ? 'pull.release_refresh' : 'pull.refresh')
    } else if (pullHint.ready) {
      pullHintText = t(pullHint.hasNext ? 'pull.release_next' : 'pull.last')
    } else {
      pullHintText = t('pull.next')
    }
  }

  return { pullHint, pullHintRef, pullHintText }
}
