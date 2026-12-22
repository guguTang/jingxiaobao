import { useEffect, useState } from 'react'
import { Layout, Menu, Spin, Typography, message } from 'antd'
import { ApiOutlined, MenuFoldOutlined, MenuUnfoldOutlined, PlayCircleOutlined, CalendarOutlined, UserSwitchOutlined, UserOutlined, AppstoreOutlined, FieldTimeOutlined } from '@ant-design/icons'
import { api } from './api'
import type { RequestSummary } from './types'
import DebugPage from './DebugPage'
import ReplayPage from './ReplayPage'
import ActivityPage from './ActivityPage'
import ActivityAuthPanel from './ActivityAuthPanel'
import MinePage from './MinePage'
import AutoReservePage from './auto-reserve/AutoReservePage'

const { Header, Sider, Content } = Layout
const { Text, Title } = Typography

type View = 'debug' | 'replay' | 'activity' | 'mine' | 'auto-reserve' | 'auth'

const VIEW_TITLES: Record<View, string> = {
  debug: '接口调试',
  replay: '接口回放',
  activity: '活动',
  mine: '我的',
  'auto-reserve': '自动预约',
  auth: '登录身份',
}

// #mine-registrations 也打开「我的」，并定位到「我的报名」
function viewFromHash(): View {
  const h = location.hash.replace(/^#/, '')
  if (h === 'mine-registrations') return 'mine'
  return h === 'replay' || h === 'activity' || h === 'mine' || h === 'auto-reserve' || h === 'auth' ? h : 'debug'
}

const VIEWS: View[] = ['debug', 'replay', 'activity', 'mine', 'auto-reserve', 'auth']

export default function App() {
  const [loading, setLoading] = useState(true)
  const [meta, setMeta] = useState({ name: '', appid: '' })
  const [requests, setRequests] = useState<RequestSummary[]>([])
  const [view, setView] = useState<View>(() => viewFromHash())
  const [hash, setHash] = useState(() => location.hash.replace(/^#/, ''))
  const [collapsed, setCollapsed] = useState(false)

  const reloadRequests = async () => {
    const data = await api.listRequests()
    setMeta({ name: data.name || '', appid: data.appid || '' })
    setRequests(data.requests || [])
    return data.requests || []
  }

  useEffect(() => {
    (async () => {
      try {
        await reloadRequests()
      } catch (e) {
        message.error(e instanceof Error ? e.message : '加载失败')
      } finally {
        setLoading(false)
      }
    })()
  }, [])

  useEffect(() => {
    const onHash = () => {
      setView(viewFromHash())
      setHash(location.hash.replace(/^#/, ''))
    }
    window.addEventListener('hashchange', onHash)
    return () => window.removeEventListener('hashchange', onHash)
  }, [])

  const goView = (next: View) => {
    setView(next)
    setHash(next)
    location.hash = next
  }

  if (loading) {
    return <div style={{ padding: 48, textAlign: 'center' }}><Spin size="large" /></div>
  }

  return (
    <Layout className="admin-shell">
      <Sider width={208} collapsedWidth={72} collapsed={collapsed} className="admin-sider" trigger={null}>
        <div className={collapsed ? 'admin-logo collapsed' : 'admin-logo'}>
          <ApiOutlined />
          {collapsed ? null : <span>京小宝接口</span>}
        </div>
        <Menu
          theme="dark"
          mode="inline"
          selectedKeys={[view]}
          defaultOpenKeys={['jxb']}
          onClick={({ key }) => {
            if ((VIEWS as string[]).includes(key)) goView(key as View)
          }}
          items={[
            { key: 'debug', icon: <ApiOutlined />, label: '接口调试' },
            { key: 'replay', icon: <PlayCircleOutlined />, label: '接口回放' },
            {
              key: 'jxb',
              icon: <AppstoreOutlined />,
              label: '京小宝',
              children: [
                { key: 'activity', icon: <CalendarOutlined />, label: '活动' },
                { key: 'mine', icon: <UserOutlined />, label: '我的' },
                { key: 'auto-reserve', icon: <FieldTimeOutlined />, label: '自动预约' },
              ],
            },
            { key: 'auth', icon: <UserSwitchOutlined />, label: '登录身份' },
          ]}
        />
        <button
          type="button"
          className="sider-collapse"
          onClick={() => setCollapsed((v) => !v)}
          aria-label={collapsed ? '展开菜单' : '缩小菜单'}
        >
          {collapsed ? <MenuUnfoldOutlined /> : <MenuFoldOutlined />}
          {collapsed ? null : <span>缩小菜单</span>}
        </button>
      </Sider>
      <Layout>
        <Header className="admin-header">
          <div>
            <Title level={4} style={{ margin: 0 }}>{VIEW_TITLES[view]}</Title>
            <Text type="secondary">{meta.name} · {meta.appid}</Text>
          </div>
        </Header>
        <Content className="admin-content">
          {view === 'debug' ? <DebugPage requests={requests} onChanged={reloadRequests} /> : view === 'replay' ? <ReplayPage requests={requests} /> : view === 'auth' ? <ActivityAuthPanel /> : view === 'mine' ? <MinePage onOpenAuth={() => goView('auth')} focusRegistrations={hash === 'mine-registrations'} /> : view === 'auto-reserve' ? <AutoReservePage /> : <ActivityPage onOpenAuth={() => goView('auth')} />}
        </Content>
      </Layout>
    </Layout>
  )
}
