import { Icon } from '../../components/icons'
import type { FolderGroup } from '../../lib/folders'

interface FolderOptionsProps {
  groups: FolderGroup[]
  onPick: (folderId: number) => void
}

/**
 * Пункты меню перемещения в письме: те же группы по ящикам и тот же
 * порядок папок, что в меню тулбара.
 */
export function FolderOptions({ groups, onPick }: FolderOptionsProps) {
  return (
    <>
      {groups.map((group) => (
        <div className="bulk-move-group" key={group.account}>
          <div className="bulk-move-account">{group.account}</div>
          {group.folders.map((folder) => (
            <button
              key={folder.id}
              type="button"
              className="bulk-move-item"
              onClick={(event) => {
                const details = (event.currentTarget as HTMLElement).closest('details')
                if (details) details.open = false
                onPick(folder.id)
              }}
            >
              <Icon name="folder" size={15} />
              <span className="bulk-move-name">{folder.name}</span>
            </button>
          ))}
        </div>
      ))}
    </>
  )
}
