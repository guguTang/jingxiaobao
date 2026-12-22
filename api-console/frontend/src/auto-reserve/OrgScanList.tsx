import { useState } from 'react'
import { Alert, Button, Empty, Space, Spin, Table, Tag, Typography } from 'antd'
import { ActivityStateTag, fmtActivityTime, type AutoReserveOrgActivity } from './ActivityListCard'

const { Text } = Typography

export type OrgRow = { orgId: string; orgName: string; nameMatch?: boolean; activityCount?: number; activities?: AutoReserveOrgActivity[] }

function OrgActivities({ list, known }: { list?: AutoReserveOrgActivity[]; known: boolean }) {
  const [showAll, setShowAll] = useState(false)
  if (!list || list.length === 0) {
    return (
      <div style={{ padding: '4px 0 4px 8px' }}>
        <Text type="secondary">{known ? '该园所暂无相关活动' : '暂无该园所的活动数据，点「扫描园所」可获取相关活动'}</Text>
      </div>
    )
  }
  const limit = 8
  const shown = showAll ? list : list.slice(0, limit)
  return (
    <div style={{ padding: '2px 0 2px 8px', display: 'flex', flexDirection: 'column', gap: 6 }}>
      {shown.map((a) => (
        <div key={a.activityId} style={{ display: 'flex', flexWrap: 'wrap', gap: '2px 12px', alignItems: 'baseline', fontSize: 13 }}>
          <Text style={{ flex: '1 1 220px', wordBreak: 'break-word' }}>{a.activityName || a.activityId}</Text>
          <ActivityStateTag state={a.displayState} isWait={a.isWait} />
          <Text type="secondary">报名 {fmtActivityTime(a.registrationStartTime)} ~ {fmtActivityTime(a.registrationEndTime)}</Text>
          {a.userJoinName ? <Text type="secondary">{a.userJoinName}</Text> : null}
        </div>
      ))}
      {list.length > limit ? (
        <Button type="link" size="small" style={{ alignSelf: 'flex-start', paddingInline: 0 }} onClick={() => setShowAll(!showAll)}>
          {showAll ? '收起' : '展开全部 ' + list.length + ' 个活动'}
        </Button>
      ) : null}
    </div>
  )
}

// 扫描园所结果列表：把按关键字和所在区域扫到的园所列出来，勾选要监控的园所。
// 已保存的监控园所如果不在本次扫描结果里，也一起列出，方便取消。
// 每个园所下面展开显示相关活动：扫描结果里带的活动，或监控上一轮保存的按园所分组活动。
export default function OrgScanList({
  scanned,
  scannedOnce,
  selected,
  onChange,
  saving,
  note,
  scanning,
  scanError,
  storedActivities,
  storedScannedAt,
}: {
  scanned: OrgRow[]
  scannedOnce: boolean
  selected: OrgRow[]
  onChange: (next: OrgRow[]) => void
  saving?: boolean
  /** 扫描说明：关键字、翻页数、是否截断 */
  note?: string
  /** 正在扫描：列表显示加载中 */
  scanning?: boolean
  /** 上次扫描失败原因 */
  scanError?: string
  /** 监控快照里按园所分组的相关活动 */
  storedActivities?: Record<string, AutoReserveOrgActivity[]>
  storedScannedAt?: string
}) {
  const selectedIds = new Set((selected || []).map((o) => o.orgId))
  const rows: (OrgRow & { fromScan: boolean })[] = scanned.map((o) => ({ ...o, fromScan: true }))
  const seen = new Set(rows.map((o) => o.orgId))
  for (const o of selected || []) {
    if (!seen.has(o.orgId)) rows.push({ ...o, fromScan: false })
  }
  const activitiesOf = (r: OrgRow): { list?: AutoReserveOrgActivity[]; known: boolean } => {
    if (r.activities) return { list: r.activities, known: true }
    const st = storedActivities?.[r.orgId]
    if (st) return { list: st, known: true }
    return { list: undefined, known: !!storedActivities }
  }
  const withActs = rows.filter((r) => (activitiesOf(r).list || []).length > 0).length

  return (
    <div className="auto-reserve-org-list">
      {scanError && !scanning ? <Alert type="error" showIcon style={{ marginBottom: 8 }} message={'扫描失败：' + scanError} /> : null}
      <Space wrap style={{ marginBottom: 8 }}>
        <Text>
          {scanning ? '正在扫描园所，不填关键字时要翻页取完全部结果，可能需要几秒到十几秒…' : scannedOnce ? '列出 ' + rows.length + ' 个园所' : '还没有扫描，点「扫描园所」列出园所'}
        </Text>
        <Text type="secondary">已选监控 {selectedIds.size} 个{selectedIds.size === 0 ? '（不选则监控该区域下全部园所）' : ''}</Text>
        {rows.length > 0 ? <Text type="secondary">其中 {withActs} 个园所有相关活动，点园所左侧箭头可收起</Text> : null}
        {storedScannedAt ? <Text type="secondary">活动来自监控扫描 {storedScannedAt}</Text> : null}
        {saving ? <Text type="secondary">保存中…</Text> : null}
        {note ? <Text type="secondary">{note}</Text> : null}
      </Space>
      <Spin spinning={!!scanning} tip="正在扫描园所…">
      <Table
        size="small"
        rowKey="orgId"
        dataSource={rows}
        pagination={rows.length > 10 ? { pageSize: 10 } : false}
        scroll={{ x: 'max-content' }}
        locale={{ emptyText: scanning ? <span style={{ display: 'inline-block', minHeight: 40 }} /> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无园所" /> }}
        rowSelection={{
          selectedRowKeys: Array.from(selectedIds),
          onChange: (keys) => {
            const ids = keys.map(String)
            const pool = new Map(rows.map((o) => [o.orgId, o]))
            // 只保存园所编号和名称，不把活动数据写进监控园所
            onChange(ids.map((id) => {
              const o = pool.get(id)
              return { orgId: id, orgName: o?.orgName || id }
            }))
          },
        }}
        expandable={{
          defaultExpandAllRows: true,
          expandedRowRender: (r) => {
            const a = activitiesOf(r)
            return <OrgActivities list={a.list} known={a.known} />
          },
          rowExpandable: () => true,
        }}
        columns={[
          { title: '园所', dataIndex: 'orgName', render: (v, r) => <Text strong>{v || r.orgId}</Text> },
          {
            title: '相关活动',
            width: 90,
            render: (_, r) => {
              const a = activitiesOf(r)
              if (!a.list) return <Text type="secondary">—</Text>
              const open = a.list.filter((x) => x.displayState === 'open').length
              return (
                <Space size={4}>
                  <span>{a.list.length}</span>
                  {open > 0 ? <Tag color="green" style={{ marginInlineEnd: 0 }}>可约 {open}</Tag> : null}
                </Space>
              )
            },
          },
          {
            title: '匹配',
            width: 120,
            render: (_, r) => (!r.fromScan ? null : r.nameMatch === false ? <Tag color="orange">仅活动名匹配</Tag> : r.nameMatch === true ? <Tag color="blue">园所名匹配</Tag> : null),
          },
          {
            title: '来源',
            width: 150,
            render: (_, r) => (r.fromScan ? (r.nameMatch === undefined && !r.activities ? <Tag color="blue">已保存监控</Tag> : <Tag>本次扫描</Tag>) : <Tag color="default">已保存，未在本次结果中</Tag>),
          },
          {
            title: '监控',
            width: 80,
            render: (_, r) => (selectedIds.has(r.orgId) ? <Tag color="blue">监控中</Tag> : <Text type="secondary">未选</Text>),
          },
        ]}
      />
      </Spin>
      {selectedIds.size > 0 ? (
        <Button size="small" style={{ marginTop: 8 }} onClick={() => onChange([])}>清空已选园所</Button>
      ) : null}
    </div>
  )
}
