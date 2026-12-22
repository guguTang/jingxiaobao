import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import {
  Alert, Button, Card, Cascader, Col, DatePicker, Empty, Input, Row, Select, Space, Spin, Switch, Tag, Typography, message,
} from 'antd'
import dayjs from 'dayjs'
import type { Dayjs } from 'dayjs'
import { ReloadOutlined, SearchOutlined } from '@ant-design/icons'
import { api } from './api'
import { fmtTime } from './activityShared'
import ActivityDetailPanels from './ActivityDetailPanels'
import type { ActivityDetailPanelsHandle } from './ActivityDetailPanels'

const { Text } = Typography

// 活动主题：与已保存请求里 activityTheme 的 {key, keyName} 结构一致
const THEME_OPTIONS = [
  { key: 'sport_health', keyName: '运动健康' },
  { key: 'language_expr', keyName: '语言表达' },
  { key: 'cognitive_dev', keyName: '认知发展' },
  { key: 'social_interaction', keyName: '社会交往' },
  { key: 'emotion_feeling', keyName: '情绪情感' },
  { key: 'nutrition_diet', keyName: '营养与喂养' },
  { key: 'life_skill', keyName: '生活与卫生习惯' },
]
// 活动类型：中文名来自小程序代码的类型映射和抓包里的活动类型字典；提交时带 key 和 keyName
const TYPE_OPTIONS = [
  { key: 'parent_child', keyName: '亲子互动游戏' },
  { key: 'independent_play', keyName: '自主游戏活动' },
  { key: 'daily_life_ractical', keyName: '生活与实践体验' },
  { key: 'parent_classroom', keyName: '家长课堂' },
  { key: 'parent_salon', keyName: '家长沙龙' },
]

type RegionNode = { id: number; name: string; latitude?: number; longitude?: number; districts?: RegionNode[] }
type ActivityDTO = {
  activityId?: string | number
  activityName?: string
  activityStatus?: string | number
  activityStatusName?: string
  isWait?: number
  isWaitName?: string
  userJoin?: number
  userJoinName?: string
  timeInRegistrationRange?: number
  registrationStartTime?: number
  registrationEndTime?: number
  startTime?: number
  endTime?: number
  registrationUserCount?: number
  backgroundImage?: string
  address?: string
  activityType?: { key?: string; keyName?: string }[]
  activityTheme?: { key?: string; keyName?: string }[]
  cancelStatus?: number
  cancelStatusName?: string
  achievementId?: string | number | null
}
type SearchRow = {
  id?: string | number
  orgId?: string
  orgName?: string
  mapName?: string
  distance?: number
  latitude?: number
  longitude?: number
  relationId?: string | number
  poiActivityDTO?: ActivityDTO
  categoryList?: { keyName?: string; categoryOneDTOList?: { key?: string; keyName?: string }[] }[]
}
// 活动成果入口：与小程序搜索结果卡片 ActivityCard 一致——有 achievementId 且活动状态为 2（已结束）
function achievementIdOf(row: SearchRow): string {
  const a = row.poiActivityDTO || {}
  const v = a.achievementId || (row as Record<string, any>).achievementId
  return v == null || v === '' || String(v) === '0' ? '' : String(v)
}
function canShowAchievement(row: SearchRow): boolean {
  const a = row.poiActivityDTO || {}
  return !!achievementIdOf(row) && String(a.activityStatus) === '2'
}

function statusTagsFromDto(a?: ActivityDTO | null) {
  if (!a) return [<Tag key="x">无活动信息</Tag>]
  const tags: ReactNode[] = []
  const name = a.activityStatusName || (a.activityStatus == null ? '' : '状态' + a.activityStatus)
  if (name) {
    const color = String(a.activityStatus) === '2' ? 'default' : String(a.activityStatus) === '0' ? 'blue' : 'processing'
    tags.push(<Tag color={color} key="st">{name}</Tag>)
  }
  if (a.isWaitName) tags.push(<Tag color={a.isWait === 1 ? 'orange' : 'default'} key="wait">{a.isWaitName}</Tag>)
  if (a.userJoinName) tags.push(<Tag color={a.userJoin ? 'green' : 'default'} key="join">{a.userJoinName}</Tag>)
  if (a.timeInRegistrationRange === 1) tags.push(<Tag color="cyan" key="reg">报名期内</Tag>)
  if (a.timeInRegistrationRange === 0) tags.push(<Tag key="reg0">不在报名期</Tag>)
  return tags
}


// 周期格式来自已保存请求和返回数据：周一到周日，如 20261221—1227（长破折号）；跨年时结束日期写全年，如 20261228—20270103。
// 9 月底、10 月初这类跨月的周期会被拆开（20260921—0930、20261001—1011），这里按周一生成的整周与返回数据里的普通周期一致。
function cycleValue(monday: Dayjs) {
  const sunday = monday.add(6, 'day')
  const end = sunday.year() === monday.year() ? sunday.format('MMDD') : sunday.format('YYYYMMDD')
  return monday.format('YYYYMMDD') + '—' + end
}

function buildCycleOptions() {
  const today = dayjs().startOf('day')
  const dow = today.day() === 0 ? 7 : today.day()
  const thisMonday = today.subtract(dow - 1, 'day')
  const out: { value: string; label: string }[] = []
  for (let i = -8; i <= 6; i++) {
    const mon = thisMonday.add(i * 7, 'day')
    const sun = mon.add(6, 'day')
    out.push({ value: cycleValue(mon), label: mon.format('MM-DD') + ' ~ ' + sun.format('MM-DD') + '（' + cycleValue(mon) + '）' })
  }
  return out
}

function toCascader(nodes: RegionNode[]): any[] {
  return (nodes || []).map((n) => ({
    value: n.id,
    label: n.name,
    lat: n.latitude,
    lng: n.longitude,
    children: n.districts && n.districts.length ? toCascader(n.districts) : undefined,
  }))
}

export default function ActivityPage({ onOpenAuth }: { onOpenAuth?: () => void }) {
  const [authLabel, setAuthLabel] = useState('')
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
  const [loading, setLoading] = useState(false)
  const [regions, setRegions] = useState<any[]>([])
  const [regionPath, setRegionPath] = useState<number[]>([])
  const [keywords, setKeywords] = useState('')
  const [activityStatus, setActivityStatus] = useState<string[]>([])
  const [registerStatus, setRegisterStatus] = useState<string[]>([])
  const [cycles, setCycles] = useState<string[]>([])
  const [customStart, setCustomStart] = useState<Dayjs | null>(null)
  const [customEnd, setCustomEnd] = useState<Dayjs | null>(null)
  const [availableOnly, setAvailableOnly] = useState(false)
  const cycleOptions = useMemo(() => buildCycleOptions(), [])
  const [activityAge, setActivityAge] = useState<string[]>([])
  const [themes, setThemes] = useState<string[]>([])
  const [types, setTypes] = useState<string[]>([])
  const [rows, setRows] = useState<SearchRow[]>([])
  const [total, setTotal] = useState(0)
  const [pageIndex, setPageIndex] = useState(1)
  const [templateNote, setTemplateNote] = useState('')
  const panelsRef = useRef<ActivityDetailPanelsHandle>(null)
  const openDetail = (activityId: string | number) => panelsRef.current?.openDetail(activityId)
  const openAchievement = (achievementId: string, activityName?: string) => panelsRef.current?.openAchievement(achievementId, activityName)
  const regionOptions = useMemo(() => toCascader(regions as RegionNode[]), [regions])

  const loadRegions = useCallback(async () => {
    try {
      const data = await api.activityRegions()
      const list = data.response?.data || []
      setRegions(list)
    } catch (e) {
      message.error(e instanceof Error ? e.message : '地区加载失败')
    }
  }, [])

  useEffect(() => {
    loadRegions().catch(() => undefined)
    api.activityMeta().then((m) => {
      const s = m.templates?.search
      if (s) setTemplateNote('搜索复用已保存接口 #' + s.id + ' ' + (s.title || ''))
    }).catch(() => undefined)
  }, [loadRegions])

  const selectedRegionMeta = useMemo(() => {
    // path: prov / city-or-district layers depending on tree shape (北京市 -> 市直属 -> 海淀区)
    const find = (nodes: any[], path: number[], depth = 0): any => {
      if (!path.length) return null
      const hit = (nodes || []).find((n) => n.value === path[depth])
      if (!hit) return null
      if (depth === path.length - 1) return hit
      return find(hit.children || [], path, depth + 1)
    }
    return find(regionOptions, regionPath)
  }, [regionOptions, regionPath])

  const doSearch = async (page = 1) => {
    setLoading(true)
    setPageIndex(page)
    try {
      const body: Record<string, unknown> = {
        keywords,
        activityStatus,
        activityRegisterStatus: registerStatus,
        activityAge,
        // 主题和类型：不选时显式传空数组，表示不限
        activityTheme: THEME_OPTIONS.filter((o) => themes.includes(o.key)).map((o) => ({ key: o.key, keyName: o.keyName })),
        activityType: TYPE_OPTIONS.filter((o) => types.includes(o.key)).map((o) => ({ key: o.key, keyName: o.keyName })),
        // 不选周期时传空数组表示不限；否则模板里保存的 4 个周期会一直生效
        activityCycles: cycles,
        availableOnly,
        pageIndex: page,
        pageSize: 50,
      }
      // 自定义时间：接口接受 startTime / endTime 毫秒时间戳。开始取当天 00:00:00，结束取当天 23:59:59.999
      if (customStart) body.startTime = customStart.startOf('day').valueOf()
      if (customEnd) body.endTime = customEnd.endOf('day').valueOf()
      if (regionPath.length >= 1) body.pcode = regionPath[0]
      if (regionPath.length >= 2) body.citycode = regionPath[1]
      if (regionPath.length >= 3) body.adcode = regionPath[2]
      if (selectedRegionMeta?.lat != null) body.latitude = selectedRegionMeta.lat
      if (selectedRegionMeta?.lng != null) body.longitude = selectedRegionMeta.lng
      const data = await api.activitySearch(body)
      const resp = data.response || {}
      const list = resp.data?.rows || []
      setRows(list)
      setTotal(resp.data?.total || list.length)
      setTemplateNote('搜索复用已保存接口 #' + data.templateId + ' · HTTP ' + data.httpStatus)
    } catch (e) {
      message.error(e instanceof Error ? e.message : '搜索失败')
    } finally {
      setLoading(false)
    }
  }


  const searchFilters = (
    <Card size="small" className="activity-filter-card">
      <Space wrap style={{ width: '100%' }} size={[8, 8]}>
        <Input
          allowClear
          style={{ width: 220 }}
          placeholder="关键字（活动或机构名）"
          value={keywords}
          onChange={(e) => setKeywords(e.target.value)}
          onPressEnter={() => doSearch(1)}
        />
        <Cascader
          style={{ width: 280 }}
          options={regionOptions}
          value={regionPath}
          onChange={(v) => setRegionPath((v as number[]) || [])}
          placeholder="地区（省 / 市 / 区）"
          changeOnSelect
          showSearch
        />
        <Select
          mode="multiple"
          allowClear
          style={{ width: 200 }}
          placeholder="报名状态"
          value={registerStatus}
          onChange={setRegisterStatus}
          options={[
            { value: '0', label: '未开始' },
            { value: '1', label: '进行中' },
            { value: '2', label: '已结束' },
          ]}
        />
        <Select
          mode="multiple"
          allowClear
          style={{ width: 220 }}
          placeholder="活动状态"
          value={activityStatus}
          onChange={setActivityStatus}
          options={[
            { value: '0', label: '未开始' },
            { value: '1', label: '进行中' },
            { value: '2', label: '已结束' },
            { value: '13', label: '已取消' },
          ]}
        />
        <Select
          mode="multiple"
          allowClear
          style={{ width: 220 }}
          placeholder="主题（可多选，不选为不限）"
          value={themes}
          onChange={setThemes}
          options={THEME_OPTIONS.map((o) => ({ value: o.key, label: o.keyName }))}
          maxTagCount="responsive"
        />
        <Select
          mode="multiple"
          allowClear
          style={{ width: 220 }}
          placeholder="活动类型（可多选，不选为不限）"
          value={types}
          onChange={setTypes}
          options={TYPE_OPTIONS.map((o) => ({ value: o.key, label: o.keyName }))}
          maxTagCount="responsive"
        />
        <Select
          mode="multiple"
          allowClear
          style={{ width: 160 }}
          placeholder="年龄段"
          value={activityAge}
          onChange={setActivityAge}
          options={[
            { value: '0', label: '0-1' },
            { value: '1', label: '0-2' },
            { value: '2', label: '0-3' },
            { value: '3', label: '1-2' },
            { value: '4', label: '1-3' },
            { value: '5', label: '2-3' },
          ]}
        />
        <Select
          mode="multiple"
          allowClear
          style={{ minWidth: 300, maxWidth: 520 }}
          placeholder="时间周期（可多选，不选为不限）"
          value={cycles}
          onChange={setCycles}
          options={cycleOptions}
          maxTagCount="responsive"
        />
        <Space size={4}>
          <Text type="secondary">自定义时间</Text>
          <DatePicker placeholder="开始时间" value={customStart} onChange={(v) => setCustomStart(v)} allowClear />
          <Text type="secondary">至</Text>
          <DatePicker placeholder="结束时间" value={customEnd} onChange={(v) => setCustomEnd(v)} allowClear />
        </Space>
        <Space>
          <Text type="secondary">只看可报名</Text>
          <Switch checked={availableOnly} onChange={setAvailableOnly} />
        </Space>
        <Button type="primary" icon={<SearchOutlined />} loading={loading} onClick={() => doSearch(1)}>搜索</Button>
        <Button icon={<ReloadOutlined />} onClick={() => { setKeywords(''); setRegionPath([]); setActivityStatus([]); setRegisterStatus([]); setActivityAge([]); setThemes([]); setTypes([]); setCycles([]); setCustomStart(null); setCustomEnd(null); setAvailableOnly(false) }}>重置</Button>
      </Space>
      {templateNote ? <div style={{ marginTop: 8 }}><Text type="secondary">{templateNote}</Text></div> : null}
    </Card>
  )

  const resultCards = (
    <Spin spinning={loading}>
      {!rows.length && !loading ? <Empty description="还没有结果，调整条件后点搜索" /> : (
        <Row gutter={[12, 12]}>
          {rows.map((row) => {
            const a = row.poiActivityDTO || {}
            const id = a.activityId || row.relationId || row.id
            return (
              <Col xs={24} md={12} xl={8} key={String(id) + '-' + String(row.orgId || '')}>
                <Card
                  size="small"
                  hoverable
                  className="activity-card"
                  cover={a.backgroundImage ? <div className="activity-cover"><img src={a.backgroundImage} alt={a.activityName || '活动封面'} loading="lazy" /></div> : undefined}
                  onClick={() => id != null && openDetail(id)}
                >
                  <Space direction="vertical" size={6} style={{ width: '100%' }}>
                    <Text strong>{a.activityName || row.mapName || '未命名活动'}</Text>
                    <Text type="secondary">{row.orgName || '-'}</Text>
                    <Space wrap size={[4, 4]}>{statusTagsFromDto(a)}</Space>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      {fmtTime(a.startTime)} ~ {fmtTime(a.endTime)}
                      {row.distance != null ? ' · ' + Math.round(row.distance) + ' m' : ''}
                    </Text>
                    <Text type="secondary" style={{ fontSize: 12 }}>报名人数 {a.registrationUserCount ?? '-'}</Text>
                    {canShowAchievement(row) ? (
                      <div>
                        <Button
                          size="small"
                          onClick={(e) => {
                            e.stopPropagation()
                            openAchievement(achievementIdOf(row), a.activityName)
                          }}
                        >活动成果</Button>
                      </div>
                    ) : null}
                  </Space>
                </Card>
              </Col>
            )
          })}
        </Row>
      )}
      {total > 0 ? (
        <div style={{ marginTop: 12, textAlign: 'right' }}>
          <Space>
            <Text type="secondary">共 {total} 条</Text>
            <Button disabled={pageIndex <= 1 || loading} onClick={() => doSearch(pageIndex - 1)}>上一页</Button>
            <Text>第 {pageIndex} 页</Text>
            <Button disabled={loading || rows.length === 0 || pageIndex * 50 >= total} onClick={() => doSearch(pageIndex + 1)}>下一页</Button>
          </Space>
        </div>
      ) : null}
    </Spin>
  )

  return (
    <div className="activity-page">
      <div className="activity-auth-line">
        <Text type="secondary">当前登录身份：</Text>
        <Text>{authLabel}</Text>
        <Button type="link" size="small" onClick={() => onOpenAuth ? onOpenAuth() : (location.hash = 'auth')}>切换</Button>
      </div>
      <Alert
        type="info"
        showIcon
        style={{ marginBottom: 12 }}
        message="报名和取消报名会改真实数据，操作前会再次确认。"
      />
      <Space direction="vertical" size={12} style={{ width: '100%' }}>
        {searchFilters}
        {resultCards}
      </Space>

      <ActivityDetailPanels ref={panelsRef} />
    </div>
  )
}

