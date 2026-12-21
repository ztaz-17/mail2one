import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import type { BulkActionsModel } from './useBulkActions'

interface MessageListBulkActionsProps {
  bulk: BulkActionsModel
  onBulkAction: (action: string, folderId?: number) => void
  onReply: () => void
}

// Запасная React-панель массовых действий, если в теме нет шаблона
// message-list. Шаблонная панель собирается из тех же данных хука.
export function MessageListBulkActions({ bulk, onBulkAction, onReply }: MessageListBulkActionsProps) {
  const { t } = useI18n()
  const {
    hasSelection,
    notSingleSelection,
    replyTitle,
    replyIcon,
    isDrafts,
    readTitle,
    readAction,
    readIcon,
    favTitle,
    favAction,
    favFilled,
    labelTitle,
    labelOpen,
    labelItems,
    labelsEmpty,
    spamTitle,
    spamAction,
    spamIcon,
    moveOpen,
    moveGroups,
    deleteTitle,
    setMoveOpen,
    setLabelOpen,
    toggleLabels,
    chooseLabel,
    toggleMove,
    moveTo
  } = bulk

  return (
    <>
      <button
        type="button"
        className="icon-button"
        title={replyTitle}
        aria-label={replyTitle}
        disabled={notSingleSelection}
        onClick={onReply}
      >
        <Icon name={replyIcon} size={16} />
      </button>
      <button
        type="button"
        className="icon-button"
        title={readTitle}
        aria-label={readTitle}
        disabled={!hasSelection}
        onClick={() => onBulkAction(readAction)}
      >
        <Icon name={readIcon} size={16} />
      </button>
      <button
        type="button"
        className="icon-button"
        title={favTitle}
        aria-label={favTitle}
        disabled={!hasSelection}
        onClick={() => onBulkAction(favAction)}
      >
        <Icon name="star" size={16} filled={favFilled} />
      </button>
      <div className="bulk-label" data-menu="labels">
        <button
          type="button"
          className="icon-button bulk-label-toggle"
          title={labelTitle}
          aria-label={labelTitle}
          aria-expanded={labelOpen}
          disabled={!hasSelection}
          onClick={toggleLabels}
        >
          <Icon name="tag" size={16} />
        </button>
        {labelOpen ? (
          <div className="bulk-label-menu">
            {labelsEmpty ? (
              <div className="bulk-label-empty">{t('labels.empty')}</div>
            ) : (
              labelItems.map((label) => (
                <button
                  key={label.id}
                  type="button"
                  className={'bulk-label-item ' + label.colorClass + (label.checked ? ' is-checked' : '')}
                  style={label.colorStyle}
                  onClick={() => {
                    setLabelOpen(false)
                    chooseLabel(label.id)
                  }}
                >
                  <span className="bulk-label-name">{label.name}</span>
                  {label.checked ? <Icon name="check" size={14} className="bulk-label-check" /> : null}
                </button>
              ))
            )}
          </div>
        ) : null}
      </div>
      <div className="bulk-move" data-menu="move">
        <button
          type="button"
          className="icon-button"
          title={t('bulk.move')}
          aria-label={t('bulk.move')}
          aria-expanded={moveOpen}
          disabled={!hasSelection}
          onClick={toggleMove}
        >
          <Icon name="folder" size={16} />
        </button>
        {moveOpen ? (
          <div className="bulk-move-menu">
            {moveGroups.map((group) => (
              <div key={group.account} className="bulk-move-group">
                <div className="bulk-move-account">{group.account}</div>
                {group.folders.map((folder) => (
                  <button
                    key={folder.id}
                    type="button"
                    className="label-picker-item"
                    onClick={() => {
                      setMoveOpen(false)
                      moveTo(folder.id)
                    }}
                  >
                    <Icon name="folder" size={14} />
                    <span>{folder.name}</span>
                  </button>
                ))}
              </div>
            ))}
          </div>
        ) : null}
      </div>
      {!isDrafts ? (
        <button
          type="button"
          className="icon-button"
          title={spamTitle}
          aria-label={spamTitle}
          disabled={!hasSelection}
          onClick={() => onBulkAction(spamAction)}
        >
          <Icon name={spamIcon} size={16} />
        </button>
      ) : null}
      <button
        type="button"
        className="icon-button"
        title={deleteTitle}
        aria-label={deleteTitle}
        disabled={!hasSelection}
        onClick={() => onBulkAction('delete')}
      >
        <Icon name="trash" size={16} />
      </button>
    </>
  )
}
