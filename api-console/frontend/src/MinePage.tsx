import { useCallback, useEffect, useMemo, useState } from 'react'
import { Alert, Avatar, Button, Card, Descriptions, Empty, Segmented, Space, Spin, Table, Tag, Typography, message } from 'antd'
import { ReloadOutlined, UserOutlined } from '@ant-design/icons'
import { api } from './api'
import MyRegistrations from './MyRegistrations'

const { Text } = Typography

type AnyObj = Record<string, any>

type FilterKey = 'all' | 'todo' | 'done' | 'wait'

// 小程序「我的活动」页（subpack/pages/mine/my-activity）的做法：
// 页签 全部活动/待参与/已参与/候补活动，请求 getMyActivities 时分别不传 status、传 status=0、1、2。
const FILTERS: { key: FilterKey; label: string; status?: number }[] = [
  { key: 'all', label: '全部活动' },
  { key: 'todo', label: '待参与', status: 0 },
  { key: 'done', label: '已参与', status: 1 },
  { key: 'wait', label: '候补活动', status: 2 },
]

// 列表项 status 的名称，来自小程序我的活动卡片：{0:"待参与",1:"已参与",3:"未参与",4:"候补协调中",5:"候补失败"}
const ITEM_STATUS: Record<string, { text: string; color: string }> = {
  '0': { text: '待参与', color: 'blue' },
  '1': { text: '已参与', color: 'green' },
  '3': { text: '未参与', color: 'red' },
  '4': { text: '候补协调中', color: 'orange' },
  '5': { text: '候补失败', color: 'red' },
}

function fmtTime(v?: number | string | null) {
  if (v == null || v === '') return '-'
  const n = typeof v === 'string' ? Number(v) : v
  if (!Number.isFinite(n) || n <= 0) return String(v)
  const d = new Date(n)
  if (Number.isNaN(d.getTime())) return String(v)
  const p = (x: number) => String(x).padStart(2, '0')
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes())
}

function fmtDate(v?: number | string | null) {
  const s = fmtTime(v)
  return s === '-' ? s : s.slice(0, 10)
}

function show(v: unknown) {
  if (v == null || v === '') return '-'
  if (typeof v === 'boolean') return v ? '是' : '否'
  return String(v)
}

function bizOf(resp: any): { code?: number; desc?: string } {
  return (resp && resp.status) || {}
}

export default function MinePage({ onOpenAuth, focusRegistrations }: { onOpenAuth?: () => void; focusRegistrations?: boolean }) {
  const [authLabel, setAuthLabel] = useState('')
  const [statusLoading, setStatusLoading] = useState(false)
  const [parentStatus, setParentStatus] = useState<AnyObj | null>(null)
  const [parentStatusMeta, setParentStatusMeta] = useState<{ templateId?: number; error?: string }>({})
  const [parentInfo, setParentInfo] = useState<AnyObj | null>(null)
  const [parentInfoMeta, setParentInfoMeta] = useState<{ templateId?: number; error?: string }>({})

  const [filter, setFilter] = useState<FilterKey>('all')
  const [actsLoading, setActsLoading] = useState(false)
  const [acts, setActs] = useState<AnyObj[]>([])
  const [actsMeta, setActsMeta] = useState<{ templateId?: number; error?: string; desc?: string }>({})
  const [counts, setCounts] = useState<Partial<Record<FilterKey, number>>>({})

  useEffect(() => {
    let alive = true
    api.activityAuthList().then((data) => {
      if (!alive) return
      const cur = data.current || {}
      if (cur.mode === 'profile' && cur.name) {
        const prof = (data.profiles || []).find((x) => x.name === cur.name)
        const hasXDT = prof ? prof.hasXDTAccessToken : cur.hasXDTAccessToken === true
        setAuthLabel(hasXDT ? cur.name + '（含 X-DT-accessToken）' : cur.name)
      } else {
        setAuthLabel('已保存请求中的登录')
      }
    }).catch(() => {
      if (alive) setAuthLabel('读取失败')
    })
    return () => { alive = false }
  }, [])

  const loadUser = useCallback(async () => {
    setStatusLoading(true)
    const [st, info] = await Promise.allSettled([api.mineParentStatus(), api.mineParentInfo()])
    if (st.status === 'fulfilled') {
      const biz = bizOf(st.value.response)
      setParentStatus(st.value.response?.data ?? null)
      setParentStatusMeta({ templateId: st.value.templateId, error: biz.code != null && biz.code !== 200 ? (biz.desc || '业务码 ' + biz.code) : undefined })
    } else {
      setParentStatus(null)
      setParentStatusMeta({ error: st.reason instanceof Error ? st.reason.message : '获取家长状态失败' })
    }
    if (info.status === 'fulfilled') {
      const biz = bizOf(info.value.response)
      setParentInfo(info.value.response?.data ?? null)
      setParentInfoMeta({ templateId: info.value.templateId, error: biz.code != null && biz.code !== 200 ? (biz.desc || '业务码 ' + biz.code) : undefined })
    } else {
      setParentInfo(null)
      setParentInfoMeta({ error: info.reason instanceof Error ? info.reason.message : '获取家长信息失败' })
    }
    setStatusLoading(false)
  }, [])

  const loadActs = useCallback(async (key: FilterKey) => {
    const f = FILTERS.find((x) => x.key === key) || FILTERS[0]
    setActsLoading(true)
    try {
      const data = await api.mineActivities(f.status)
      const resp = data.response || {}
      const biz = bizOf(resp)
      const list: AnyObj[] = Array.isArray(resp.data) ? resp.data : []
      setActs(list)
      setActsMeta({
        templateId: data.templateId,
        desc: biz.desc,
        error: biz.code != null && biz.code !== 200 ? (biz.desc || '业务码 ' + biz.code) : undefined,
      })
      if (biz.code == null || biz.code === 200) setCounts((c) => ({ ...c, [key]: list.length }))
    } catch (e) {
      setActs([])
      setActsMeta({ error: e instanceof Error ? e.message : '我的活动加载失败' })
      message.error(e instanceof Error ? e.message : '我的活动加载失败')
    } finally {
      setActsLoading(false)
    }
  }, [])

  useEffect(() => { loadUser().catch(() => undefined) }, [loadUser])
  useEffect(() => { loadActs(filter).catch(() => undefined) }, [filter, loadActs])

  // #mine-registrations：打开「我的」并定位到「我的报名」
  useEffect(() => {
    if (!focusRegistrations) return
    const t = window.setTimeout(() => {
      document.getElementById('mine-registrations')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
    }, 300)
    return () => window.clearTimeout(t)
  }, [focusRegistrations])

  const babies: AnyObj[] = useMemo(() => (Array.isArray(parentStatus?.allStatus) ? parentStatus!.allStatus : []), [parentStatus])
  const currentBabyId = parentStatus?.currentBabyId

  const region = parentInfo
    ? [parentInfo.provName, parentInfo.cityName, parentInfo.areaName, parentInfo.streetName].filter(Boolean).join(' / ')
    : ''

  return (
    <div className="mine-page">
      <div className="activity-auth-line">
        <Text type="secondary">当前登录身份：</Text>
        <Text>{authLabel}</Text>
        <Button type="link" size="small" onClick={() => onOpenAuth ? onOpenAuth() : (location.hash = 'auth')}>切换</Button>
      </div>

      <Card
        className="mine-card"
        title={<Space size={8}><span>用户信息</span><Text type="secondary" className="mine-src">#{parentStatusMeta.templateId ?? 30} 获取家长状态</Text></Space>}
        extra={<Button icon={<ReloadOutlined />} onClick={() => loadUser()} loading={statusLoading}>刷新</Button>}
      >
        <Spin spinning={statusLoading}>
          {parentStatusMeta.error ? <Alert type="error" showIcon message={'获取家长状态失败：' + parentStatusMeta.error} style={{ marginBottom: 12 }} /> : null}
          <div className="mine-profile">
            <Avatar size={56} src={parentInfo?.avatarUrl || undefined} icon={<UserOutlined />} />
            <div className="mine-profile-main">
              <div className="mine-profile-name">
                <Text strong style={{ fontSize: 16 }}>{show(parentInfo?.nickname)}</Text>
                {parentInfo?.identityName ? <Tag color="blue">{parentInfo.identityName}</Tag> : null}
              </div>
              <Text type="secondary" className="mine-src">家长档案来自 #{parentInfoMeta.templateId ?? 29} 获取家长信息</Text>
            </div>
          </div>
          {parentInfoMeta.error ? <Alert type="warning" showIcon message={'获取家长信息失败：' + parentInfoMeta.error} style={{ margin: '12px 0' }} /> : null}
          {parentInfo ? (
            <Descriptions size="small" column={{ xs: 1, sm: 2, lg: 3 }} bordered className="mine-desc">
              <Descriptions.Item label="昵称 nickname">{show(parentInfo.nickname)}</Descriptions.Item>
              <Descriptions.Item label="身份 identityName">{show(parentInfo.identityName)}{parentInfo.identity ? <Text type="secondary">（{String(parentInfo.identity)}）</Text> : null}</Descriptions.Item>
              <Descriptions.Item label="信用分 creditScore">{show(parentInfo.creditScore)}</Descriptions.Item>
              <Descriptions.Item label="用户 ID userId">{show(parentInfo.userId)}</Descriptions.Item>
              <Descriptions.Item label="资料已完善 perfectedFlag">{show(parentInfo.perfectedFlag)}</Descriptions.Item>
              <Descriptions.Item label="所在地区">{region || '-'}</Descriptions.Item>
              <Descriptions.Item label="详细地址 address" span={3}>{show(parentInfo.address)}</Descriptions.Item>
            </Descriptions>
          ) : null}

          <div className="mine-subtitle">
            <Text strong>家长状态</Text>
            <Text type="secondary" className="mine-src">#{parentStatusMeta.templateId ?? 30} parent/getStatus</Text>
          </div>
          {parentStatus ? (
            <Descriptions size="small" column={{ xs: 1, sm: 2, lg: 3 }} bordered className="mine-desc">
              <Descriptions.Item label="当前宝宝 ID currentBabyId">{show(currentBabyId)}</Descriptions.Item>
              <Descriptions.Item label="有待确认学生 hasPendingStudentConfirm">{show(parentStatus.hasPendingStudentConfirm)}</Descriptions.Item>
              <Descriptions.Item label="待确认学生数 pendingStudentConfirmCount">{show(parentStatus.pendingStudentConfirmCount)}</Descriptions.Item>
            </Descriptions>
          ) : null}
          <Table
            size="small"
            style={{ marginTop: 12 }}
            rowKey={(r) => String(r.babyId)}
            dataSource={babies}
            pagination={false}
            scroll={{ x: 'max-content' }}
            locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有宝宝状态" /> }}
            columns={[
              {
                title: '宝宝',
                render: (_, b) => (
                  <Space size={4}>
                    <span>{show(b.nickname)}</span>
                    {currentBabyId != null && String(b.babyId) === String(currentBabyId) ? <Tag color="blue">当前</Tag> : null}
                  </Space>
                ),
              },
              { title: '宝宝 ID', dataIndex: 'babyId' },
              {
                title: '出生状态',
                render: (_, b) => b.bornFlag === 1 ? <Tag color="green">已出生</Tag> : b.bornFlag === 0 ? <Tag color="orange">孕育中</Tag> : <span>bornFlag {show(b.bornFlag)}</span>,
              },
              { title: '性别', render: (_, b) => b.gender === 1 ? '男' : b.gender === 2 ? '女' : 'gender ' + show(b.gender) },
              { title: '年龄', dataIndex: 'age', render: (v) => show(v) },
              { title: '出生日期', dataIndex: 'birthDate', render: (v) => fmtDate(v) },
              { title: '我的宝宝 myBaby', render: (_, b) => show(b.myBaby) },
              { title: '资料完整 isComplete', render: (_, b) => show(b.isComplete) },
              { title: '绑定人数 bindingCount', dataIndex: 'bindingCount', render: (v) => show(v) },
              { title: '当前用户为主绑定人', render: (_, b) => show(b.currentUserPrimaryBinder) },
              { title: '主绑定人', dataIndex: 'primaryBinderName', render: (v) => show(v) },
              { title: '主绑定人手机号', dataIndex: 'primaryBinderMobile', render: (v) => show(v) },
              { title: '证件号 certificateNumber', dataIndex: 'certificateNumber', render: (v) => show(v) },
              { title: 'parentConfirmStatus', dataIndex: 'parentConfirmStatus', render: (v) => show(v) },
            ]}
          />
        </Spin>
      </Card>

      <Card
        className="mine-card"
        title={<Space size={8}><span>我的活动</span><Text type="secondary" className="mine-src">#{actsMeta.templateId ?? 31} 我的活动</Text></Space>}
        extra={<Button icon={<ReloadOutlined />} onClick={() => loadActs(filter)} loading={actsLoading}>刷新</Button>}
      >
        <div className="mine-filter-bar">
          <Segmented
            value={filter}
            onChange={(v) => setFilter(v as FilterKey)}
            options={FILTERS.map((f) => ({
              value: f.key,
              label: counts[f.key] != null ? f.label + ' ' + counts[f.key] : f.label,
            }))}
          />
          <Text type="secondary">当前显示 {acts.length} 条</Text>
        </div>
        {actsMeta.error ? <Alert type="error" showIcon message={'我的活动加载失败：' + actsMeta.error} style={{ marginBottom: 12 }} /> : null}
        <Spin spinning={actsLoading}>
          <Table
            size="middle"
            rowKey={(r) => String(r.registrationId ?? r.activityId)}
            dataSource={acts}
            pagination={false}
            tableLayout="fixed"
            className="mine-acts-table"
            locale={{ emptyText: '暂无' + (FILTERS.find((f) => f.key === filter)?.label || '活动') }}
            columns={[
              {
                title: '活动',
                width: '24%',
                render: (_, r) => (
                  <Space size={8}>
                    {r.bannerUrl ? <img className="mine-thumb" src={r.bannerUrl} alt="" /> : null}
                    <span className="mine-wrap">{show(r.activityName)}</span>
                  </Space>
                ),
              },
              { title: '园所', dataIndex: 'kindergartenName', width: '20%', render: (v) => <span className="mine-wrap">{show(v)}</span> },
              { title: '活动时间', width: 150, render: (_, r) => <span className="mine-wrap">{fmtTime(r.startTime) + ' ~ ' + fmtTime(r.endTime)}</span> },
              {
                title: '状态',
                width: 100,
                render: (_, r) => {
                  const s = ITEM_STATUS[String(r.status)]
                  return (
                    <Space wrap size={[4, 4]}>
                      {s ? <Tag color={s.color}>{s.text}</Tag> : <Tag>status {show(r.status)}</Tag>}
                      {r.cancelStatus ? <Tag color="red">已取消</Tag> : null}
                    </Space>
                  )
                },
              },
              { title: '候补时间', width: 140, render: (_, r) => r.waitingTime ? fmtTime(r.waitingTime) : '-' },
              { title: '说明', dataIndex: 'failReason', width: '16%', render: (v) => <span className="mine-wrap">{show(v)}</span> },
            ]}
          />
        </Spin>
      </Card>
      <MyRegistrations id="mine-registrations" />
    </div>
  )
}
