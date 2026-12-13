import type { ReactElement } from 'react'
import { Ban } from 'lucide-react'

/** The small icon in a row that hides one operation from the results. */
export function ExcludeButton({ operation, onExclude }: { operation: string; onExclude: (operation: string) => void }): ReactElement {
  return (
    <span
      onClick={(e) => { e.stopPropagation(); onExclude(operation) }}
      title={`Exclude "${operation}" from results`}
      style={{ color: '#4b5563', cursor: 'pointer', flexShrink: 0, lineHeight: 1, display: 'flex' }}
      onMouseEnter={(e) => { (e.currentTarget as HTMLElement).style.color = '#ef4444' }}
      onMouseLeave={(e) => { (e.currentTarget as HTMLElement).style.color = '#4b5563' }}
    >
      <Ban size={12} />
    </span>
  )
}
