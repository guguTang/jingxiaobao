import { useEffect, useMemo, useState } from 'react'
import {
  Alert, Button, Checkbox, Empty, Input, Modal, Select, Space, Table, Tabs, Tag, Typography, message,
} from 'antd'
import { SendOutlined } from '@ant-design/icons'
import { api } from './api'
import type { DebugResult, GroupLayout, RequestDetail, RequestSummary } from './types'
import RequestGroups from './RequestGroups'
import JsonBody, { isJsonText, formatJsonText } from './JsonBody'

const { Text } = Typography
const { TextArea } = Input

type KV = { id: string; enabled: boolean; name: string; value: string; secret?: boolean }

function pretty(text?: string | null) {
  if (!text) return ''
  return isJsonText(text) ? formatJsonText(text) : text
}

function splitUrl(raw: string) {
  const q = raw.indexOf('?')
  if (q < 0) return { base: raw, query: '' }
  return { base: raw.slice(0, q), query: raw.slice(q + 1) }
}

function parseQuery(raw: string): KV[] {
  const { query } = splitUrl(raw)
  if (!query) return []
  return query.split('&').filter(Boolean).map((part, i) => {
    const eq = part.indexOf('=')
    const name = eq < 0 ? part : part.slice(0, eq)
    const value = eq < 0 ? '' : part.slice(eq + 1)
    let decodedName = name
    let decodedValue = value
    try { decodedName = decodeURIComponent(name.replace(/\+/g, ' ')) } catch { /* keep */ }
    try { decodedValue = decodeURIComponent(value.replace(/\+/g, ' ')) } catch { /* keep */ }
    return { id: 'q' + i + '-' + name, enabled: true, name: decodedName, value: decodedValue }
  })
}

function buildUrl(base: string, rows: KV[]) {
  const parts = rows
    .filter((r) => r.enabled && r.name.trim())
    .map((r) => encodeURIComponent(r.name) + '=' + encodeURIComponent(r.value))
  return parts.length ? base + '?' + parts.join('&') : base
}

function methodColor(method: string) {
  if (method === 'GET') return '#1677ff'
  if (method === 'POST') return '#d46b08'
  if (method === 'PUT' || method === 'PATCH') return '#08979c'
  if (method === 'DELETE') return '#cf1322'
  return '#595959'
}

export default function DebugPage({ requests, onChanged }: { requests: RequestSummary[]; onChanged: () => Promise<RequestSummary[]> }) {
  const [currentId, setCurrentId] = useState<number | null>(null)
  const [detail, setDetail] = useState<RequestDetail | null>(null)
  const [method, setMethod] = useState('GET')
  const [url, setUrl] = useState('')
  const [base, setBase] = useState('')
  const [queryRows, setQueryRows] = useState<KV[]>([])
  const [headerRows, setHeaderRows] = useState<KV[]>([])
  const [body, setBody] = useState('')
  const [keyword, setKeyword] = useState('')
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<DebugResult | null>(null)
  const [tab, setTab] = useState('params')
  const [renameId, setRenameId] = useState<number | null>(null)
  const [renameTitle, setRenameTitle] = useState('')
  const [saving, setSaving] = useState(false)
  const [curlOpen, setCurlOpen] = useState(false)
  const [curlText, setCurlText] = useState('')
  const [curlTitle, setCurlTitle] = useState('')
  const [curlBusy, setCurlBusy] = useState(false)
  const [layout, setLayout] = useState<GroupLayout>({ groups: [], ungrouped: [] })
  const [groupModal, setGroupModal] = useState<{ mode: 'create' | 'rename'; id?: string } | null>(null)
  const [groupName, setGroupName] = useState('')

  const refreshGroups = async () => {
    const data = await api.getGroups()
    setLayout({ groups: data.groups || [], ungrouped: data.ungrouped || [] })
  }

  useEffect(() => {
    refreshGroups().catch(() => undefined)
  }, [requests])

  const persistLayout = async (next: GroupLayout) => {
    const prev = layout
    setLayout(next)
    try {
      const saved = await api.saveGroups(next)
      setLayout({ groups: saved.groups || [], ungrouped: saved.ungrouped || [] })
    } catch (e) {
      setLayout(prev)
      message.error(e instanceof Error ? e.message : '保存分组失败')
    }
  }

  const submitGroup = async () => {
    const name = groupName.trim()
    if (!name) { message.error('分组名称不能为空'); return }
    if (!groupModal) return
    if (layout.groups.some((g) => g.name === name && g.id !== groupModal.id)) { message.error('已经有同名分组'); return }
    if (groupModal.mode === 'create') {
      await persistLayout({ ...layout, groups: [...layout.groups, { id: 'g' + Date.now().toString(36), name, items: [] }] })
      message.success('已新建分组')
    } else {
      await persistLayout({ ...layout, groups: layout.groups.map((g) => g.id === groupModal.id ? { ...g, name } : g) })
      message.success('已重命名分组')
    }
    setGroupModal(null)
  }

  const deleteGroup = (id: string) => {
    const g = layout.groups.find((x) => x.id === id)
    if (!g) return
    Modal.confirm({
      title: '删除分组「' + g.name + '」？',
      content: '只删除分组，里面的 ' + g.items.length + ' 个接口会移到未分组，不会删除接口。',
      okText: '删除分组',
      okButtonProps: { danger: true },
      cancelText: '取消',
      onOk: () => persistLayout({
        groups: layout.groups.filter((x) => x.id !== id),
        ungrouped: [...layout.ungrouped, ...g.items.filter((i) => !layout.ungrouped.includes(i))],
      }),
    })
  }


  const filtered = useMemo(() => {
    const q = keyword.trim().toLowerCase()
    if (!q) return requests
    return requests.filter((r) => (r.title || '').toLowerCase().includes(q) || r.url.toLowerCase().includes(q) || String(r.id) === q)
  }, [keyword, requests])

  const byId = useMemo(() => new Map(requests.map((r) => [r.id, r])), [requests])
  const visibleIds = useMemo(() => keyword.trim() ? new Set(filtered.map((r) => r.id)) : null, [keyword, filtered])

  const load = async (id: number) => {
    const d = await api.getRequest(id)
    setCurrentId(id)
    setDetail(d)
    setMethod(d.method || 'GET')
    setUrl(d.url)
    setBase(splitUrl(d.url).base)
    setQueryRows(parseQuery(d.url))
    setHeaderRows((d.headers || []).map((h, i) => ({
      id: 'h' + i,
      enabled: true,
      name: h.name,
      value: h.value,
      secret: h.secret,
    })))
    setBody(d.body ? pretty(d.body) : '')
    setResult(null)
    setTab(parseQuery(d.url).length ? 'params' : (d.body ? 'body' : 'params'))
  }

  useEffect(() => {
    if (requests.length && currentId == null) {
      load(requests[0].id).catch((e) => message.error(e instanceof Error ? e.message : '加载失败'))
    }
  }, [requests, currentId])

  const applyQuery = (rows: KV[]) => {
    setQueryRows(rows)
    setUrl(buildUrl(base, rows))
  }

  const onUrlChange = (next: string) => {
    setUrl(next)
    setBase(splitUrl(next).base)
    setQueryRows(parseQuery(next))
  }

  const send = async (confirmWrite = false) => {
    if (!detail) return
    const targetWrites = /activity\/register|cancelRegistration/.test(url)
    if ((detail.writesData || targetWrites) && !confirmWrite) {
      const ok = await new Promise<boolean>((resolve) => {
        Modal.confirm({
          title: '会修改真实数据',
          content: '这次发送会修改真实的报名数据，确定要提交吗？',
          okText: '确认发送',
          okButtonProps: { danger: true },
          cancelText: '取消',
          onOk: () => resolve(true),
          onCancel: () => resolve(false),
        })
      })
      if (!ok) return
      confirmWrite = true
    }
    if (detail.kind === 'analytics' || url.includes('xlog.3ren.cn')) {
      const ok = await new Promise<boolean>((resolve) => {
        Modal.confirm({
          title: '埋点请求',
          content: '发送会再次上报埋点。要继续吗？',
          onOk: () => resolve(true),
          onCancel: () => resolve(false),
        })
      })
      if (!ok) return
    }
    setBusy(true)
    try {
      const data = await api.debug({
        id: detail.id,
        method,
        url,
        headers: headerRows.map((h) => ({ name: h.name, value: h.value, enabled: h.enabled })),
        body: method === 'GET' || method === 'HEAD' ? null : body,
        confirmWrite,
      })
      setResult(data)
      message.success('已发送')
    } catch (e) {
      message.error(e instanceof Error ? e.message : '发送失败')
    } finally {
      setBusy(false)
    }
  }


  const removeRequest = (item: RequestSummary) => {
    Modal.confirm({
      title: '删除这条已保存的接口？',
      content: '#' + item.id + ' ' + (item.title || item.url),
      okText: '删除',
      okButtonProps: { danger: true },
      cancelText: '取消',
      onOk: async () => {
        await api.deleteRequest(item.id)
        const next = await onChanged()
        message.success('已删除')
        if (currentId === item.id) {
          setCurrentId(null)
          setDetail(null)
          setResult(null)
          if (next.length) await load(next[0].id)
        }
      },
    })
  }

  const submitRename = async () => {
    if (renameId == null) return
    const title = renameTitle.trim()
    if (!title) {
      message.error('名称不能为空')
      return
    }
    await api.renameRequest(renameId, title)
    await onChanged()
    setRenameId(null)
    message.success('已重命名')
  }

  const saveCurrent = async () => {
    if (!detail) return
    setSaving(true)
    try {
      await api.saveRequest(detail.id, {
        method,
        url,
        headers: headerRows.map((h) => ({ name: h.name, value: h.value, enabled: h.enabled })),
        body: method === 'GET' || method === 'HEAD' ? (body.trim() ? body : null) : body,
      })
      await onChanged()
      await load(detail.id)
      message.success('已保存')
    } catch (e) {
      message.error(e instanceof Error ? e.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }


  const addFromCurl = async () => {
    if (!curlText.trim()) {
      message.error('请粘贴 curl 命令')
      return
    }
    setCurlBusy(true)
    try {
      const created = await api.createFromCurl(curlText, curlTitle.trim())
      await onChanged()
      await load(created.id)
      setCurlOpen(false)
      setCurlText('')
      setCurlTitle('')
      message.success('已从 curl 添加 #' + created.id)
    } catch (e) {
      message.error(e instanceof Error ? e.message : '添加失败')
    } finally {
      setCurlBusy(false)
    }
  }

  const kvColumns = (rows: KV[], setRows: (rows: KV[]) => void, secretHint: boolean) => [
    {
      title: '',
      width: 44,
      render: (_: unknown, row: KV) => (
        <Checkbox checked={row.enabled} onChange={(e) => setRows(rows.map((r) => r.id === row.id ? { ...r, enabled: e.target.checked } : r))} />
      ),
    },
    {
      title: 'Key',
      width: 220,
      render: (_: unknown, row: KV) => (
        <Input value={row.name} onChange={(e) => setRows(rows.map((r) => r.id === row.id ? { ...r, name: e.target.value } : r))} />
      ),
    },
    {
      title: 'Value',
      render: (_: unknown, row: KV) => (
        <Input
          value={row.value}
          placeholder={secretHint && row.secret ? '登录请求头；清空后改到别的主机时不会带上' : ''}
          onChange={(e) => setRows(rows.map((r) => r.id === row.id ? { ...r, value: e.target.value } : r))}
        />
      ),
    },
    {
      title: '',
      width: 64,
      render: (_: unknown, row: KV) => (
        <Button type="link" danger onClick={() => setRows(rows.filter((r) => r.id !== row.id))}>删除</Button>
      ),
    },
  ]

  return (
    <div className="postman">
      <aside className="postman-side">
        <div className="postman-side-search">
          <Input.Search allowClear placeholder="搜索接口" value={keyword} onChange={(e) => setKeyword(e.target.value)} />
          <div style={{ display: 'flex', gap: 8, marginTop: 8 }}>
            <Button block onClick={() => setCurlOpen(true)}>从 curl 添加</Button>
            <Button block onClick={() => { setGroupModal({ mode: 'create' }); setGroupName('') }}>新建分组</Button>
          </div>
        </div>
        <div className="postman-side-list">
          <RequestGroups
            layout={layout}
            byId={byId}
            visible={visibleIds}
            searching={!!keyword.trim()}
            currentId={currentId}
            onSelect={(id) => load(id).catch((e) => message.error(e instanceof Error ? e.message : '加载失败'))}
            onLayoutChange={(next) => persistLayout(next)}
            onRenameGroup={(id) => { setGroupModal({ mode: 'rename', id }); setGroupName(layout.groups.find((g) => g.id === id)?.name || '') }}
            onDeleteGroup={deleteGroup}
            renderItemBody={(item) => (
              <>
                <Space size={6} wrap>
                  <span className="method-text" style={{ color: methodColor(item.method) }}>{item.method}</span>
                  <span>#{item.id} {item.title}</span>
                </Space>
                <div className="postman-url">{item.url}</div>
                <div className="postman-item-actions" onClick={(e) => e.stopPropagation()}>
                  <Button type="link" size="small" onClick={() => { setRenameId(item.id); setRenameTitle(item.title || '') }}>重命名</Button>
                  <Button type="link" size="small" danger onClick={() => removeRequest(item)}>删除</Button>
                </div>
              </>
            )}
          />
        </div>
      </aside>
      <section className="postman-main">
        <div className="request-bar">
          <Select
            value={method}
            onChange={setMethod}
            style={{ width: 110 }}
            options={['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD'].map((m) => ({ value: m, label: m }))}
          />
          <Input value={url} onChange={(e) => onUrlChange(e.target.value)} placeholder="https://" />
          <Button type="primary" icon={<SendOutlined />} loading={busy} onClick={() => send(false)}>发送</Button>
          <Button loading={saving} disabled={!detail} onClick={() => saveCurrent()}>保存</Button>
        </div>
        {detail?.writesData ? (
          <Alert type="warning" showIcon style={{ margin: '0 0 8px' }} message="这个接口会修改真实数据。发送前会再确认一次。" />
        ) : null}
        <Tabs
          activeKey={tab}
          onChange={setTab}
          items={[
            {
              key: 'params',
              label: 'Params' + (queryRows.length ? ' (' + queryRows.filter((r) => r.enabled).length + ')' : ''),
              children: (
                <>
                  <Table
                    size="small"
                    pagination={false}
                    rowKey="id"
                    dataSource={queryRows}
                    columns={kvColumns(queryRows, applyQuery, false)}
                    locale={{ emptyText: '没有查询参数' }}
                  />
                  <Button size="small" style={{ marginTop: 8 }} onClick={() => applyQuery([...queryRows, { id: 'q' + Date.now(), enabled: true, name: '', value: '' }])}>添加参数</Button>
                </>
              ),
            },
            {
              key: 'headers',
              label: 'Headers' + (headerRows.length ? ' (' + headerRows.filter((r) => r.enabled).length + ')' : ''),
              children: (
                <>
                  <Text type="secondary">请求头都会显示原文，包括 Authorization 和 X-DT-accessToken。改到别的主机时，如果某个登录请求头被清空，不会带上原来的登录信息。</Text>
                  <Table
                    size="small"
                    pagination={false}
                    rowKey="id"
                    dataSource={headerRows}
                    columns={kvColumns(headerRows, setHeaderRows, true)}
                    style={{ marginTop: 8 }}
                  />
                  <Button size="small" style={{ marginTop: 8 }} onClick={() => setHeaderRows([...headerRows, { id: 'h' + Date.now(), enabled: true, name: '', value: '' }])}>添加请求头</Button>
                </>
              ),
            },
            {
              key: 'body',
              label: 'Body',
              children: (
                <>
                  <Text type="secondary">请求体显示原文，可直接编辑；保存和发送都使用这里的内容。</Text>
                  <div style={{ marginTop: 8 }}>
                    <JsonBody
                      value={body}
                      onChange={setBody}
                      minHeight="200px"
                      maxHeight="420px"
                      placeholder="请求体"
                    />
                  </div>
                </>
              ),
            },
          ]}
        />
        <div className="response-panel">
          <div className="response-head">
            <Text strong>Response</Text>
            {result ? (
              <Space size="middle">
                <Text type={!result.error && result.status && result.status < 400 ? 'success' : 'danger'}>
                  {result.error || ('Status: ' + result.status)}
                </Text>
                <Text type="secondary">Time: {result.elapsedMs ?? '-'} ms</Text>
                <Text type="secondary">Size: {result.size ?? 0} B</Text>
                {result.droppedAuth ? <Tag>未带登录信息</Tag> : null}
              </Space>
            ) : <Text type="secondary">发送后在这里看返回</Text>}
          </div>
          {!result ? (
            <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="还没有响应" />
          ) : (
            <Tabs
              size="small"
              items={[
                { key: 'body', label: 'Body', children: <JsonBody readOnly value={result.response} minHeight="80px" maxHeight="360px" className="response-body" /> },
                {
                  key: 'headers',
                  label: 'Headers',
                  children: (
                    <Table
                      size="small"
                      pagination={false}
                      rowKey={(r) => r.name}
                      dataSource={result.headers || []}
                      columns={[{ title: '名称', dataIndex: 'name', width: 220 }, { title: '值', dataIndex: 'value' }]}
                    />
                  ),
                },
              ]}
            />
          )}
        </div>
      </section>


      <Modal
        title="从 curl 添加接口"
        open={curlOpen}
        okText="添加"
        cancelText="取消"
        confirmLoading={curlBusy}
        onOk={() => addFromCurl()}
        onCancel={() => setCurlOpen(false)}
        width={720}
      >
        <Input
          value={curlTitle}
          onChange={(e) => setCurlTitle(e.target.value)}
          placeholder="名称，可不填"
          style={{ marginBottom: 8 }}
        />
        <TextArea
          rows={12}
          value={curlText}
          onChange={(e) => setCurlText(e.target.value)}
          placeholder="粘贴 curl 命令，例如 curl 'https://api.3ren.cn/...' -H 'accept: application/json'"
          style={{ fontFamily: 'ui-monospace, Menlo, monospace' }}
        />
      </Modal>
      <Modal
        title={groupModal?.mode === 'rename' ? '重命名分组' : '新建分组'}
        open={groupModal != null}
        okText="保存"
        cancelText="取消"
        onOk={() => submitGroup()}
        onCancel={() => setGroupModal(null)}
      >
        <Input value={groupName} onChange={(e) => setGroupName(e.target.value)} onPressEnter={() => submitGroup()} placeholder="分组名称" />
      </Modal>
      <Modal
        title="重命名"
        open={renameId != null}
        okText="保存"
        cancelText="取消"
        onOk={() => submitRename().catch((e) => message.error(e instanceof Error ? e.message : '重命名失败'))}
        onCancel={() => setRenameId(null)}
      >
        <Input value={renameTitle} onChange={(e) => setRenameTitle(e.target.value)} onPressEnter={() => submitRename().catch((e) => message.error(e instanceof Error ? e.message : '重命名失败'))} placeholder="接口名称" />
      </Modal>
    </div>
  )
}
