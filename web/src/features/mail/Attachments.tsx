import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { absoluteURL, api } from '../../lib/api'
import type { MessageFull } from '../../lib/api'

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(0) + ' KB'
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
}

/** Вложения письма: «Скачать все», карточки, для картинок — превью. */
export function AttachmentCards({ message }: { message: MessageFull }) {
  const { t } = useI18n()
  const downloadable = message.attachments.some((attachment) => !attachment.blocked)
  return (
    <div className="attachment-grid-wrap">
      {downloadable ? (
        <a className="ghost-button attachment-all" href={absoluteURL(api.messageAttachmentsURL(message.id))}>
          <Icon name="download" size={14} />
          {t('read.download_all')}
        </a>
      ) : null}
      <div className="attachment-grid">
        {message.attachments.map((attachment) => {
          if (attachment.blocked) {
            return (
              <div key={attachment.index} className="attachment-card is-blocked">
                <span className="attachment-card-icon" aria-hidden="true">
                  <Icon name="alert" size={17} />
                </span>
                <span className="attachment-card-info">
                  <span className="attachment-card-name">{attachment.filename || attachment.content_type}</span>
                  <span className="attachment-card-size">{formatFileSize(attachment.size)}</span>
                  <span className="attachment-card-blocked">{t('read.attachment_blocked')}</span>
                </span>
              </div>
            )
          }
          const isImage = attachment.content_type.toLowerCase().startsWith('image/')
          return (
            <a
              key={attachment.index}
              className={'attachment-card' + (isImage ? ' is-image' : '')}
              href={absoluteURL(attachment.url)}
              target="_blank"
              rel="noopener noreferrer"
              download={attachment.filename || undefined}
            >
              {isImage ? (
                <span className="attachment-preview">
                  <img src={absoluteURL(attachment.url)} alt={attachment.filename || ''} loading="lazy" />
                </span>
              ) : (
                <span className="attachment-card-icon" aria-hidden="true">
                  <Icon name="file" size={17} />
                </span>
              )}
              <span className="attachment-card-info">
                <span className="attachment-card-name">{attachment.filename || attachment.content_type}</span>
                <span className="attachment-card-size">{formatFileSize(attachment.size)}</span>
              </span>
              <Icon name="download" size={15} className="attachment-card-dl" />
            </a>
          )
        })}
      </div>
    </div>
  )
}
