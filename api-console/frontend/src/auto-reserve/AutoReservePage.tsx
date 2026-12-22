import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Alert, Button, Card, Cascader, Drawer, Form, Input, InputNumber, Popconfirm, Select, Space, Switch, Table, Tabs, Tag, Typography, Upload, message,
} from 'antd'
import { PlusOutlined, ReloadOutlined, PlayCircleOutlined, PauseCircleOutlined, EditOutlined, ThunderboltOutlined, UploadOutlined, DeleteOutlined, ClearOutlined } from '@ant-design/icons'
import { api } from '../api'
import type { AutoReserveJob, AutoReserveLog, AutoReserveMonitor, AutoReserveOrg } from './types'
import OrgScanList from './OrgScanList'
import ActivityListCard, { type AutoReserveOrgActivity } from './ActivityListCard'

const { Text, Title } = Typography

type RegionNode = { id: number; name: string; districts?: RegionNode[] }
type RegionOption = { value: number; label: string; children?: RegionOption[] }

function toRegionOptions(nodes: RegionNode[]): RegionOption[] {
  return (nodes || []).map((n) => ({
    value: n.id,
    label: n.name,
    children: n.districts && n.districts.length ? toRegionOptions(n.districts) : undefined,
  }))
}

function regionLabelsOf(options: RegionOption[], path: (number | string)[]): string[] {
  const labels: string[] = []
  let level: RegionOption[] | undefined = options
  for (const v of path || []) {
    const hit: RegionOption | undefined = (level || []).find((o) => String(o.value) === String(v))
    if (!hit) break
    labels.push(hit.label)
    level = hit.children
  }
  return labels
}

function maskPhone(p?: string) {
  const s = String(p || '')
  if (s.length < 7) return s ? '****' : ''
  return s.slice(0, 3) + '****' + s.slice(-4)
}
function maskAddr(a?: string) {
  const s = String(a || '')
  if (!s) return ''
  if ([...s].length <= 4) return '****'
  const r = [...s]
  return r.slice(0, 2).join('') + '****' + r.slice(-2).join('')
}

const emptyJob = (account = ''): Partial<AutoReserveJob> => ({
  name: account ? account + ' 的预约' : '新预约任务',
  accountName: account,
  enabled: false,
  dryRun: true,
  intervalSeconds: 60,
  regionPath: [],
  regionLabels: [],
  orgs: [],
  contactName: '',
  parentIdentityList: [],
  contactPhone: '',
  address: '',
  district: '',
})

export default function AutoReservePage() {
  const [loading, setLoading] = useState(true)
  const [profiles, setProfiles] = useState<{ name: string; note?: string }[]>([])
  const [accountTab, setAccountTab] = useState<string>('__all__')
  const [jobs, setJobs] = useState<AutoReserveJob[]>([])
  const [monitors, setMonitors] = useState<Record<number, AutoReserveMonitor>>({})
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editing, setEditing] = useState<Partial<AutoReserveJob> | null>(null)
  const [saving, setSaving] = useState(false)
  const [logs, setLogs] = useState<AutoReserveLog[]>([])
  const [logsTotal, setLogsTotal] = useState(0)
  const [logsLoading, setLogsLoading] = useState(false)
  const [identities, setIdentities] = useState<{ name: string; code: string }[]>([])
  const [regionOptions, setRegionOptions] = useState<RegionOption[]>([])
  const [orgChoices, setOrgChoices] = useState<AutoReserveOrg[]>([])
  const [orgScannedOnce, setOrgScannedOnce] = useState(false)
  const [orgScanNote, setOrgScanNote] = useState('')
  const [orgScanning, setOrgScanning] = useState(false)
  const [orgKeyword, setOrgKeyword] = useState('')
  // 相关活动：storedOrgActs 来自该任务监控快照（按园所分组），scanOrgActs 来自本次扫描园所
  const [storedOrgActs, setStoredOrgActs] = useState<Record<string, AutoReserveOrgActivity[]> | undefined>(undefined)
  const [storedActsAt, setStoredActsAt] = useState('')
  const [scanOrgActs, setScanOrgActs] = useState<Record<string, AutoReserveOrgActivity[]>>({})
  const [activityRefreshKey, setActivityRefreshKey] = useState(0)
  const [sigUrl, setSigUrl] = useState('')
  const [drawerTab, setDrawerTab] = useState('basic')
  const [signatureTouched, setSignatureTouched] = useState(false)
  const accountChangeSeq = useRef(0)
  const [missing, setMissing] = useState<string[]>([])

  const load = useCallback(async () => {
    const account = accountTab === '__all__' ? undefined : accountTab
    const [ov, pf] = await Promise.all([
      api.autoReserveOverview(account),
      api.autoReserveProfiles(),
    ])
    setJobs(ov.jobs || [])
    const mm: Record<number, AutoReserveMonitor> = {}
    for (const m of ov.monitors || []) {
      if (m.jobId != null) mm[m.jobId] = m
    }
    setMonitors(mm)
    setProfiles(pf.profiles || [])
  }, [accountTab])

  useEffect(() => {
    (async () => {
      setLoading(true)
      try {
        const [reg, ids] = await Promise.all([
          api.activityRegions().catch(() => null),
          api.activityIdentities().catch(() => null),
        ])
        if (reg?.response?.data) setRegionOptions(toRegionOptions(reg.response.data))
        if (Array.isArray(ids?.response?.data)) setIdentities(ids!.response.data)
        await load()
      } catch (e) {
        message.error(e instanceof Error ? e.message : '加载失败')
      } finally {
        setLoading(false)
      }
    })()
  }, [load])

  useEffect(() => {
    const t = window.setInterval(() => { load().catch(() => {}) }, 8000)
    return () => window.clearInterval(t)
  }, [load])

  const accountTabs = useMemo(() => {
    const names = new Set<string>(profiles.map((p) => p.name))
    jobs.forEach((j) => names.add(j.accountName))
    return [{ key: '__all__', label: '全部账号' }, ...[...names].sort().map((n) => ({ key: n, label: n }))]
  }, [profiles, jobs])

  const openCreate = async () => {
    const account = accountTab === '__all__' ? (profiles[0]?.name || '') : accountTab
    let base = emptyJob(account)
    if (account) {
      try {
        const d = await api.autoReserveAccountDefaults(account)
        if (d.defaults) {
          base = { ...emptyJob(account), ...d.defaults, id: undefined, enabled: false, name: account + ' 的预约', accountName: account }
        }
      } catch { /* optional */ }
    }
    setEditing(base)
    setOrgChoices(base.orgs || [])
    setOrgScannedOnce(false)
    setScanOrgActs({})
    setStoredOrgActs(undefined)
    setStoredActsAt('')

    setLogs([])
    setLogsTotal(0)
    const src = base.sourceJobId
    setSigUrl(base.hasSignature && src ? '/api/auto-reserve/jobs/' + src + '/signature?t=' + Date.now() : '')
    setSignatureTouched(false)
    setDrawerTab('basic')
    setDrawerOpen(true)
  }

  const loadStoredActs = async (jobId: number) => {
    try {
      const d = await api.autoReserveJobActivities(jobId)
      setStoredOrgActs(d.snapshot?.orgActivities)
      setStoredActsAt(d.snapshot?.orgActivities ? (d.snapshot?.scannedAt || '') : '')
    } catch {
      setStoredOrgActs(undefined)
      setStoredActsAt('')
    }
  }

  const openEdit = async (job: AutoReserveJob) => {
    try {
      const data = await api.autoReserveJob(job.id)
      setEditing(data.job)
      setMissing(data.missing || [])
      setOrgChoices(data.job.orgs || [])
      setOrgScannedOnce(true)
      setScanOrgActs({})
      loadStoredActs(job.id)
      setSigUrl(data.job.hasSignature ? '/api/auto-reserve/jobs/' + job.id + '/signature?t=' + Date.now() : '')
      setSignatureTouched(false)
      const lg = await api.autoReserveJobLogs(job.id)
      setLogs(lg.logs || [])
      setLogsTotal(lg.total ?? (lg.logs || []).length)
      setDrawerTab('basic')
      setDrawerOpen(true)
    } catch (e) {
      message.error(e instanceof Error ? e.message : '打开失败')
    }
  }

  const refreshLogs = async (jobId: number) => {
    setLogsLoading(true)
    try {
      const d = await api.autoReserveJobLogs(jobId)
      setLogs(d.logs || [])
      setLogsTotal(d.total ?? (d.logs || []).length)
    } catch (e) {
      message.error(e instanceof Error ? e.message : '读取日志失败')
    } finally {
      setLogsLoading(false)
    }
  }

  const onAccountChange = async (account: string) => {
    if (!editing) return
    const seq = ++accountChangeSeq.current
    setSignatureTouched(false)
    try {
      const d = await api.autoReserveAccountDefaults(account)
      if (seq !== accountChangeSeq.current) return
      const defs = d.defaults
      if (defs) {
        setEditing((prev) => ({
          ...prev,
          accountName: account,
          contactName: defs.contactName || '',
          parentIdentityList: defs.parentIdentityList || [],
          contactPhone: defs.contactPhone || '',
          address: defs.address || '',
          district: defs.district || '',
          regionPath: defs.regionPath || [],
          regionLabels: defs.regionLabels || [],
          orgs: defs.orgs || [],
          intervalSeconds: defs.intervalSeconds || 60,
          dryRun: defs.dryRun ?? true,
          upcomingWindowHours: defs.upcomingWindowHours,
          limitChildAge: defs.limitChildAge ?? null,
          limitBabyCount: defs.limitBabyCount ?? null,
          limitParentCount: defs.limitParentCount ?? null,
          provId: defs.provId,
          cityId: defs.cityId,
          areaId: defs.areaId,
          streetId: defs.streetId,
          hasSignature: !!defs.hasSignature,
          sourceJobId: defs.sourceJobId,
        }))
        setOrgChoices(defs.orgs || [])
        setOrgScannedOnce(false)
        setScanOrgActs({})
        setStoredOrgActs(undefined)
        setStoredActsAt('')
        if (defs.sourceJobId) loadStoredActs(defs.sourceJobId)
        // 签字图跟账号走：用默认配置来源任务预览；编辑中的任务若仍是原账号，用它自己的图
        if (defs.hasSignature && defs.sourceJobId) {
          setSigUrl('/api/auto-reserve/jobs/' + defs.sourceJobId + '/signature?t=' + Date.now())
        } else {
          setSigUrl('')
        }
        message.info('已切换为该账号的配置')
      } else {
        // 该账号还没有保存过配置：清空上一个账号的监控范围和报名配置
        setEditing((prev) => ({
          ...prev,
          accountName: account,
          regionPath: [],
          regionLabels: [],
          orgs: [],
          contactName: '',
          parentIdentityList: [],
          contactPhone: '',
          address: '',
          district: '',
          provId: undefined,
          cityId: undefined,
          areaId: undefined,
          streetId: undefined,
          intervalSeconds: 60,
          dryRun: true,
          upcomingWindowHours: undefined,
          limitChildAge: null,
          limitBabyCount: null,
          limitParentCount: null,
          hasSignature: false,
          sourceJobId: undefined,
          signatureImageName: '',
        }))
        setOrgChoices([])
        setOrgScannedOnce(false)
        setScanOrgActs({})
        setStoredOrgActs(undefined)
        setStoredActsAt('')
        setSigUrl('')
        message.info('该账号还没有保存的配置，已清空为空白')
      }
    } catch {
      if (seq !== accountChangeSeq.current) return
      setEditing((prev) => ({ ...prev, accountName: account }))
    }
  }

  const resetRegistration = async () => {
    if (!editing) return
    const account = (editing.accountName || '').trim()
    if (!account) {
      message.warning('请先选择登录身份')
      return
    }
    try {
      const pf = await api.autoReserveAccountPrefill(account)
      const ids = Array.isArray(pf.parentIdentityList) ? (pf.parentIdentityList as string[]) : []
      setEditing((prev) => ({
        ...prev,
        contactName: String(pf.contactName || ''),
        parentIdentityList: ids,
        contactPhone: String(pf.contactPhone || ''),
        address: String(pf.address || ''),
        district: String(pf.district || ''),
        provId: (pf.provId as string | number | undefined) ?? undefined,
        cityId: (pf.cityId as string | number | undefined) ?? undefined,
        areaId: (pf.areaId as string | number | undefined) ?? undefined,
        streetId: (pf.streetId as string | number | undefined) ?? undefined,
      }))
      const sources = (pf.sources || {}) as Record<string, string>
      const labels = Object.values(sources)
      message.success(labels.length ? '已从该账号的用户信息重置报名配置' : '该账号的用户信息里没有可带入的报名信息，已清空对应字段')
    } catch (e) {
      message.error(e instanceof Error ? e.message : '重置失败')
    }
  }

  const saveJob = async () => {
    if (!editing) return
    setSaving(true)
    try {
      const next = { ...editing }
      if (next.regionPath?.length) {
        next.regionLabels = regionLabelsOf(regionOptions, next.regionPath)
        if (!next.district) next.district = next.regionLabels.join(' ')
        next.provId = next.regionPath[0]
        next.cityId = next.regionPath[1]
        next.areaId = next.regionPath[2]
        next.streetId = next.regionPath[3]
      }
      next.orgs = orgChoices
      let job: AutoReserveJob
      if (next.id) {
        const data = await api.autoReserveUpdateJob(next.id, { ...next, signatureTouched })
        job = data.job
      } else {
        const data = await api.autoReserveCreateJob(next)
        job = data.job
      }
      setEditing(job)
      setSigUrl(job.hasSignature ? '/api/auto-reserve/jobs/' + job.id + '/signature?t=' + Date.now() : '')
      message.success('已保存')
      await load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  const scanOrgs = async () => {
    if (!editing?.id) {
      message.warning('请先保存任务，再扫描园所')
      return
    }
    setOrgScanning(true)
    try {
      const data = await api.autoReserveJobScanOrgs(editing.id, { regionPath: editing.regionPath || [], keywords: orgKeyword })
      setOrgChoices(data.orgs || [])
      setOrgScannedOnce(true)
      const m: Record<string, AutoReserveOrgActivity[]> = {}
      for (const o of (data.orgs || []) as (AutoReserveOrg & { activities?: AutoReserveOrgActivity[] })[]) {
        if (o.activities) m[o.orgId] = o.activities
      }
      setScanOrgActs(m)
      setOrgScanNote((data.truncated ? '结果已截断；' : '') + '共 ' + (data.orgs?.length || 0) + ' 个园所')
    } catch (e) {
      message.error(e instanceof Error ? e.message : '扫描失败')
    } finally {
      setOrgScanning(false)
    }
  }

  const identityOptions = identities.map((i) => ({ label: i.name, value: String(i.code) }))

  return (
    <div style={{ padding: 16, background: '#f5f7fb', minHeight: '100%' }}>
      <Space style={{ width: '100%', justifyContent: 'space-between', marginBottom: 12 }}>
        <div>
          <Title level={4} style={{ margin: 0 }}>自动预约</Title>
          <Text type="secondary">配置跟登录身份走；可同时跑多个任务，每个任务选一个账号</Text>
        </div>
        <Space>
          <Button icon={<ReloadOutlined />} onClick={() => load()}>刷新</Button>
          <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>新建任务</Button>
        </Space>
      </Space>

      <Card size="small" style={{ marginBottom: 12 }} loading={loading}>
        <Tabs
          activeKey={accountTab}
          onChange={setAccountTab}
          items={accountTabs}
        />
        <Table
          rowKey="id"
          size="small"
          pagination={false}
          dataSource={jobs}
          columns={[
            { title: '任务', dataIndex: 'name' },
            { title: '账号', dataIndex: 'accountName', render: (v) => <Tag color="blue">{v}</Tag> },
            { title: '区域', dataIndex: 'regionLabels', render: (v: string[]) => (v || []).join(' / ') || '—' },
            { title: '园所', dataIndex: 'orgs', render: (v: AutoReserveOrg[]) => (v?.length ? v.length + ' 所' : '全部') },
            { title: '模式', dataIndex: 'dryRun', render: (v) => v ? <Tag>演练</Tag> : <Tag color="orange">正式</Tag> },
            { title: '监控', key: 'mon', render: (_, row) => {
              const m = monitors[row.id]
              if (row.enabled || m?.loopRunning) return <Tag color="green">运行中</Tag>
              return <Tag>已停止</Tag>
            } },
            { title: '操作', key: 'op', render: (_, row) => (
              <Space>
                <Button size="small" icon={<EditOutlined />} onClick={() => openEdit(row)}>配置</Button>
                {row.enabled ? (
                  <Button size="small" icon={<PauseCircleOutlined />} onClick={async () => { await api.autoReserveStopJob(row.id); message.success('已停止'); load() }}>停止</Button>
                ) : (
                  <Button size="small" type="primary" icon={<PlayCircleOutlined />} onClick={async () => {
                    try { await api.autoReserveStartJob(row.id); message.success('已开始'); load() }
                    catch (e) { message.error(e instanceof Error ? e.message : '开始失败') }
                  }}>开始</Button>
                )}
                <Popconfirm title="删除该任务？" onConfirm={async () => { await api.autoReserveDeleteJob(row.id); message.success('已删除'); load() }}>
                  <Button size="small" danger>删除</Button>
                </Popconfirm>
              </Space>
            ) },
          ]}
        />
      </Card>

      <Drawer
        title={editing?.id ? '编辑预约任务' : '新建预约任务'}
        width="min(1080px, 96vw)"
        open={drawerOpen}
        onClose={() => setDrawerOpen(false)}
        destroyOnClose
        extra={<Button type="primary" loading={saving} onClick={saveJob}>保存</Button>}
      >
        {editing && (
          <Tabs activeKey={drawerTab} onChange={setDrawerTab} items={[
            {
              key: 'basic', label: '基本', children: (
                <Form layout="vertical">
                  <Form.Item label="任务名称" required>
                    <Input value={editing.name} onChange={(e) => setEditing({ ...editing, name: e.target.value })} />
                  </Form.Item>
                  <Form.Item label="登录身份（账号）" required extra="更换账号后会带入该账号已有配置">
                    <Select
                      value={editing.accountName || undefined}
                      options={profiles.map((p) => ({ value: p.name, label: p.note ? p.name + '（' + p.note + '）' : p.name }))}
                      onChange={onAccountChange}
                    />
                  </Form.Item>
                  <Form.Item label="演练模式">
                    <Switch checked={!!editing.dryRun} onChange={(v) => setEditing({ ...editing, dryRun: v })} />
                    <Text type="secondary" style={{ marginLeft: 8 }}>开启时只组装请求，不真实报名</Text>
                  </Form.Item>
                  <Form.Item label="轮询间隔（秒，最小 15）">
                    <InputNumber min={15} value={editing.intervalSeconds} onChange={(v) => setEditing({ ...editing, intervalSeconds: Number(v || 60) })} />
                  </Form.Item>
                  {missing.length > 0 && <Alert type="warning" showIcon message={'缺：' + missing.join('、')} />}
                  {editing.id ? (
                    <Space>
                      <Button icon={<ThunderboltOutlined />} onClick={async () => { await api.autoReserveRunOnceJob(editing.id!); message.success('已触发一轮'); setTimeout(() => { api.autoReserveJobLogs(editing.id!).then((d) => setLogs(d.logs || [])); setActivityRefreshKey((k) => k + 1) }, 1500) }}>立刻扫描一轮</Button>
                      {editing.enabled ? (
                        <Button icon={<PauseCircleOutlined />} onClick={async () => { await api.autoReserveStopJob(editing.id!); setEditing({ ...editing, enabled: false }); load() }}>停止监控</Button>
                      ) : (
                        <Button type="primary" icon={<PlayCircleOutlined />} onClick={async () => {
                          try { const d = await api.autoReserveStartJob(editing.id!); setEditing(d.job); message.success('已开始'); load() }
                          catch (e) { message.error(e instanceof Error ? e.message : '开始失败') }
                        }}>开始监控</Button>
                      )}
                    </Space>
                  ) : <Alert type="info" showIcon message="先保存任务，才能扫描园所、上传签字图或开始监控" />}
                </Form>
              ),
            },
            {
              key: 'scope', label: '监控范围', children: (
                <Form layout="vertical">
                  <Form.Item label="所在区域">
                    <Cascader
                      options={regionOptions}
                      value={editing.regionPath}
                      changeOnSelect
                      onChange={(v) => setEditing({ ...editing, regionPath: (v as number[]) || [] })}
                      style={{ width: '100%' }}
                    />
                  </Form.Item>
                  <Form.Item label="关键字扫园所（可选）">
                    <Space.Compact style={{ width: '100%' }}>
                      <Input value={orgKeyword} onChange={(e) => setOrgKeyword(e.target.value)} placeholder="如：西三旗" />
                      <Button loading={orgScanning} onClick={scanOrgs}>扫描园所</Button>
                    </Space.Compact>
                  </Form.Item>
                  <Form.Item label="监控的幼儿园">
                    <OrgScanList
                      scanned={orgChoices}
                      scannedOnce={orgScannedOnce}
                      selected={editing.orgs || []}
                      scanning={orgScanning}
                      note={orgScanNote}
                      storedActivities={storedOrgActs || Object.keys(scanOrgActs).length ? { ...(storedOrgActs || {}), ...scanOrgActs } : undefined}
                      storedScannedAt={Object.keys(scanOrgActs).length ? '' : storedActsAt}
                      onChange={(next) => { setOrgChoices(next); setEditing({ ...editing, orgs: next }) }}
                    />
                  </Form.Item>
                  <Form.Item label="活动列表：显示多久以后可以预约（小时）">
                    <InputNumber min={0} value={editing.upcomingWindowHours ?? 24} onChange={(v) => setEditing({ ...editing, upcomingWindowHours: Number(v ?? 24) })} />
                  </Form.Item>
                  <Form.Item label="孩子年龄（适龄，岁）" extra="活动适龄范围包含这个年龄才符合，例如填 3，适龄 1-3 岁符合。不填则不限制">
                    <InputNumber min={0} max={18} step={0.5} style={{ width: 160 }} placeholder="不限制" value={editing.limitChildAge ?? null} onChange={(v) => setEditing({ ...editing, limitChildAge: v == null ? null : Number(v) })} />
                  </Form.Item>
                  <Form.Item label="孩子人数" extra="活动允许的最多孩子人数（maxBabiesPerFamily）不少于这个数才符合。不填则不限制">
                    <InputNumber min={0} max={100} precision={0} style={{ width: 160 }} placeholder="不限制" value={editing.limitBabyCount ?? null} onChange={(v) => setEditing({ ...editing, limitBabyCount: v == null ? null : Number(v) })} />
                  </Form.Item>
                  <Form.Item label="家长人数" extra="活动允许的最多家长人数（maxParentsPerFamily）不少于这个数才符合。不填则不限制">
                    <InputNumber min={0} max={100} precision={0} style={{ width: 160 }} placeholder="不限制" value={editing.limitParentCount ?? null} onChange={(v) => setEditing({ ...editing, limitParentCount: v == null ? null : Number(v) })} />
                  </Form.Item>
                </Form>
              ),
            },
            {
              key: 'reg', label: '报名配置', children: (
                <Form layout="vertical">
                  <Space style={{ marginBottom: 12 }}>
                    <Button onClick={resetRegistration}>重置</Button>
                    <Text type="secondary">从当前选择的登录身份的用户信息重新读取报名配置，保存后才写入任务</Text>
                  </Space>
                  <Form.Item label="报名的家长姓名" required>
                    <Input value={editing.contactName} onChange={(e) => setEditing({ ...editing, contactName: e.target.value })} />
                  </Form.Item>
                  <Form.Item label="参加活动的家长" required>
                    <Select mode="multiple" options={identityOptions} value={editing.parentIdentityList} onChange={(v) => setEditing({ ...editing, parentIdentityList: v })} />
                  </Form.Item>
                  <Form.Item label="联系电话">
                    <Input value={editing.contactPhone} onChange={(e) => setEditing({ ...editing, contactPhone: e.target.value })} placeholder={maskPhone(editing.contactPhone)} />
                  </Form.Item>
                  <Form.Item label="家庭详细住址">
                    <Input value={editing.address} onChange={(e) => setEditing({ ...editing, address: e.target.value })} placeholder={maskAddr(editing.address)} />
                  </Form.Item>
                  <Form.Item label="所在地区" extra="报名请求里的 district 字段；「重置」会从该账号的用户信息重新读取">
                    <Input value={editing.district || ''} onChange={(e) => setEditing({ ...editing, district: e.target.value })} placeholder="如：北京市 市直属 海淀区 西三旗街道" />
                  </Form.Item>
                  <Form.Item label="签字图片">
                    <Space direction="vertical">
                      {sigUrl ? <img src={sigUrl} alt="signature" style={{ maxWidth: 240, border: '1px solid #eee' }} /> : <Text type="secondary">未上传</Text>}
                      <Upload
                        accept="image/*"
                        showUploadList={false}
                        beforeUpload={async (file) => {
                          if (!editing.id) { message.warning('请先保存任务'); return false }
                          try {
                            await api.autoReserveJobUploadSignature(editing.id, file)
                            setSigUrl('/api/auto-reserve/jobs/' + editing.id + '/signature?t=' + Date.now())
                            setSignatureTouched(true)
                            setEditing({ ...editing, hasSignature: true })
                            message.success('签字图已上传')
                          } catch (e) {
                            message.error(e instanceof Error ? e.message : '上传失败')
                          }
                          return false
                        }}
                      >
                        <Button icon={<UploadOutlined />} disabled={!editing.id}>上传图片</Button>
                      </Upload>
                    </Space>
                  </Form.Item>
                </Form>
              ),
            },
            {
              key: 'acts', label: '活动', children: editing.id ? (
                <ActivityListCard jobId={editing.id} refreshKey={activityRefreshKey} />
              ) : <Alert type="info" message="保存后可刷新活动列表" />,
            },
            {
              key: 'logs', label: '日志', children: editing.id ? (
                <Space direction="vertical" size={8} style={{ width: '100%' }}>
                  <Space style={{ width: '100%', justifyContent: 'space-between' }}>
                    <Text type="secondary">共 {logsTotal} 条{logsTotal > logs.length ? '，显示最近 ' + logs.length + ' 条' : ''}</Text>
                    <Space>
                      <Button size="small" icon={<ReloadOutlined />} loading={logsLoading} onClick={() => refreshLogs(editing.id!)}>刷新</Button>
                      <Popconfirm
                        title="清空本任务的全部日志？"
                        description={'将删除「' + (editing.name || '当前任务') + '」的 ' + logsTotal + ' 条日志，其他任务的日志不受影响。'}
                        okText="清空"
                        cancelText="取消"
                        okButtonProps={{ danger: true }}
                        disabled={logsTotal === 0}
                        onConfirm={async () => {
                          try {
                            const d = await api.autoReserveClearJobLogs(editing.id!)
                            message.success('已清空 ' + (d.deleted ?? logsTotal) + ' 条日志')
                            await refreshLogs(editing.id!)
                          } catch (e) {
                            message.error(e instanceof Error ? e.message : '清空失败')
                          }
                        }}
                      >
                        <Button size="small" danger icon={<ClearOutlined />} disabled={logsTotal === 0}>清空日志</Button>
                      </Popconfirm>
                    </Space>
                  </Space>
                  <Table
                    size="small"
                    rowKey="id"
                    loading={logsLoading}
                    pagination={{ pageSize: 20 }}
                    dataSource={logs}
                    columns={[
                      { title: '时间', dataIndex: 'at', width: 160 },
                      { title: '级别', dataIndex: 'level', width: 80, render: (v) => <Tag>{v}</Tag> },
                      { title: '活动', dataIndex: 'activityName' },
                      { title: '说明', dataIndex: 'message' },
                      {
                        title: '操作', width: 80, render: (_, row) => (
                          <Popconfirm title="删除这条日志？" okText="删除" cancelText="取消" okButtonProps={{ danger: true }} onConfirm={async () => {
                            try {
                              await api.autoReserveDeleteJobLog(editing.id!, row.id)
                              message.success('已删除')
                              await refreshLogs(editing.id!)
                            } catch (e) {
                              message.error(e instanceof Error ? e.message : '删除失败')
                            }
                          }}>
                            <Button size="small" danger icon={<DeleteOutlined />}>删除</Button>
                          </Popconfirm>
                        ),
                      },
                    ]}
                  />
                </Space>
              ) : <Alert type="info" message="保存任务后可查看日志" />,
            },
          ]} />
        )}
      </Drawer>
    </div>
  )
}
