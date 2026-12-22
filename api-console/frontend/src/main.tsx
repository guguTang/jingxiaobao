import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { ConfigProvider } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import App from './App'
import './index.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ConfigProvider
      locale={zhCN}
      theme={{
        token: {
          colorPrimary: '#1677ff',
          borderRadius: 6,
          colorBgLayout: '#f5f7fb',
          fontFamily: '"PingFang SC", "Hiragino Sans GB", sans-serif',
        },
        components: {
          Layout: {
            siderBg: '#0b1f3a',
            headerBg: '#ffffff',
            bodyBg: '#f5f7fb',
          },
          Menu: {
            darkItemBg: '#0b1f3a',
            darkSubMenuItemBg: '#0b1f3a',
            darkItemSelectedBg: '#1677ff',
          },
        },
      }}
    >
      <App />
    </ConfigProvider>
  </StrictMode>,
)
