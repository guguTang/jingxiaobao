import { useCallback, useEffect, useState } from 'react'
import { Button, Card, Checkbox, Col, List, Modal, Row, Space, Table, Tag, Typography, message } from 'antd'
import { api } from './api'
import type { HistoryRun, ReplayResult, RequestSummary } from './types'
import JsonBody from './JsonBody'

const { Text } = Typography

export default function ReplayPage({ requests }: { requests: RequestSummary[] }) {
  const [selected, setSelected] = useState<number[]>([])
  const [currentId, setCurrentId] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)
  const [results, setResults] = useState<ReplayResult[]>([])
  const [history, setHistory] = useState<HistoryRun[]>([])
  const [stamp, setStamp] = useState('')

  const loadHistory = useCallback(async () => {
    const data = await api.history()
    setHistory(data.runs || [])
  }, [])

  useEffect(() => {
    setSelected(requests.filter((r) => r.kind !== 'analytics').map((r) => r.id))
    if (requests.length) setCurrentId(requests[0].id)
    loadHistory().catch(() => undefined)
  }, [requests, loadHistory])

  const replayIds = async (ids: number[]) => {
    if (!ids.length) { message.warning('请先勾选要回放的接口'); return }
    const writers = ids.filter((id) => requests.find((r) => r.id === id)?.writesData)
    if (writers.length) {
      const ok = await new Promise<boolean>((resolve) => {
        Modal.confirm({
          title: '会修改真实数据',
          content: '选中的 ' + writers.map((i) => '#' + i).join('、') + ' 会修改真实的报名数据，回放会真的提交。要继续吗？',
          okText: '确认回放',
          okButtonProps: { danger: true },
          cancelText: '取消',
          onOk: () => resolve(true),
          onCancel: () => resolve(false),
        })
      })
      if (!ok) return
    }
    if (ids.some((id) => requests.find((r) => r.id === id)?.kind === 'analytics')) {
      const ok = await new Promise<boolean>((resolve) => {
        Modal.confirm({ title: '埋点', content: '选中的请求里有埋点，回放会再次上报。要继续吗？', onOk: () => resolve(true), onCancel: () => resolve(false) })
      })
      if (!ok) return
    }
    setBusy(true)
    try {
      const data = await api.replay({ ids, confirmWrite: writers.length > 0 })
      setResults(data.results || [])
      setStamp(data.stamp)
      if (data.results[0]) setCurrentId(data.results[0].id)
      await loadHistory()
      message.success('回放完成')
    } catch (e) {
      message.error(e instanceof Error ? e.message : '回放失败')
    } finally {
      setBusy(false)
    }
  }

  const shown = results.find((r) => r.id === currentId) || results[0]

  return (
    <Space direction="vertical" size={12} style={{ width: '100%' }}>
      <Card size="small">
        <Space wrap>
          <Button onClick={() => setSelected(requests.filter((r) => r.kind !== 'analytics').map((r) => r.id))}>选中业务接口</Button>
          <Button onClick={() => setSelected([])}>清空选择</Button>
          <Button type="primary" loading={busy} onClick={() => replayIds(selected)}>回放选中 ({selected.length})</Button>
          <Text type="secondary">回放按抓包时的地址、请求头和请求体原样再发一次，不在这里改参数。</Text>
        </Space>
      </Card>
      <Row gutter={16}>
        <Col xs={24} lg={9}>
          <Card title={'已记录接口 (' + requests.length + ')'} size="small" styles={{ body: { padding: 0, maxHeight: '62vh', overflow: 'auto' } }}>
            <List
              dataSource={requests}
              renderItem={(item) => (
                <List.Item className={currentId === item.id ? 'api-item active' : 'api-item'} onClick={() => setCurrentId(item.id)}>
                  <List.Item.Meta
                    title={
                      <Space wrap size={[4, 4]}>
                        <Checkbox
                          checked={selected.includes(item.id)}
                          onClick={(e) => e.stopPropagation()}
                          onChange={(e) => setSelected((prev) => e.target.checked ? [...prev, item.id] : prev.filter((x) => x !== item.id))}
                        />
                        <Tag color={item.method === 'GET' ? 'blue' : 'orange'}>{item.method}</Tag>
                        <span>#{item.id} {item.title}</span>
                        {item.writesData ? <Tag color="red">会改数据</Tag> : null}
                        {item.kind === 'analytics' ? <Tag>埋点</Tag> : null}
                      </Space>
                    }
                    description={<div style={{ wordBreak: 'break-all' }}>{item.url}</div>}
                  />
                </List.Item>
              )}
            />
          </Card>
        </Col>
        <Col xs={24} lg={15}>
          <Card size="small" title={stamp ? '回放结果 ' + stamp : '回放结果'}>
            {!results.length ? <Text type="secondary">勾选左侧接口后点「回放选中」。点某一条可以看它的返回。</Text> : (
              <>
                <Table
                  size="small"
                  rowKey="id"
                  pagination={false}
                  dataSource={results}
                  onRow={(row) => ({ onClick: () => setCurrentId(row.id), style: { cursor: 'pointer', background: shown?.id === row.id ? '#e6f4ff' : undefined } })}
                  columns={[
                    { title: '编号', dataIndex: 'id', width: 70, render: (id: number) => '#' + id },
                    { title: '方法', dataIndex: 'method', width: 80 },
                    { title: '抓包状态', dataIndex: 'originalStatus', width: 90 },
                    { title: '回放状态', dataIndex: 'replayStatus', width: 90 },
                    { title: '对比', render: (_, row: ReplayResult) => row.error || (row.comparison?.same ? '一致' : '不同') },
                  ]}
                />
                {shown ? (
                  <div style={{ marginTop: 12 }}>
                    <Text type={!shown.error && shown.replayStatus === shown.originalStatus ? 'success' : 'danger'}>
                      #{shown.id} {shown.error || ('HTTP ' + shown.replayStatus)}
                      {shown.droppedAuth ? ' · 地址主机已改，未带上登录请求头' : ''}
                    </Text>
                    <Row gutter={12} style={{ marginTop: 8 }}>
                      <Col span={12}><Text type="secondary">抓包时的返回</Text><JsonBody readOnly value={shown.originalResponse} minHeight="80px" maxHeight="420px" /></Col>
                      <Col span={12}><Text type="secondary">回放返回</Text><JsonBody readOnly value={shown.response} minHeight="80px" maxHeight="420px" /></Col>
                    </Row>
                  </div>
                ) : null}
              </>
            )}
          </Card>
          <Card size="small" title="回放历史" style={{ marginTop: 12 }}>
            <Table
              rowKey="stamp"
              size="small"
              pagination={false}
              dataSource={history}
              locale={{ emptyText: '还没有回放记录' }}
              columns={[
                { title: '时间', dataIndex: 'stamp', width: 180 },
                { title: '条数', dataIndex: 'count', width: 70 },
                {
                  title: '接口',
                  render: (_, run: HistoryRun) => (
                    <Space wrap size={[4, 4]}>
                      {(run.summary || []).map((item) => (
                        <Tag key={run.stamp + '-' + item.id}>#{item.id}{item.replayStatus ? ' · ' + item.replayStatus : ''}</Tag>
                      ))}
                    </Space>
                  ),
                },
                {
                  title: '',
                  width: 80,
                  render: (_, run: HistoryRun) => (
                    <Button size="small" type="link" onClick={async () => {
                      const data = await api.historyDetail(run.stamp)
                      setResults(data.results || [])
                      setStamp(data.stamp)
                      if (data.results[0]) setCurrentId(data.results[0].id)
                    }}>查看</Button>
                  ),
                },
              ]}
            />
          </Card>
        </Col>
      </Row>
    </Space>
  )
}
