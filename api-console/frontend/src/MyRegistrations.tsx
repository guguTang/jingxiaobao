import { forwardRef, useEffect, useImperativeHandle, useRef, useState } from 'react'
import { Button, Card, Modal, Space, Spin, Table, message } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import { api } from './api'
import { fmtTime, isWaitingRecord, mineStatusTags } from './activityShared'
import type { MineItem } from './activityShared'
import ActivityDetailPanels from './ActivityDetailPanels'
import type { ActivityDetailPanelsHandle } from './ActivityDetailPanels'

export type MyRegistrationsHandle = { reload: () => Promise<void> }

// 「我的报名」：原来是活动页里的一个页签，现在放到「我的」页面。列表、刷新、打开详情、取消报名及其确认逻辑与原来一致。
const MyRegistrations = forwardRef<MyRegistrationsHandle, { id?: string }>(function MyRegistrations({ id }, ref) {
  const [mine, setMine] = useState<MineItem[]>([])
  const [mineLoading, setMineLoading] = useState(false)
  const panelsRef = useRef<ActivityDetailPanelsHandle>(null)

  const loadMine = async () => {
    setMineLoading(true)
    try {
      const data = await api.activityMine()
      setMine(data.response?.data || [])
    } catch (e) {
      message.error(e instanceof Error ? e.message : '我的活动加载失败')
    } finally {
      setMineLoading(false)
    }
  }

  useEffect(() => {
    loadMine().catch(() => undefined)
  }, [])

  useImperativeHandle(ref, () => ({ reload: loadMine }))

  const openDetail = (activityId: string | number) => panelsRef.current?.openDetail(activityId)

  // 已报名的取消走取消报名接口；候补中的取消走取消候补接口。
  const cancelRegistration = async (record: MineItem) => {
    const { registrationId, activityName } = record
    const waiting = isWaitingRecord(record)
    const label = waiting ? '取消候补' : '取消报名'
    const ok = await new Promise<boolean>((resolve) => {
      Modal.confirm({
        title: '确认' + label + '？',
        content: (activityName ? '「' + activityName + '」' : '') + '会调用真实' + label + '接口。确定要继续吗？',
        okText: '确认' + label,
        okButtonProps: { danger: true },
        cancelText: '返回',
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!ok) return
    try {
      const data = waiting
        ? await api.activityCancelWaiting({ registrationId, confirmWrite: true })
        : await api.activityCancel({ registrationId, confirmWrite: true })
      const code = data.response?.status?.code
      if (code === 200 || code === '200') {
        message.success(waiting ? '已取消候补' : '已取消报名')
        await loadMine()
      } else message.error(data.response?.status?.desc || label + '失败')
    } catch (e: any) {
      message.error(e instanceof Error ? e.message : label + '失败')
    }
  }

  return (
    <Card
      id={id}
      className="mine-card"
      title="我的报名"
      extra={<Button icon={<ReloadOutlined />} onClick={() => loadMine()} loading={mineLoading}>刷新</Button>}
    >
      <Spin spinning={mineLoading}>
        <Table
          rowKey={(r) => String(r.registrationId || r.activityId)}
          dataSource={mine}
          pagination={false}
          locale={{ emptyText: '暂无报名记录' }}
          columns={[
            { title: '活动', dataIndex: 'activityName', render: (t, r) => <a onClick={() => openDetail(r.activityId)}>{t}</a> },
            { title: '园所', dataIndex: 'kindergartenName' },
            { title: '时间', render: (_, r) => fmtTime(r.startTime) + ' ~ ' + fmtTime(r.endTime) },
            { title: '状态', render: (_, r) => <Space wrap size={[4, 4]}>{mineStatusTags(r)}</Space> },
            {
              title: '操作',
              width: 180,
              render: (_, r) => (
                <Space>
                  <Button size="small" onClick={() => openDetail(r.activityId)}>详情</Button>
                  {!r.cancelStatus ? (
                    <Button size="small" danger onClick={() => cancelRegistration(r)}>{isWaitingRecord(r) ? '取消候补' : '取消报名'}</Button>
                  ) : null}
                </Space>
              ),
            },
          ]}
        />
      </Spin>
      <ActivityDetailPanels ref={panelsRef} onRegistered={() => loadMine()} />
    </Card>
  )
})

export default MyRegistrations
