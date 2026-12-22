import { useCallback, useEffect, useState } from 'react'
import { Button, Empty, Space, Spin, Tag, Typography } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import { api } from '../api'

const { Text } = Typography

export type AutoReserveActivityItem = {
  activityId: string
  activityName: string
  orgId: string
  orgName: string
  activityStatus?: string
  activityStatusName?: string
  isWait?: number
  isWaitName?: string
  userJoin?: number
  userJoinName?: string
  registrationStartTime?: number
  registrationEndTime?: number
  startTime?: number
  displayState: 'open' | 'upcoming' | string
  opensInMinutes?: number
  processed?: boolean
  /** 熔断暂停/停止时的提示文字 */
  breaker?: string
}

export type AutoReserveOrgActivity = {
  activityId: string
  activityName: string
  activityStatus?: string
  activityStatusName?: string
  isWait?: number
  userJoin?: number
  userJoinName?: string
  registrationStartTime?: number
  registrationEndTime?: number
  startTime?: number
  displayState: 'open' | 'upcoming' | 'waiting' | 'closed' | string
}

export type AutoReserveActivitySnapshot = {
  scannedAt?: string
  upcomingWindowHours?: number
  rowCount?: number
  items: AutoReserveActivityItem[]
  /** 按园所分组的相关活动（监控每轮扫描后由后端写入） */
  orgActivities?: Record<string, AutoReserveOrgActivity[]>
}

export function fmtActivityTime(ms?: number) {
  if (!ms) return '-'
  const d = new Date(ms)
  const p = (n: number) => String(n).padStart(2, '0')
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes())
}

export function fmtOpensIn(mins?: number) {
  if (mins == null) return ''
  if (mins < 60) return mins + ' 分钟后'
  const h = Math.floor(mins / 60)
  const m = mins % 60
  if (h < 24) return h + ' 小时' + (m ? ' ' + m + ' 分钟' : '') + '后'
  const dd = Math.floor(h / 24)
  return dd + ' 天' + (h % 24 ? ' ' + (h % 24) + ' 小时' : '') + '后'
}

function opensInFrom(ms?: number) {
  if (!ms) return undefined
  const diff = ms - Date.now()
  if (diff <= 0) return undefined
  return Math.ceil(diff / 60000)
}

export function ActivityStateTag({ state, opensInMinutes, isWait }: { state: string; opensInMinutes?: number; isWait?: number }) {
  if (state === 'open') return <Tag color="green" style={{ marginInlineEnd: 0 }}>可预约{isWait === 1 ? '（候补）' : ''}</Tag>
  if (state === 'upcoming') return <Tag color="gold" style={{ marginInlineEnd: 0 }}>即将开放{opensInMinutes != null ? ' · ' + fmtOpensIn(opensInMinutes) : ''}</Tag>
  if (state === 'waiting') return <Tag style={{ marginInlineEnd: 0 }}>报名未开始</Tag>
  if (state === 'closed') return <Tag style={{ marginInlineEnd: 0, color: '#8c8c8c' }}>报名已结束或已开始</Tag>
  return null
}

// 活动列表：每一轮监控扫描后由后端刷新，这里定时读取最新快照。只展示，不报名。
// 每条活动用一张卡片纵向排列：活动名、园所、状态和时间都能完整看到，不依赖横向滚动的宽表格。
export default function ActivityListCard({ jobId, refreshKey }: { jobId: number; refreshKey?: number }) {
  const [snap, setSnap] = useState<AutoReserveActivitySnapshot>({ items: [] })
  const [hours, setHours] = useState<number>(24)
  const [busy, setBusy] = useState(false)
  const [loaded, setLoaded] = useState(false)

  const load = useCallback(async () => {
    if (!jobId) return
    try {
      const d = await api.autoReserveJobActivities(jobId)
      setSnap(d.snapshot || { items: [] })
      if (typeof d.upcomingWindowHours === 'number') setHours(d.upcomingWindowHours)
    } catch { /* 忽略 */ } finally {
      setLoaded(true)
    }
  }, [jobId])

  useEffect(() => {
    load()
    const t = window.setInterval(load, 8000)
    return () => window.clearInterval(t)
  }, [load, refreshKey])

  const refresh = async () => {
    if (!jobId) return
    setBusy(true)
    try {
      const d = await api.autoReserveJobActivitiesRefresh(jobId)
      setSnap(d.snapshot || { items: [] })
      if (typeof d.upcomingWindowHours === 'number') setHours(d.upcomingWindowHours)
    } finally {
      setBusy(false)
    }
  }

  const items = snap.items || []
  const openCount = items.filter((i) => i.displayState === 'open').length
  return (
    <div className="auto-reserve-activity-list">
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center', justifyContent: 'space-between', marginBottom: 12 }}>
        <Space wrap size={[8, 4]}>
          <Text strong style={{ fontSize: 15 }}>活动列表</Text>
          <Tag color="green" style={{ marginInlineEnd: 0 }}>可预约 {openCount}</Tag>
          <Tag color="gold" style={{ marginInlineEnd: 0 }}>即将开放 {items.length - openCount}</Tag>
          <Text type="secondary">
            {snap.scannedAt ? '上次扫描 ' + snap.scannedAt : '还没有扫描'}
            {' · 显示范围：当前可预约，以及 ' + hours + ' 小时内开始报名的活动'}
          </Text>
        </Space>
        <Button size="small" icon={<ReloadOutlined />} loading={busy} onClick={refresh}>只刷新列表</Button>
      </div>
      <Spin spinning={!loaded || busy}>
        {items.length === 0 ? (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={snap.scannedAt ? '本轮没有符合显示范围的活动' : '监控每轮扫描后刷新；也可以点「只刷新列表」'}
          />
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {items.map((r) => (
              <div
                key={r.activityId}
                className="auto-reserve-activity-item"
                style={{ border: '1px solid #e6eaf2', borderRadius: 8, padding: '10px 12px', background: '#fff' }}
              >
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'flex-start', justifyContent: 'space-between' }}>
                  <Text strong style={{ fontSize: 14, wordBreak: 'break-word', flex: '1 1 240px' }}>{r.activityName || r.activityId}</Text>
                  <Space size={4} wrap>
                    <ActivityStateTag
                      state={r.displayState}
                      opensInMinutes={r.displayState === 'upcoming' ? (r.opensInMinutes ?? opensInFrom(r.registrationStartTime)) : undefined}
                      isWait={r.isWait}
                    />
                    {r.processed ? <Tag style={{ marginInlineEnd: 0 }}>已处理</Tag> : null}
                    {!r.processed && r.breaker ? <Tag color="orange" style={{ marginInlineEnd: 0 }}>{r.breaker}</Tag> : null}
                  </Space>
                </div>
                <div style={{ marginTop: 4 }}>
                  <Text type="secondary">园所：</Text>
                  <Text>{r.orgName || r.orgId}</Text>
                </div>
                <div style={{ marginTop: 6, display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(210px, 1fr))', gap: '2px 16px', fontSize: 13 }}>
                  <div><Text type="secondary">报名开始：</Text>{fmtActivityTime(r.registrationStartTime)}</div>
                  <div><Text type="secondary">报名结束：</Text>{fmtActivityTime(r.registrationEndTime)}</div>
                  <div><Text type="secondary">活动开始：</Text>{fmtActivityTime(r.startTime)}</div>
                  <div><Text type="secondary">活动状态：</Text>{r.activityStatusName || '-'}</div>
                  <div><Text type="secondary">我的参与：</Text>{r.userJoinName || (r.userJoin ? '已参与' : '-')}</div>
                </div>
              </div>
            ))}
          </div>
        )}
      </Spin>
    </div>
  )
}
