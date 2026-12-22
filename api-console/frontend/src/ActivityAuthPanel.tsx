import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Alert, Button, Card, Collapse, Descriptions, Form, Input, Modal, Select, Space, Switch, Tag, Typography, Upload, message,
} from 'antd'
import { CheckCircleOutlined, ImportOutlined, ReloadOutlined } from '@ant-design/icons'
import { api } from './api'
import type { AuthProfileSummary } from './types'

const { Text, Paragraph } = Typography

type AuthState = {
  profilesDir: string
  current: any
  profiles: AuthProfileSummary[]
  guide: string[]
}

function fmtCreatedAt(v?: string) {
  if (!v) return '-'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return v
  const p = (x: number) => String(x).padStart(2, '0')
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds())
}

const XDT_NAME_MARK = '（含 X-DT-accessToken）'

function authDisplayName(name: string, hasXDT?: boolean) {
  return hasXDT ? name + XDT_NAME_MARK : name
}

function headerTags(p?: { hasAuthorization?: boolean; hasXDTAccessToken?: boolean } | null) {
  if (!p) return null
  return (
    <Space size={4} wrap>
      <Tag color={p.hasAuthorization ? 'green' : 'default'}>Authorization {p.hasAuthorization ? '有' : '无'}</Tag>
      <Tag color={p.hasXDTAccessToken ? 'green' : 'default'}>X-DT-accessToken {p.hasXDTAccessToken ? '有' : '无'}</Tag>
    </Space>
  )
}

export default function ActivityAuthPanel() {
  const [loading, setLoading] = useState(false)
  const [state, setState] = useState<AuthState | null>(null)
  const [importOpen, setImportOpen] = useState(false)
  const [importBusy, setImportBusy] = useState(false)
  const [harFile, setHarFile] = useState<File | null>(null)
  const [form] = Form.useForm()
  const [validateBusy, setValidateBusy] = useState(false)
  const [validateResult, setValidateResult] = useState<any>(null)
  const [showHeaders, setShowHeaders] = useState(false)

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const data = await api.activityAuthList()
      setState(data)
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载登录身份失败')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
  }, [refresh])

  const options = useMemo(() => {
    const list = [
      { value: '', label: '已保存请求中的登录（默认，不覆盖）' },
    ]
    for (const p of state?.profiles || []) {
      list.push({
        value: p.name,
        label: authDisplayName(p.name, p.hasXDTAccessToken) + (p.note ? ' — ' + p.note : ''),
      })
    }
    return list
  }, [state])

  const currentName: string = state?.current?.mode === 'profile' ? (state.current.name || '') : ''

  const selectedProfile = useMemo(() => {
    if (!currentName) return null
    return (state?.profiles || []).find((p) => p.name === currentName) || null
  }, [state, currentName])

  const onSwitch = async (name: string) => {
    setLoading(true)
    setValidateResult(null)
    try {
      const data = await api.activityAuthSetCurrent(name)
      setState(data)
      message.success(name ? '已切换到身份「' + name + '」' : '已恢复为已保存请求中的登录')
    } catch (e) {
      message.error(e instanceof Error ? e.message : '切换失败')
      await refresh()
    } finally {
      setLoading(false)
    }
  }

  const onValidate = async () => {
    setValidateBusy(true)
    setValidateResult(null)
    try {
      const data = await api.activityAuthValidate()
      setValidateResult(data)
      if (data.ok) message.success('校验通过：当前身份可以拉取「我的报名」')
      else message.warning(data.error || '校验未通过')
    } catch (e) {
      message.error(e instanceof Error ? e.message : '校验失败')
    } finally {
      setValidateBusy(false)
    }
  }

  const onImport = async () => {
    const values = await form.validateFields()
    if (!harFile) {
      message.error('请先选择 HAR 文件')
      return
    }
    setImportBusy(true)
    try {
      const fd = new FormData()
      fd.append('har', harFile)
      fd.append('name', values.name)
      if (values.note) fd.append('note', values.note)
      fd.append('pick', values.pick || 'latest')
      if (values.force) fd.append('force', 'true')
      const data = await api.activityAuthImport(fd)
      message.success('已导入配置「' + data.profile.name + '」')
      setImportOpen(false)
      form.resetFields()
      setHarFile(null)
      await refresh()
      if (values.switchAfter) {
        await onSwitch(data.profile.name)
      }
    } catch (e) {
      message.error(e instanceof Error ? e.message : '导入失败')
    } finally {
      setImportBusy(false)
    }
  }

  const guideSteps = state?.guide || []

  return (
    <Card
      size="small"
      className="activity-auth-card"
      title={
        <Space>
          {currentName ? <Tag color="blue">{authDisplayName(currentName, (selectedProfile || state?.current)?.hasXDTAccessToken)}</Tag> : <Tag>已保存请求中的登录</Tag>}
        </Space>
      }
      extra={
        <Space>
          <Button size="small" icon={<ReloadOutlined />} loading={loading} onClick={() => refresh()}>刷新</Button>
          <Button size="small" icon={<ImportOutlined />} onClick={() => setImportOpen(true)}>导入 HAR</Button>
          <Button size="small" icon={<CheckCircleOutlined />} loading={validateBusy} onClick={onValidate}>校验当前身份</Button>
        </Space>
      }
    >
      <Space direction="vertical" size={10} style={{ width: '100%' }}>
        <Alert
          type="info"
          showIcon
          message="切换身份后，「活动」的搜索、详情、地区、我的报名、身份类型、最近报名、预约、取消预约都会使用该身份的登录头。配置与命令行 auth-profile 共用同一 profiles 目录。"
        />
        <Space wrap style={{ width: '100%' }} align="start">
          <div style={{ minWidth: 320, flex: 1 }}>
            <Text type="secondary">当前身份</Text>
            <Select
              style={{ width: '100%', marginTop: 4 }}
              loading={loading}
              value={currentName}
              options={options}
              onChange={(v) => onSwitch(v)}
              showSearch
              optionFilterProp="label"
            />
          </div>
          <div style={{ paddingTop: 24 }}>
            {currentName ? headerTags(selectedProfile || state?.current) : <Tag>使用模板记录里的登录头</Tag>}
          </div>
        </Space>

        {currentName && (selectedProfile || state?.current?.headers) ? (
          <div>
            <Space style={{ marginBottom: 6 }}>
              <Text type="secondary">显示登录头原文（仅本地）</Text>
              <Switch checked={showHeaders} onChange={setShowHeaders} size="small" />
            </Space>
            {showHeaders ? (
              <Descriptions size="small" bordered column={1} style={{ maxWidth: 960 }}>
                {Object.entries((selectedProfile?.headers || state?.current?.headers || {}) as Record<string, string>).map(([k, v]) => (
                  <Descriptions.Item key={k} label={k}>
                    <Paragraph copyable={{ text: v }} style={{ marginBottom: 0, wordBreak: 'break-all' }}>{v}</Paragraph>
                  </Descriptions.Item>
                ))}
              </Descriptions>
            ) : (
              <Text type="secondary">
                指纹 Authorization={selectedProfile?.authFingerprint || state?.current?.authFingerprint || '无'}
                {' · '}
                X-DT-accessToken={selectedProfile?.xdtFingerprint || state?.current?.xdtFingerprint || '无'}
              </Text>
            )}
          </div>
        ) : null}

        {validateResult ? (
          <Alert
            type={validateResult.ok ? 'success' : 'warning'}
            showIcon
            message={validateResult.ok ? '校验通过' : '校验未通过'}
            description={
              <div>
                <div>模式：{validateResult.mode === 'profile' ? '配置 ' + (validateResult.profile || '') : '已保存请求中的登录'}</div>
                <div>应用的登录头：{(validateResult.applied || []).join(', ') || '（未覆盖，沿用模板）'}</div>
                <div>
                  指纹：
                  {validateResult.fingerprints
                    ? Object.entries(validateResult.fingerprints as Record<string, string>).map(([k, v]) => k + '=' + v).join(' · ') || '无'
                    : '无'}
                </div>
                <div>HTTP {validateResult.httpStatus}{validateResult.bizCode != null ? ' · 业务码 ' + validateResult.bizCode : ''}{validateResult.bizDesc ? ' · ' + validateResult.bizDesc : ''}</div>
                {validateResult.error ? <div>{validateResult.error}</div> : null}
              </div>
            }
          />
        ) : null}

        <Collapse
          size="small"
          items={[
            {
              key: 'guide',
              label: '如何获取新用户的登录信息（对方知情提供的 HAR）',
              children: (
                <Space direction="vertical" size={8} style={{ width: '100%' }}>
                  <Paragraph type="secondary" style={{ marginBottom: 0 }}>
                    登录态只能来自对方知情同意提供的抓包，或你本人有权使用的账号。不要从别人的设备、微信本地存储或未授权流量里偷偷提取。
                  </Paragraph>
                  {guideSteps.length ? (
                    <ol className="auth-guide-list">
                      {guideSteps.map((t, i) => <li key={i}>{t}</li>)}
                    </ol>
                  ) : (
                    <Text type="secondary">加载中…</Text>
                  )}
                  <Paragraph type="secondary" style={{ marginBottom: 0 }}>
                    配置目录：auth-profile/profiles（与 <Text code>python3 auth_profile.py</Text> 共用）
                  </Paragraph>
                </Space>
              ),
            },
            {
              key: 'list',
              label: '已有配置（' + String((state?.profiles || []).length) + '）',
              children: (state?.profiles || []).length ? (
                <Space direction="vertical" style={{ width: '100%' }}>
                  {(state?.profiles || []).map((p) => (
                    <Card key={p.name} size="small" type={p.name === currentName ? 'inner' : undefined}>
                      <Space direction="vertical" size={4} style={{ width: '100%' }}>
                        <Space wrap>
                          <Text strong>{authDisplayName(p.name, p.hasXDTAccessToken)}</Text>
                          {p.name === currentName ? <Tag color="blue">当前</Tag> : null}
                          {headerTags(p)}
                          <Button size="small" type="link" onClick={() => onSwitch(p.name)}>选用</Button>
                        </Space>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          创建于 <span className="num">{fmtCreatedAt(p.createdAt)}</span>
                          {p.sourceFile ? ' · 来源 ' + p.sourceFile : ''}
                          {p.exporter ? '（' + p.exporter + '）' : ''}
                          {p.note ? ' · ' + p.note : ''}
                        </Text>
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          指纹 Authorization={p.authFingerprint || '无'} · X-DT-accessToken={p.xdtFingerprint || '无'}
                        </Text>
                      </Space>
                    </Card>
                  ))}
                </Space>
              ) : (
                <Text type="secondary">还没有配置。可点「导入 HAR」，或在命令行用 auth_profile.py extract。</Text>
              ),
            },
          ]}
        />
      </Space>

      <Modal
        title="从 HAR 导入登录身份"
        open={importOpen}
        onCancel={() => { if (!importBusy) setImportOpen(false) }}
        onOk={onImport}
        okText="导入"
        confirmLoading={importBusy}
        destroyOnClose
      >
        <Alert
          style={{ marginBottom: 12 }}
          type="warning"
          showIcon
          message="请确认 HAR 来自对方本人知情提供，或你有权使用的账号抓包。"
        />
        <Form form={form} layout="vertical" initialValues={{ pick: 'latest', force: false, switchAfter: true }}>
          <Form.Item name="name" label="配置名" rules={[{ required: true, message: '请填写配置名' }]} extra="字母、数字、下划线、短横线或中文，会写入 auth-profile/profiles">
            <Input placeholder="例如 zhangsan" />
          </Form.Item>
          <Form.Item name="note" label="备注">
            <Input placeholder="例如：对方同意提供，仅用于测试" />
          </Form.Item>
          <Form.Item label="HAR 文件" required>
            <Upload
              accept=".har,application/json"
              maxCount={1}
              beforeUpload={(file) => {
                setHarFile(file)
                return false
              }}
              onRemove={() => setHarFile(null)}
            >
              <Button>选择 HAR</Button>
            </Upload>
          </Form.Item>
          <Form.Item name="pick" label="取样规则">
            <Select options={[
              { value: 'latest', label: '时间最晚（推荐）' },
              { value: 'first', label: '时间最早' },
            ]} />
          </Form.Item>
          <Form.Item name="force" label="覆盖同名配置" valuePropName="checked">
            <Switch />
          </Form.Item>
          <Form.Item name="switchAfter" label="导入后立即切换到该身份" valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Modal>
    </Card>
  )
}
