import { useEffect, useState } from 'react'
import { useI18n } from '../../i18n'
import type { Account, Folder, Label, MessageSummary } from '../../lib/api'
import { groupFoldersByAccount } from '../../lib/folders'
import { labelDisplayName, userLabels } from '../../lib/labels'
import { labelColorProps } from '../../lib/colors'
import type { IconName } from '../../components/icons'

interface UseBulkActionsOptions {
  messages: MessageSummary[]
  selectedIds: ReadonlySet<number>
  labels: Label[]
  folders: Folder[]
  accounts: ReadonlyMap<number, Account>
  junkFolder: boolean
  draftsFolder: boolean
  title: string
  onBulkAction: (action: string, folderId?: number) => void
}

// Всё, что относится к массовому выбору: подписи и иконки кнопок, меню меток
// и папок, закрытие меню по клику вне/Escape и обработчики для шаблона.
export function useBulkActions({
  messages,
  selectedIds,
  labels,
  folders,
  accounts,
  junkFolder,
  draftsFolder,
  title,
  onBulkAction
}: UseBulkActionsOptions) {
  const { t } = useI18n()
  const [moveOpen, setMoveOpen] = useState(false)
  const [labelOpen, setLabelOpen] = useState(false)

  const allSelected = messages.length > 0 && selectedIds.size === messages.length
  const selectedCount = selectedIds.size
  const hasSelection = selectedCount > 0
  const selectedMessages = hasSelection ? messages.filter((item) => selectedIds.has(item.id)) : []

  useEffect(() => {
    if (!hasSelection) {
      setLabelOpen(false)
      setMoveOpen(false)
    }
  }, [hasSelection])

  // Меню перемещения и меток закрываются по клику вне, Escape, смене папки,
  // изменению выбора и после действия.
  useEffect(() => {
    setMoveOpen(false)
    setLabelOpen(false)
  }, [selectedIds, title])

  useEffect(() => {
    if (!moveOpen) return
    const onPointer = (event: PointerEvent) => {
      // Меню два: в шапке (десктоп) и в липкой панели (мобильный).
      // Проверяем именно то, внутри которого оказался клик, иначе первый
      // скрытый элемент закрывает видимое меню до click и тап уходит в строку.
      const target = event.target instanceof Element ? event.target : null
      if (!target?.closest('[data-menu="move"]')) setMoveOpen(false)
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      event.stopPropagation()
      setMoveOpen(false)
    }
    document.addEventListener('pointerdown', onPointer, true)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onPointer, true)
      document.removeEventListener('keydown', onKey)
    }
  }, [moveOpen])

  useEffect(() => {
    if (!labelOpen) return
    const onPointer = (event: PointerEvent) => {
      const target = event.target instanceof Element ? event.target : null
      if (!target?.closest('[data-menu="labels"]')) setLabelOpen(false)
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      event.stopPropagation()
      setLabelOpen(false)
    }
    document.addEventListener('pointerdown', onPointer, true)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onPointer, true)
      document.removeEventListener('keydown', onKey)
    }
  }, [labelOpen])

  const selectedText = t('bulk.selected', { count: selectedCount })
  // Одна кнопка удаления: правило «в Корзину или навсегда» решает бэкенд по
  // роли папки каждого письма.
  const deleteTitle = t('actions.delete')
  // Состояния выбора: «Выбрать все» → «Выбрано: N». Клик при пустом или
  // частичном выборе выбирает все загруженные письма; когда выбраны все
  // (галочка стоит), клик снимает выбор. Частичный выбор показываем
  // прочерком в галочке.
  const selectLabel = hasSelection ? selectedText : t('bulk.select_all')
  const selectTitle = allSelected ? t('bulk.clear') : t('bulk.select_all')
  const selectBoxClass = allSelected ? 'is-checked' : hasSelection ? 'is-partial' : ''
  const hasUnreadSelected = selectedMessages.some((item) => !item.seen)
  const hasUnflaggedSelected = selectedMessages.some((item) => !item.flagged)
  const readAction = hasUnreadSelected ? 'mark_read' : 'mark_unread'
  const readTitle = t(hasSelection && !hasUnreadSelected ? 'actions.mark_unread' : 'actions.mark_read')
  // Иконка показывает действие: открытый конверт — пометить прочитанным,
  // закрытый — пометить непрочитанным.
  const readIcon: IconName = hasSelection && !hasUnreadSelected ? 'mail' : 'mail-open'
  const favAction = hasUnflaggedSelected ? 'star' : 'unstar'
  const favTitle = t(hasSelection && !hasUnflaggedSelected ? 'actions.unstar' : 'actions.star')
  // Звезда показывает действие: жёлтая залитая — добавить в избранное,
  // пустая — убрать из избранного.
  const favFilled = hasSelection && hasUnflaggedSelected
  // В черновиках вместо «Ответить» — «Отправить»: выбранный черновик уходит
  // в отправку. В спаме кнопки спама нет (её скрывает шаблон/панель).
  const replyTitle = t(draftsFolder ? 'actions.send' : 'read.reply')
  const replyIcon: IconName = draftsFolder ? 'send' : 'reply'
  const isDrafts = draftsFolder
  const notSingleSelection = selectedCount !== 1
  const labelTitle = t('bulk.labels')
  const spamAction = junkFolder ? 'not_spam' : 'spam'
  const spamTitle = t(junkFolder ? 'actions.not_spam' : 'actions.spam')
  const spamIcon: IconName = junkFolder ? 'inbox' : 'alert'
  const moveGroups = groupFoldersByAccount(Array.from(accounts.values()), folders, t)
  const allSelectedHaveLabel = (labelID: number) =>
    selectedCount > 0 && selectedMessages.every((message) => message.labels.some((label) => label.id === labelID))
  // В массовом выборе все метки, включая «В ожидании» и «Ошибка».
  const pickerLabels = userLabels(labels)
  const labelItems = pickerLabels.map((label) => {
    const color = labelColorProps(label.color)
    return {
      id: label.id,
      name: labelDisplayName(label, t),
      colorClass: color.className,
      colorStyle: color.style,
      checked: allSelectedHaveLabel(label.id)
    }
  })
  const labelsEmpty = labelItems.length === 0

  const toggleLabels = () => {
    setMoveOpen(false)
    setLabelOpen((open) => !open)
  }

  const chooseLabel = (labelID: number) => {
    const label = labels.find((item) => item.id === labelID)
    if (!label) return
    const remove = allSelectedHaveLabel(labelID)
    setLabelOpen(false)
    onBulkAction(remove ? 'label_remove' : 'label_add', labelID)
  }

  const toggleMove = () => {
    setLabelOpen(false)
    setMoveOpen((open) => !open)
  }

  const moveTo = (folderId: number) => {
    setMoveOpen(false)
    onBulkAction('move', folderId)
  }

  return {
    allSelected,
    selectedCount,
    hasSelection,
    selectedMessages,
    selectedText,
    deleteTitle,
    selectLabel,
    selectTitle,
    selectBoxClass,
    readAction,
    readTitle,
    readIcon,
    favAction,
    favTitle,
    favFilled,
    replyTitle,
    replyIcon,
    isDrafts,
    notSingleSelection,
    labelTitle,
    spamAction,
    spamTitle,
    spamIcon,
    moveGroups,
    labelItems,
    labelsEmpty,
    allSelectedHaveLabel,
    moveOpen,
    labelOpen,
    setMoveOpen,
    setLabelOpen,
    toggleLabels,
    chooseLabel,
    toggleMove,
    moveTo
  }
}

export type BulkActionsModel = ReturnType<typeof useBulkActions>
