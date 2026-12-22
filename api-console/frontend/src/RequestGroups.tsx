import { useState } from 'react'
import type { DragEvent, ReactNode } from 'react'
import { Button, Dropdown, Empty } from 'antd'
import { CaretDownOutlined, CaretRightOutlined, HolderOutlined } from '@ant-design/icons'
import type { GroupLayout, RequestSummary } from './types'

export const UNGROUPED = '__ungrouped__'

type DragInfo =
  | { kind: 'item'; id: number }
  | { kind: 'group'; id: string }

type Props = {
  layout: GroupLayout
  byId: Map<number, RequestSummary>
  visible: Set<number> | null // null 表示没有搜索
  searching: boolean
  currentId: number | null
  onSelect: (id: number) => void
  onLayoutChange: (next: GroupLayout) => void
  onRenameGroup: (id: string) => void
  onDeleteGroup: (id: string) => void
  renderItemBody: (item: RequestSummary) => ReactNode
}

function clone(layout: GroupLayout): GroupLayout {
  return { groups: layout.groups.map((g) => ({ ...g, items: [...g.items] })), ungrouped: [...layout.ungrouped] }
}

function listOf(layout: GroupLayout, container: string): number[] {
  if (container === UNGROUPED) return layout.ungrouped
  const g = layout.groups.find((x) => x.id === container)
  return g ? g.items : []
}

function removeItem(layout: GroupLayout, id: number) {
  layout.ungrouped = layout.ungrouped.filter((x) => x !== id)
  for (const g of layout.groups) g.items = g.items.filter((x) => x !== id)
}

/** 把接口 id 移到 container 中 beforeId 之前；beforeId 为 null 时放到末尾。 */
export function moveItem(layout: GroupLayout, id: number, container: string, beforeId: number | null): GroupLayout {
  const next = clone(layout)
  removeItem(next, id)
  const list = listOf(next, container)
  let idx = beforeId == null ? list.length : list.indexOf(beforeId)
  if (idx < 0) idx = list.length
  list.splice(idx, 0, id)
  return next
}

export function moveGroup(layout: GroupLayout, groupId: string, beforeGroupId: string | null): GroupLayout {
  const next = clone(layout)
  const from = next.groups.findIndex((g) => g.id === groupId)
  if (from < 0) return next
  const [g] = next.groups.splice(from, 1)
  let idx = beforeGroupId == null ? next.groups.length : next.groups.findIndex((x) => x.id === beforeGroupId)
  if (idx < 0) idx = next.groups.length
  next.groups.splice(idx, 0, g)
  return next
}

export function containerOf(layout: GroupLayout, id: number): string {
  for (const g of layout.groups) if (g.items.includes(id)) return g.id
  return UNGROUPED
}

export default function RequestGroups(props: Props) {
  const { layout, byId, visible, searching, currentId } = props
  const [drag, setDrag] = useState<DragInfo | null>(null)
  const [over, setOver] = useState<string | null>(null) // 'item-<id>-before' | 'item-<id>-after' | 'box-<container>' | 'group-<id>-before' | 'group-<id>-after'
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({})

  const canDrag = !searching
  const show = (id: number) => byId.has(id) && (visible == null || visible.has(id))

  const endDrag = () => { setDrag(null); setOver(null) }

  const itemDragStart = (e: DragEvent, id: number) => {
    if (!canDrag) { e.preventDefault(); return }
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', 'item:' + id)
    setDrag({ kind: 'item', id })
  }

  const groupDragStart = (e: DragEvent, id: string) => {
    if (!canDrag) { e.preventDefault(); return }
    e.stopPropagation()
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', 'group:' + id)
    setDrag({ kind: 'group', id })
  }

  const itemDragOver = (e: DragEvent, id: number) => {
    if (!drag) return
    e.preventDefault()
    e.stopPropagation()
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
    const after = e.clientY > rect.top + rect.height / 2
    if (drag.kind === 'group') {
      // 分组拖到某个接口上：按该接口所在分组的上下半区决定放前还是放后
      const c = containerOf(layout, id)
      if (c === UNGROUPED) { setOver('ungrouped-zone'); return }
      setOver('group-' + c + (after ? '-after' : '-before'))
      return
    }
    setOver('item-' + id + (after ? '-after' : '-before'))
  }

  const itemDrop = (e: DragEvent, id: number) => {
    if (!drag) return
    e.preventDefault()
    e.stopPropagation()
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
    const after = e.clientY > rect.top + rect.height / 2
    if (drag.kind === 'item') {
      if (drag.id !== id) {
        const container = containerOf(layout, id)
        let beforeId: number | null = id
        if (after) {
          const list = listOf(layout, container).filter((x) => x !== drag.id)
          const i = list.indexOf(id)
          beforeId = i >= 0 && i + 1 < list.length ? list[i + 1] : null
        }
        props.onLayoutChange(moveItem(layout, drag.id, container, beforeId))
      }
    } else {
      const c = containerOf(layout, id)
      if (c !== UNGROUPED && c !== drag.id) {
        const i = layout.groups.findIndex((g) => g.id === c)
        const before = after ? (layout.groups[i + 1]?.id ?? null) : c
        if (before !== drag.id) props.onLayoutChange(moveGroup(layout, drag.id, before))
      }
    }
    endDrag()
  }

  const boxDragOver = (e: DragEvent, container: string) => {
    if (!drag) return
    if (drag.kind === 'group' && container !== UNGROUPED) return
    e.preventDefault()
    e.stopPropagation()
    setOver(container === UNGROUPED ? 'ungrouped-zone' : 'box-' + container)
  }

  const boxDrop = (e: DragEvent, container: string) => {
    if (!drag) return
    e.preventDefault()
    e.stopPropagation()
    if (drag.kind === 'item') props.onLayoutChange(moveItem(layout, drag.id, container, null))
    else if (container === UNGROUPED) props.onLayoutChange(moveGroup(layout, drag.id, null))
    endDrag()
  }

  const groupHeaderDragOver = (e: DragEvent, gid: string) => {
    if (!drag) return
    e.preventDefault()
    e.stopPropagation()
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
    const after = e.clientY > rect.top + rect.height / 2
    if (drag.kind === 'item') { setOver('box-' + gid); return }
    setOver('group-' + gid + (after ? '-after' : '-before'))
  }

  const groupHeaderDrop = (e: DragEvent, gid: string) => {
    if (!drag) return
    e.preventDefault()
    e.stopPropagation()
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
    const after = e.clientY > rect.top + rect.height / 2
    if (drag.kind === 'item') {
      props.onLayoutChange(moveItem(layout, drag.id, gid, null))
    } else if (drag.id !== gid) {
      const i = layout.groups.findIndex((g) => g.id === gid)
      const before = after ? (layout.groups[i + 1]?.id ?? null) : gid
      if (before !== drag.id) props.onLayoutChange(moveGroup(layout, drag.id, before))
    }
    endDrag()
  }

  const moveMenu = (id: number) => {
    const current = containerOf(layout, id)
    const items = [
      ...layout.groups.filter((g) => g.id !== current).map((g) => ({ key: g.id, label: '移到「' + g.name + '」' })),
      ...(current !== UNGROUPED ? [{ key: UNGROUPED, label: '移出分组' }] : []),
    ]
    return items
  }

  const renderItem = (id: number) => {
    const item = byId.get(id)
    if (!item || !show(id)) return null
    const cls = ['postman-item', 'group-api-item']
    if (currentId === id) cls.push('active')
    if (drag?.kind === 'item' && drag.id === id) cls.push('dragging')
    if (over === 'item-' + id + '-before') cls.push('drop-before')
    if (over === 'item-' + id + '-after') cls.push('drop-after')
    const menu = moveMenu(id)
    return (
      <div
        key={'i' + id}
        className={cls.join(' ')}
        data-api-id={id}
        draggable={canDrag}
        onDragStart={(e) => itemDragStart(e, id)}
        onDragEnd={endDrag}
        onDragOver={(e) => itemDragOver(e, id)}
        onDrop={(e) => itemDrop(e, id)}
        onClick={() => props.onSelect(id)}
      >
        {canDrag ? <HolderOutlined className="drag-handle" /> : null}
        <div className="postman-item-body">
          {props.renderItemBody(item)}
          {menu.length ? (
            <div className="postman-item-move" onClick={(e) => e.stopPropagation()}>
              <Dropdown
                trigger={['click']}
                menu={{
                  items: menu,
                  onClick: ({ key }) => props.onLayoutChange(moveItem(layout, id, key, null)),
                }}
              >
                <Button type="link" size="small">移动到分组</Button>
              </Dropdown>
            </div>
          ) : null}
        </div>
      </div>
    )
  }

  const sections: ReactNode[] = []
  let anyVisible = false

  for (const g of layout.groups) {
    const ids = g.items.filter(show)
    if (searching && !ids.length) continue
    anyVisible = anyVisible || ids.length > 0
    const isCollapsed = !searching && !!collapsed[g.id]
    const hcls = ['group-header']
    if (drag?.kind === 'group' && drag.id === g.id) hcls.push('dragging')
    if (over === 'group-' + g.id + '-before') hcls.push('drop-before')
    if (over === 'group-' + g.id + '-after') hcls.push('drop-after')
    if (over === 'box-' + g.id) hcls.push('drop-into')
    sections.push(
      <div key={'g' + g.id} className={'group-block' + (over === 'box-' + g.id ? ' drop-into' : '')} data-group-id={g.id}>
        <div
          className={hcls.join(' ')}
          draggable={canDrag}
          onDragStart={(e) => groupDragStart(e, g.id)}
          onDragEnd={endDrag}
          onDragOver={(e) => groupHeaderDragOver(e, g.id)}
          onDrop={(e) => groupHeaderDrop(e, g.id)}
          onClick={() => setCollapsed((c) => ({ ...c, [g.id]: !c[g.id] }))}
        >
          {canDrag ? <HolderOutlined className="drag-handle" /> : null}
          {isCollapsed ? <CaretRightOutlined /> : <CaretDownOutlined />}
          <span className="group-name" title={g.name}>{g.name}</span>
          <span className="group-count">{ids.length}</span>
          <span className="group-actions" onClick={(e) => e.stopPropagation()}>
            <Button type="link" size="small" onClick={() => props.onRenameGroup(g.id)}>重命名</Button>
            <Button type="link" size="small" danger onClick={() => props.onDeleteGroup(g.id)}>删除</Button>
          </span>
        </div>
        {!isCollapsed ? (
          <div
            className={'group-items' + (over === 'box-' + g.id ? ' drop-into' : '')}
            onDragOver={(e) => boxDragOver(e, g.id)}
            onDrop={(e) => boxDrop(e, g.id)}
          >
            {ids.map(renderItem)}
            {!ids.length ? <div className="group-empty">空分组，可把接口拖进来</div> : null}
          </div>
        ) : null}
      </div>,
    )
  }

  const ungroupedIds = layout.ungrouped.filter(show)
  anyVisible = anyVisible || ungroupedIds.length > 0
  if (!searching || ungroupedIds.length) {
    sections.push(
      <div
        key="ungrouped"
        className={'group-block ungrouped-block' + (over === 'ungrouped-zone' ? ' drop-into' : '')}
        data-group-id={UNGROUPED}
        onDragOver={(e) => boxDragOver(e, UNGROUPED)}
        onDrop={(e) => boxDrop(e, UNGROUPED)}
      >
        {layout.groups.length ? (
          <div className="group-header ungrouped-header">
            <span className="group-name">未分组</span>
            <span className="group-count">{ungroupedIds.length}</span>
          </div>
        ) : null}
        <div className="group-items">
          {ungroupedIds.map(renderItem)}
          {!ungroupedIds.length && layout.groups.length ? <div className="group-empty">没有未分组的接口</div> : null}
        </div>
      </div>,
    )
  }

  if (!anyVisible && searching) {
    return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有匹配的接口" />
  }
  return <div className="group-list" onDragOver={(e) => { if (drag) e.preventDefault() }}>{sections}</div>
}
