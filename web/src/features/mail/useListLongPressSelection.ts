import { useEffect, useRef } from 'react'
import { isMobileViewport } from '../../lib/viewport'

// Долгое нажатие на строку на мобильном выбирает письмо, а не текст.
// Пока выделение не начато, обычный тап открывает письмо; как только
// выделение есть, тап по строке переключает выбор.
export function useListLongPressSelection(onToggleSelect: (id: number) => void) {
  const toggleSelectRef = useRef(onToggleSelect)
  toggleSelectRef.current = onToggleSelect

  useEffect(() => {
    const LONG_PRESS_MS = 450
    let timer: number | undefined
    let pressRow: HTMLElement | null = null
    let startX = 0
    let startY = 0
    let lastPointerType = ''
    let suppressClick = false
    let suppressTimer: number | undefined

    const stopPress = () => {
      if (timer !== undefined) {
        window.clearTimeout(timer)
        timer = undefined
      }
      if (pressRow) {
        pressRow.classList.remove('is-pressing')
        pressRow = null
      }
    }

    const onPointerDown = (event: PointerEvent) => {
      lastPointerType = event.pointerType
      if (event.pointerType === 'mouse' || !isMobileViewport()) return
      const target = event.target instanceof Element ? event.target : null
      const row = target?.closest<HTMLElement>('.mail-row')
      if (!row || !row.closest('.mail-list-pane')) return
      if (target?.closest('.row-check, .row-star')) return
      stopPress()
      pressRow = row
      startX = event.clientX
      startY = event.clientY
      row.classList.add('is-pressing')
      timer = window.setTimeout(() => {
        timer = undefined
        const activeRow = pressRow
        pressRow = null
        activeRow?.classList.remove('is-pressing')
        const id = Number(activeRow?.getAttribute('data-message-id'))
        if (!activeRow || !Number.isFinite(id)) return
        lastPointerType = 'touch'
        suppressClick = true
        if (suppressTimer !== undefined) window.clearTimeout(suppressTimer)
        suppressTimer = window.setTimeout(() => { suppressClick = false }, 500)
        window.getSelection()?.removeAllRanges()
        toggleSelectRef.current(id)
      }, LONG_PRESS_MS)
    }

    const onPointerMove = (event: PointerEvent) => {
      if (!pressRow) return
      if (Math.abs(event.clientX - startX) > 10 || Math.abs(event.clientY - startY) > 10) stopPress()
    }

    const onPointerUp = () => stopPress()
    const onPointerCancel = () => stopPress()

    // После долгого нажатия браузер всё равно шлёт click: не даём ему открыть письмо.
    const onClickCapture = (event: MouseEvent) => {
      if (!suppressClick) return
      const target = event.target instanceof Element ? event.target : null
      if (!target?.closest('.mail-row')) return
      event.preventDefault()
      event.stopPropagation()
      suppressClick = false
    }

    // На телефоне не показываем контекстное меню строки при долгом нажатии.
    const onContextMenu = (event: MouseEvent) => {
      if (!lastPointerType || lastPointerType === 'mouse' || !isMobileViewport()) return
      const target = event.target instanceof Element ? event.target : null
      if (target?.closest('.mail-row')) event.preventDefault()
    }

    document.addEventListener('pointerdown', onPointerDown, true)
    document.addEventListener('pointermove', onPointerMove, true)
    document.addEventListener('pointerup', onPointerUp, true)
    document.addEventListener('pointercancel', onPointerCancel, true)
    document.addEventListener('click', onClickCapture, true)
    document.addEventListener('contextmenu', onContextMenu, true)
    return () => {
      stopPress()
      if (suppressTimer !== undefined) window.clearTimeout(suppressTimer)
      document.removeEventListener('pointerdown', onPointerDown, true)
      document.removeEventListener('pointermove', onPointerMove, true)
      document.removeEventListener('pointerup', onPointerUp, true)
      document.removeEventListener('pointercancel', onPointerCancel, true)
      document.removeEventListener('click', onClickCapture, true)
      document.removeEventListener('contextmenu', onContextMenu, true)
    }
  }, [])
}
