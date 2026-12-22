import { useMemo } from 'react'
import type { ReactNode } from 'react'
import { Button, Card, Descriptions, Image, Space, Tag, Tooltip, Typography, message } from 'antd'
import { DownloadOutlined } from '@ant-design/icons'

const { Text, Paragraph } = Typography

export type DetailData = Record<string, any>
export type MineItem = Record<string, any>

export function detailAchievementId(d: DetailData | null): string {
  if (!d) return ''
  const v = d.achievementId
  if (v == null || v === '' || String(v) === '0') return ''
  return String(d.activityStatus) === '2' ? String(v) : ''
}

type AchievementPhoto = { previewUrl?: string; materialUrl?: string; snapshotCover?: string; materialType?: string }
// achievementPhotos 是 JSON 字符串，数组元素含 previewUrl / materialUrl（小程序用 previewUrl 展示）
function parseAchievementPhotos(v: unknown): AchievementPhoto[] {
  let arr: unknown = v
  if (typeof v === 'string') {
    if (!v.trim()) return []
    try { arr = JSON.parse(v) } catch { return [] }
  }
  if (!Array.isArray(arr)) return []
  return arr.filter((p) => p && typeof p === 'object') as AchievementPhoto[]
}

// 成果图片的原图地址响应头是 Content-Disposition: attachment，直接打开链接会变成下载。
// 所以点击图片改为放大预览，下载只由下载按钮触发：先取回文件再保存，取不到时退回新标签打开（同样会下载）。
function photoFileName(url: string, index: number) {
  let name = ''
  try { name = decodeURIComponent(new URL(url, window.location.href).pathname.split('/').pop() || '') } catch { name = '' }
  if (!name || !/\.[a-z0-9]{2,5}$/i.test(name)) name = '成果照片-' + (index + 1) + '.jpg'
  return name
}

async function downloadAchievementPhoto(url: string, index: number) {
  if (!url) return
  const name = photoFileName(url, index)
  try {
    const res = await fetch(url)
    if (!res.ok) throw new Error('HTTP ' + res.status)
    const blob = await res.blob()
    const obj = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = obj
    a.download = name
    document.body.appendChild(a)
    a.click()
    a.remove()
    window.setTimeout(() => URL.revokeObjectURL(obj), 10000)
  } catch {
    const a = document.createElement('a')
    a.href = url
    a.target = '_blank'
    a.rel = 'noopener noreferrer'
    a.download = name
    document.body.appendChild(a)
    a.click()
    a.remove()
    message.info('已在新标签页打开原图，如未自动保存请在新页面另存')
  }
}

export function fmtTime(v?: number | string | null) {
  if (v == null || v === '') return '-'
  const n = typeof v === 'string' ? Number(v) : v
  if (!Number.isFinite(n) || n <= 0) return String(v)
  const d = new Date(n)
  if (Number.isNaN(d.getTime())) return String(v)
  const p = (x: number) => String(x).padStart(2, '0')
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes())
}

export function detailStatusTags(d: DetailData) {
  const tags: ReactNode[] = []
  const st = d.activityStatus
  // 依据抓包样例：0=未开始，2=已结束；中间值未见可靠名称，按数字展示
  const stName = st === 0 || st === '0' ? '未开始' : st === 2 || st === '2' ? '已结束' : st == null ? '' : '活动状态 ' + st
  if (stName) tags.push(<Tag color={st === 2 || st === '2' ? 'default' : 'blue'} key="st">{stName}</Tag>)
  if (d.registrationFlag) tags.push(<Tag color="cyan" key="rf">允许报名</Tag>)
  else tags.push(<Tag key="rf0">不允许报名</Tag>)
  const urs = d.userRegistrationStatus
  if (urs === 0 || urs === '0') tags.push(<Tag key="urs">未报名</Tag>)
  else if (urs != null) tags.push(<Tag color="green" key="urs">报名状态 {String(urs)}</Tag>)
  if (d.cancelStatus) tags.push(<Tag color="red" key="cancel">已取消</Tag>)
  if (d.waitingCount) tags.push(<Tag color="orange" key="wait">候补 {d.waitingCount}</Tag>)
  const now = Date.now()
  if (d.registrationStartTime && d.registrationEndTime) {
    if (now < d.registrationStartTime) tags.push(<Tag key="win0">报名未开始</Tag>)
    else if (now > d.registrationEndTime) tags.push(<Tag key="win1">报名已结束</Tag>)
    else tags.push(<Tag color="cyan" key="win">报名进行中</Tag>)
  }
  return tags
}

// isWaitingRecord 判断「我的」记录是不是候补：小程序列表项 status 4 候补协调中、5 候补失败；实测候补记录 registrationStatus 为 2 且带 waitingTime。
export function isWaitingRecord(m: MineItem) {
  const st = String(m.status)
  if (st === '4' || st === '5') return true
  if (Number(m.registrationStatus) === 2) return true
  return !!m.waitingTime && Number(m.registrationStatus) !== 1
}

export function mineStatusTags(m: MineItem) {
  const tags: ReactNode[] = []
  const as = m.activityStatus
  tags.push(<Tag color={as === 2 ? 'default' : 'blue'} key="as">{as === 0 ? '活动未开始' : as === 2 ? '活动已结束' : '活动状态 ' + as}</Tag>)
  const rs = m.registrationStatus
  if (isWaitingRecord(m)) tags.push(String(m.status) === '5' ? <Tag color="red" key="rs">候补失败</Tag> : <Tag color="orange" key="rs">候补中</Tag>)
  else if (rs === 1) tags.push(<Tag color="green" key="rs">已报名</Tag>)
  else tags.push(<Tag key="rs">报名状态 {String(rs)}</Tag>)
  if (m.cancelStatus) tags.push(<Tag color="red" key="c">已取消</Tag>)
  return tags
}

// 活动介绍 activityContent 是富文本 HTML（样例都是 <p>…</p>）。渲染前做基本清理：
// 去掉 script/style/iframe 等可执行或嵌入标签，去掉 on* 事件属性和 javascript: 链接。
const DROP_TAGS = new Set(['SCRIPT', 'STYLE', 'IFRAME', 'OBJECT', 'EMBED', 'LINK', 'META', 'BASE', 'FORM', 'INPUT', 'BUTTON', 'TEXTAREA', 'SELECT', 'SVG', 'MATH', 'FRAME', 'FRAMESET', 'APPLET'])

function sanitizeHtml(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  const walk = (node: Element) => {
    for (const child of Array.from(node.children)) {
      if (DROP_TAGS.has(child.tagName)) {
        child.remove()
        continue
      }
      for (const attr of Array.from(child.attributes)) {
        const name = attr.name.toLowerCase()
        const value = attr.value.replace(/[\s\u0000-\u001f]/g, '').toLowerCase()
        if (name.startsWith('on') || name === 'srcdoc' || name === 'formaction') {
          child.removeAttribute(attr.name)
        } else if ((name === 'href' || name === 'src' || name === 'xlink:href' || name === 'action' || name === 'poster') && /^(javascript|vbscript|data:text\/html)/.test(value)) {
          child.removeAttribute(attr.name)
        } else if (name === 'style' && /(expression|javascript:|url\s*\()/.test(value)) {
          child.removeAttribute(attr.name)
        }
      }
      if (child.tagName === 'A') {
        child.setAttribute('target', '_blank')
        child.setAttribute('rel', 'noopener noreferrer')
      }
      walk(child)
    }
  }
  walk(doc.body)
  return doc.body.innerHTML
}

function looksLikeHtml(text: string) {
  return /<\/?[a-zA-Z][^>]*>/.test(text)
}

export function ActivityIntro({ content }: { content: string }) {
  const html = useMemo(() => (looksLikeHtml(content) ? sanitizeHtml(content) : ''), [content])
  if (!looksLikeHtml(content)) {
    return <Paragraph style={{ whiteSpace: 'pre-wrap', marginBottom: 0 }}>{content}</Paragraph>
  }
  return <div className="activity-intro" dangerouslySetInnerHTML={{ __html: html }} />
}

export function AchievementView({ data, achievementId }: { data: Record<string, any>; achievementId: string }) {
  const photos = parseAchievementPhotos(data.achievementPhotos)
  const tags: any[] = Array.isArray(data.displayTags) ? data.displayTags : []
  const time = data.startTimeStr || data.endTimeStr
    ? (data.startTimeStr || fmtTime(data.startTime)) + ' ~ ' + (data.endTimeStr || fmtTime(data.endTime))
    : (data.startTime || data.endTime ? fmtTime(data.startTime) + ' ~ ' + fmtTime(data.endTime) : '-')
  return (
    <Space direction="vertical" size={12} style={{ width: '100%' }}>
      <Space wrap size={[8, 4]} align="center">
        <Text strong style={{ fontSize: 16 }}>{data.activityName || '-'}</Text>
        {data.activityTypeName ? <Tag color="blue">{data.activityTypeName}</Tag> : null}
        {tags.map((t, i) => <Tag key={i}>{typeof t === 'string' ? t : (t?.name || t?.keyName || t?.tagName || '')}</Tag>)}
      </Space>
      <Space size={8} align="center">
        {data.kindergartenAvatar ? <img className="achievement-avatar" src={data.kindergartenAvatar} alt="" /> : null}
        <Text type="secondary">{data.kindergartenName || '-'}</Text>
      </Space>
      <Descriptions column={1} size="small" bordered>
        <Descriptions.Item label="成果 ID">{data.achievementId ?? achievementId}</Descriptions.Item>
        <Descriptions.Item label="活动 ID">{data.activityId ?? '-'}</Descriptions.Item>
        <Descriptions.Item label="活动时间">{time}</Descriptions.Item>
        <Descriptions.Item label="地区">{[data.areaName, data.streetName].filter(Boolean).join(' ') || '-'}</Descriptions.Item>
        <Descriptions.Item label="爱心值">{data.likeCount ?? 0}</Descriptions.Item>
        {data.createTime ? <Descriptions.Item label="发布时间">{data.createTime}</Descriptions.Item> : null}
      </Descriptions>
      {data.achievementText ? (
        <Card size="small" title="成果详情">
          <ActivityIntro content={String(data.achievementText)} />
        </Card>
      ) : null}
      <Card size="small" title={'活动照片（' + photos.length + '）'}>
        {photos.length ? (
          <Image.PreviewGroup
            preview={{
              // 放大预览的工具栏末尾加一个下载按钮，下载当前这张
              actionsRender: (original, info) => (
                <>
                  {original}
                  <Tooltip title="下载">
                    <div
                      className="ant-image-preview-actions-action achievement-preview-download"
                      role="button"
                      aria-label="下载"
                      onClick={() => { void downloadAchievementPhoto(info.image?.url || '', info.current) }}
                    >
                      <DownloadOutlined />
                    </div>
                  </Tooltip>
                </>
              ),
            }}
          >
          <div className="achievement-photos">
            {photos.map((p, i) => {
              const src = p.previewUrl || p.materialUrl || p.snapshotCover || ''
              const full = p.materialUrl || src
              if (!src) return null
              if (p.materialType === 'video' && p.materialUrl) {
                return (
                  <a key={i} className="achievement-photo" href={full} target="_blank" rel="noopener noreferrer">
                    <video src={p.materialUrl} poster={p.snapshotCover || p.previewUrl} controls preload="metadata" />
                  </a>
                )
              }
              return (
                <div key={i} className="achievement-photo">
                  {/* 点击图片：放大预览（多张时可左右切换），不再打开原图链接 */}
                  <Image src={src} alt={'成果照片 ' + (i + 1)} loading="lazy" preview={{ src: full }} />
                  <Tooltip title="下载原图">
                    <Button
                      className="achievement-photo-download"
                      size="small"
                      shape="circle"
                      icon={<DownloadOutlined />}
                      aria-label={'下载成果照片 ' + (i + 1)}
                      onClick={(e) => { e.stopPropagation(); void downloadAchievementPhoto(full, i) }}
                    />
                  </Tooltip>
                </div>
              )
            })}
          </div>
          </Image.PreviewGroup>
        ) : <Text type="secondary">没有照片</Text>}
      </Card>
    </Space>
  )
}
