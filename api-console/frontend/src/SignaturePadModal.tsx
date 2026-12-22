import { useEffect, useRef, useState } from 'react'
import { Button, Modal, Space, message } from 'antd'

// 手写签字画板。对照小程序签字页 signature/index（activity 模式「免责签名」）：
// 黑色笔迹、线宽 8、「重置」清空、「确认提交」导出 png；没画时提示「请先完成签名」。
export default function SignaturePadModal(props: {
  open: boolean
  fileTitle?: string
  onCancel: () => void
  onConfirm: (pngDataUrl: string) => Promise<void>
}) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const drawing = useRef(false)
  const last = useRef<{ x: number; y: number } | null>(null)
  const [hasInk, setHasInk] = useState(false)
  const [busy, setBusy] = useState(false)

  const reset = () => {
    const c = canvasRef.current
    if (!c) return
    const ctx = c.getContext('2d')
    if (!ctx) return
    ctx.save()
    ctx.setTransform(1, 0, 0, 1, 0, 0)
    ctx.clearRect(0, 0, c.width, c.height)
    ctx.restore()
    setHasInk(false)
  }

  useEffect(() => {
    if (!props.open) return
    const t = setTimeout(() => {
      const c = canvasRef.current
      if (!c) return
      const dpr = window.devicePixelRatio || 2
      const rect = c.getBoundingClientRect()
      c.width = Math.round(rect.width * dpr)
      c.height = Math.round(rect.height * dpr)
      const ctx = c.getContext('2d')
      if (!ctx) return
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
      ctx.strokeStyle = '#000000'
      ctx.fillStyle = '#000000'
      ctx.lineWidth = 4
      ctx.lineCap = 'round'
      ctx.lineJoin = 'round'
      setHasInk(false)
    }, 50)
    return () => clearTimeout(t)
  }, [props.open])

  const pos = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const rect = e.currentTarget.getBoundingClientRect()
    return { x: e.clientX - rect.left, y: e.clientY - rect.top }
  }

  const down = (e: React.PointerEvent<HTMLCanvasElement>) => {
    e.currentTarget.setPointerCapture(e.pointerId)
    drawing.current = true
    const p = pos(e)
    last.current = p
    const ctx = e.currentTarget.getContext('2d')
    if (ctx) {
      ctx.beginPath()
      ctx.arc(p.x, p.y, ctx.lineWidth / 2, 0, Math.PI * 2)
      ctx.fill()
    }
    setHasInk(true)
  }
  const move = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!drawing.current || !last.current) return
    const p = pos(e)
    const ctx = e.currentTarget.getContext('2d')
    if (ctx) {
      ctx.beginPath()
      ctx.moveTo(last.current.x, last.current.y)
      ctx.lineTo(p.x, p.y)
      ctx.stroke()
    }
    last.current = p
  }
  const up = () => {
    drawing.current = false
    last.current = null
  }

  const confirm = async () => {
    if (!hasInk) {
      message.warning('请先完成签名')
      return
    }
    const c = canvasRef.current
    if (!c) return
    // 导出白底 png（透明底在部分识别里会变黑底）
    const out = document.createElement('canvas')
    out.width = c.width
    out.height = c.height
    const ctx = out.getContext('2d')
    if (!ctx) return
    ctx.fillStyle = '#ffffff'
    ctx.fillRect(0, 0, out.width, out.height)
    ctx.drawImage(c, 0, 0)
    setBusy(true)
    try {
      await props.onConfirm(out.toDataURL('image/png'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      title={'免责签名' + (props.fileTitle ? '：' + props.fileTitle : '')}
      open={props.open}
      onCancel={props.onCancel}
      destroyOnHidden
      width={680}
      footer={
        <Space>
          <Button onClick={reset} disabled={busy}>重置</Button>
          <Button onClick={props.onCancel} disabled={busy}>取消</Button>
          <Button type="primary" loading={busy} onClick={confirm}>确认提交</Button>
        </Space>
      }
    >
      <div style={{ marginBottom: 8 }}>在下方区域手写签名，写完点「确认提交」。签名会上传并由服务端识别，与家长姓名一致才算签字成功。</div>
      <canvas
        ref={canvasRef}
        style={{ width: '100%', height: 280, border: '1px dashed #999', borderRadius: 6, touchAction: 'none', background: '#fff', display: 'block' }}
        onPointerDown={down}
        onPointerMove={move}
        onPointerUp={up}
        onPointerCancel={up}
        onPointerLeave={up}
      />
    </Modal>
  )
}
