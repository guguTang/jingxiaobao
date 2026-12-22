import { forwardRef, useEffect, useImperativeHandle, useState } from 'react'
import { useRef } from 'react'
import SignaturePadModal from './SignaturePadModal'
import { Alert, Button, Card, Cascader, Checkbox, Descriptions, Drawer, Empty, Form, Input, Modal, Select, Space, Spin, Tag, message } from 'antd'
import { Typography } from 'antd'
import { api } from './api'

const { Text } = Typography
import { AchievementView, ActivityIntro, detailAchievementId, detailStatusTags, fmtTime } from './activityShared'
import type { DetailData } from './activityShared'

export type ActivityDetailPanelsHandle = {
  openDetail: (activityId: string | number) => Promise<void>
  openAchievement: (achievementId: string, activityName?: string) => Promise<void>
}

// 活动详情抽屉、活动成果抽屉和预约报名弹窗。原来在活动页里，抽出来后活动页和「我的 · 我的报名」共用同一套详情。

// ===== 报名表单辅助（对照小程序报名页 subpack/pages/education-map/activity-detail/sign-up） =====
type RegionNode = { id: number; name: string; districts?: RegionNode[] }
type RegionOption = { value: number; label: string; children?: RegionOption[] }
type BabyItem = Record<string, any>

// 小程序 ParentActivityTypes = ['parent_classroom', 'parent_salon']：这两类是家长活动，报名页不显示、也不要求选择宝宝
const PARENT_ACTIVITY_TYPES = ['parent_classroom', 'parent_salon']

// 活动详情 attachmentList：小程序免责文件。signType 0 勾选同意，1 签字，2 同意/不同意。
type ActivityAttachment = {
  id: number | string
  attachmentName?: string
  attachmentUrl?: string
  previewUrl?: string
  materialType?: string
  signType?: number | string
  attachmentCdnId?: string
}

type AttachmentUiState = {
  completed?: boolean
  agree?: boolean
  unAgree?: boolean
  // signType 1 签字成功后保存的真实字段（对照小程序 disclaimer-popup 收到 onSignatureSaved / onApplySignature 后写入的字段）
  signatureUrl?: string
  personalSignatureId?: string
  watermarkSignatureUrl?: string
  ocrResult?: string
  signSource?: 'hand' | 'personal' | 'image'
}

// 「我的签名」记录（GET personal-sign/front/records 的第一条有 signatureUrl 的记录）
type PersonalSignature = {
  id?: string | number
  userName?: string
  signatureUrl?: string
  watermarkSignatureUrl?: string
  ocrResult?: string
}

function activityAttachments(detail: DetailData | null): ActivityAttachment[] {
  const list = detail?.attachmentList
  return Array.isArray(list) ? list.filter((x: any) => x && x.id != null) : []
}

function attachmentSignType(f: ActivityAttachment): number {
  const n = Number(f.signType)
  return Number.isFinite(n) ? n : 0
}

/** 对照小程序 disclaimer-popup getFileList：已完成的文件才进入提交的 attachmentList */
function buildAttachmentListPayload(
  files: ActivityAttachment[],
  states: Record<string, AttachmentUiState>,
): any[] {
  const out: any[] = []
  for (const f of files) {
    const id = f.id
    const st = states[String(id)] || {}
    const signType = attachmentSignType(f)
    if (signType === 2) {
      if (st.agree || st.unAgree) {
        out.push({ agreeFlag: st.agree ? 1 : 0, attachmentId: id, signatureUrl: '' })
      }
      continue
    }
    // signType 1 只有真正签字成功（拿到签名图地址）才算完成
    if (signType === 1) {
      if (st.completed && st.signatureUrl) {
        out.push({
          attachmentId: id,
          signatureUrl: st.signatureUrl,
          personalSignatureId: st.personalSignatureId || '',
          watermarkSignatureUrl: st.watermarkSignatureUrl || '',
          ocrResult: st.ocrResult || '',
        })
      }
      continue
    }
    if (st.completed) {
      out.push({
        attachmentId: id,
        signatureUrl: '',
        personalSignatureId: '',
        watermarkSignatureUrl: '',
        ocrResult: '',
      })
    }
  }
  return out
}

function attachmentsAllReady(files: ActivityAttachment[], states: Record<string, AttachmentUiState>): boolean {
  if (!files.length) return true
  return buildAttachmentListPayload(files, states).length === files.length
}


function toRegionOptions(nodes: RegionNode[]): RegionOption[] {
  return (nodes || []).map((n) => ({
    value: n.id,
    label: n.name,
    children: n.districts && n.districts.length ? toRegionOptions(n.districts) : undefined,
  }))
}

function regionLabels(options: RegionOption[], path: (number | string)[]): string[] {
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

// 在地区树里找到 ids 对应的路径（按顺序逐级匹配）
function regionPathOf(options: RegionOption[], ids: any[]): number[] {
  const path: number[] = []
  let level: RegionOption[] | undefined = options
  for (const id of ids) {
    if (id == null || id === '' || Number(id) <= 0) break
    const hit: RegionOption | undefined = (level || []).find((o) => String(o.value) === String(id))
    if (!hit) break
    path.push(hit.value)
    level = hit.children
  }
  return path
}

function needsBaby(d: DetailData | null): boolean {
  if (!d) return false
  return !PARENT_ACTIVITY_TYPES.includes(String(d.activityType || '')) && !!Number(d.maxBabiesPerFamily)
}

// 小程序宝宝卡片：没有证件信息、没有真实姓名、未出生、不在适龄范围的宝宝不可选
function babyDisabledReason(b: BabyItem): string {
  if (!(b.certificateNumber || b.certificateImgUrl) || !b.realname) return '身份信息未完善'
  if (!b.bornFlag) return '未出生'
  if (!b.suitableFlag) return '不符合适龄要求'
  return ''
}

function babyGroupKey(b: BabyItem): string {
  return b.groupId != null && b.groupId !== '' ? 'group-' + b.groupId : 'baby-' + b.babyId
}

export type RegisterMode = { waiting: boolean; canSubmit: boolean; label: string; reason: string }

// 候补 / 报名的判断照搬小程序活动详情页底部按钮的计算：
//   full = registrationCount >= maxTotalFamilies
//   已报名(1)/候补中(2) 或 已请求加场 -> 不能再报
//   活动未开始(0)：在报名时间内 -> full 时为「名额已满，候补」，否则「立即预约报名」；报名已结束 -> 求加场；否则未到报名时间
//   活动进行中(1)/已结束(2) -> 求加场
//   进入报名页时 isWait = full，提交时 waitingFlag = isWait
export function registerModeOf(d: DetailData | null): RegisterMode {
  if (!d) return { waiting: false, canSubmit: false, label: '', reason: '' }
  const now = Date.now()
  const status = Number(d.activityStatus)
  const urs = Number(d.userRegistrationStatus)
  const count = Number(d.registrationCount)
  const max = Number(d.maxTotalFamilies)
  const full = Number.isFinite(count) && Number.isFinite(max) && d.maxTotalFamilies != null && count >= max
  const rs = Number(d.registrationStartTime)
  const re = Number(d.registrationEndTime)
  const inRange = !!rs && !!re && now >= rs && now <= re
  if (urs === 1 || urs === 2) return { waiting: full, canSubmit: false, label: urs === 1 ? '已报名' : '候补中', reason: urs === 1 ? '已报名' : '候补中' }
  if (d.userAddRequestFlag) return { waiting: full, canSubmit: false, label: '已请求加场', reason: '已请求加场' }
  if (status === 0) {
    if (inRange) return full
      ? { waiting: true, canSubmit: true, label: '名额已满，候补', reason: '报名人数已达上限，本次提交为候补' }
      : { waiting: false, canSubmit: true, label: '立即预约报名', reason: '名额未满，本次提交为报名' }
    if (re && now > re) return { waiting: full, canSubmit: false, label: '求加场', reason: '报名已结束' }
    return { waiting: full, canSubmit: false, label: '未到报名时间', reason: '未到报名时间' }
  }
  return { waiting: full, canSubmit: false, label: '求加场', reason: status === 2 ? '活动已结束' : '活动已开始' }
}

const ActivityDetailPanels = forwardRef<ActivityDetailPanelsHandle, { onRegistered?: () => void | Promise<void> }>(function ActivityDetailPanels({ onRegistered }, ref) {
  const [detailOpen, setDetailOpen] = useState(false)
  const [detailLoading, setDetailLoading] = useState(false)
  const [detail, setDetail] = useState<DetailData | null>(null)
  const [detailId, setDetailId] = useState<string>('')
  const [registerOpen, setRegisterOpen] = useState(false)
  const [attachmentStates, setAttachmentStates] = useState<Record<string, AttachmentUiState>>({})
  const [personalSignature, setPersonalSignature] = useState<PersonalSignature | null>(null)
  const [signPadFor, setSignPadFor] = useState<ActivityAttachment | null>(null)
  // 指定图片作为签名：选图后先预览，确认后走与手写相同的上传和识别
  const imageInputRef = useRef<HTMLInputElement | null>(null)
  const imageTargetRef = useRef<ActivityAttachment | null>(null)
  const [imagePick, setImagePick] = useState<{ file: ActivityAttachment; dataUrl: string; name: string } | null>(null)
  const [imageBusy, setImageBusy] = useState(false)
  const [registerBusy, setRegisterBusy] = useState(false)
  const [identities, setIdentities] = useState<{ name: string; code: string }[]>([])
  const [form] = Form.useForm()
  const contactNameWatch = Form.useWatch('contactName', form)
  const [regionOptions, setRegionOptions] = useState<RegionOption[]>([])
  const [babies, setBabies] = useState<BabyItem[]>([])
  const [babiesLoading, setBabiesLoading] = useState(false)
  const [babiesError, setBabiesError] = useState('')
  const [registerLoading, setRegisterLoading] = useState(false)
  const [achOpen, setAchOpen] = useState(false)
  const [achLoading, setAchLoading] = useState(false)
  const [achId, setAchId] = useState('')
  const [achName, setAchName] = useState('')
  const [ach, setAch] = useState<Record<string, any> | null>(null)
  const [achError, setAchError] = useState('')
  const [achMeta, setAchMeta] = useState('')

  useEffect(() => {
    api.activityIdentities().then((d) => setIdentities(d.response?.data || [])).catch(() => undefined)
  }, [])

  const openDetail = async (activityId: string | number) => {
    setDetailId(String(activityId))
    setDetailOpen(true)
    setDetailLoading(true)
    setDetail(null)
    try {
      const data = await api.activityDetail(activityId)
      setDetail(data.response?.data || null)
      if (!data.response?.data) message.warning(data.response?.status?.desc || '详情为空')
    } catch (e) {
      message.error(e instanceof Error ? e.message : '详情加载失败')
    } finally {
      setDetailLoading(false)
    }
  }

  const openAchievement = async (achievementId: string, activityName?: string) => {
    setAchId(achievementId)
    setAchName(activityName || '')
    setAchOpen(true)
    setAchLoading(true)
    setAch(null)
    setAchError('')
    setAchMeta('')
    try {
      const data = await api.activityAchievement(achievementId)
      const resp = data.response || {}
      const code = resp.status?.code
      setAchMeta('成果复用已保存接口 #' + data.templateId + ' · HTTP ' + data.httpStatus + ' · achievementId=' + achievementId)
      if (code != null && code !== 200 && code !== '200') {
        setAchError(resp.status?.desc || resp.msg || '成果加载失败')
      } else if (!resp.data) {
        setAchError('没有成果内容')
      } else {
        setAch(resp.data)
      }
    } catch (e) {
      setAchError(e instanceof Error ? e.message : '成果加载失败')
    } finally {
      setAchLoading(false)
    }
  }

  useImperativeHandle(ref, () => ({ openDetail, openAchievement }))

  const registerMode = registerModeOf(detail)
  const showBaby = needsBaby(detail)
  const maxParents = Number(detail?.maxParentsPerFamily) || 0
  const maxBabies = Number(detail?.maxBabiesPerFamily) || 0

  const openRegister = async () => {
    if (!detail) return
    setRegisterLoading(true)
    let last: any = null
    try {
      const d = await api.activityLastRegistration()
      last = d.response?.data || null
    } catch { /* optional */ }
    let options = regionOptions
    if (!options.length) {
      try {
        const d = await api.activityRegions()
        options = toRegionOptions(d.response?.data || [])
        setRegionOptions(options)
      } catch { /* 地区加载失败时级联为空 */ }
    }
    // 身份类型每次打开都重新取，保证用的是「获取家长与宝宝身份类型列表」的最新结果
    let ids = identities
    try {
      const d = await api.activityIdentities()
      if (Array.isArray(d.response?.data)) { ids = d.response.data; setIdentities(ids) }
    } catch { /* 保留之前加载的 */ }
    let babyList: BabyItem[] = []
    if (needsBaby(detail)) {
      setBabiesLoading(true)
      setBabiesError('')
      try {
        const d = await api.activityBabies(detail.id, detail.suitableAge)
        const code = d.response?.status?.code
        if (code != null && code !== 200 && code !== '200') setBabiesError(d.response?.status?.desc || '宝宝列表加载失败')
        const list = Array.isArray(d.response?.data) ? d.response.data : []
        // 小程序只列出已出生的宝宝
        babyList = list.filter((b: BabyItem) => !!b.bornFlag)
        setBabies(babyList)
      } catch (e) {
        setBabies([])
        setBabiesError(e instanceof Error ? e.message : '宝宝列表加载失败')
      } finally {
        setBabiesLoading(false)
      }
    } else {
      setBabies([])
      setBabiesError('')
    }
    // 选择宝宝默认选中列表里第一个可选的宝宝（资料不全、未出生、不适龄的不选）
    const firstSelectableBaby = babyList.find((b) => !babyDisabledReason(b))
    const defaultBabyIds = firstSelectableBaby ? [firstSelectableBaby.babyId] : []
    // 参加活动的家长默认选中当前登录账号自己的身份：
    // 「我的 · 获取家长信息」（#29 parent/get）的 identity / identityName，对应「获取家长与宝宝身份类型列表」里的一项
    let accountIdentity = ''
    try {
      const d = await api.mineParentInfo()
      const info = d.response?.data || {}
      const code = info.identity != null ? String(info.identity) : ''
      const name = info.identityName != null ? String(info.identityName) : ''
      const hit = ids.find((i) => code && String(i.code) === code) || ids.find((i) => name && String(i.name) === name)
      if (hit) accountIdentity = String(hit.code)
    } catch { /* 取不到账号身份时不默认选 */ }
    // 区域/街道：小程序用上次报名信息预填
    const lastPath = last ? regionPathOf(options, [last.provId, last.cityId, last.areaId, last.streetId]) : []
    const lastIds = last?.parentIdentityList?.map((x: any) => x.code || x).filter(Boolean)
    form.resetFields()
    form.setFieldsValue({
      activityId: detail.id,
      babyIdList: defaultBabyIds,
      contactName: last?.contactName || '',
      contactPhone: last?.contactPhone || '',
      parentIdentityList: accountIdentity ? [accountIdentity] : lastIds && lastIds.length ? lastIds.slice(0, maxParents > 0 ? maxParents : undefined) : [],
      regionPath: lastPath.length ? lastPath : undefined,
      address: last?.address || '',
    })
    void ids
    // 免责文件勾选/同意状态每次打开重新开始（对照小程序报名页）
    const files = activityAttachments(detail)
    const nextStates: Record<string, AttachmentUiState> = {}
    for (const f of files) nextStates[String(f.id)] = {}
    setAttachmentStates(nextStates)
    // 有需要签字的文件时，读取账号已保存的个人签名（小程序 getSignatureData：records 里第一条有 signatureUrl 的记录）
    setPersonalSignature(null)
    if (files.some((f) => attachmentSignType(f) === 1)) {
      try {
        const d = await api.signatureRecords()
        const data = d.response?.data
        const first = Array.isArray(data) ? data[0] : data
        if (first && first.signatureUrl) setPersonalSignature(first)
      } catch { /* 取不到已有签名时只能手写 */ }
    }
    setRegisterLoading(false)
    setRegisterOpen(true)
  }

  // 手写签字：上传画布 png -> signatureUrl，再调用 register/ocr/result 校验；sameResult 为真才算签字成功
  const submitHandSignature = async (pngDataUrl: string) => {
    await submitSignatureImage(signPadFor, pngDataUrl, 'hand')
  }

  // 手写和指定图片共用：上传 png 得到 signatureUrl，再识别；识别通过后按小程序签字成功的字段记录
  const submitSignatureImage = async (f: ActivityAttachment | null, pngDataUrl: string, source: 'hand' | 'image'): Promise<boolean> => {
    if (!f) return false
    const contactName = String(form.getFieldValue('contactName') || '').trim()
    if (!contactName) {
      message.warning('请先填写家长姓名，签名识别要和家长姓名比对')
      return false
    }
    try {
      const up = await api.signatureUpload(pngDataUrl)
      const signatureUrl = up.signatureUrl
      if (!signatureUrl) throw new Error('上传签名没有返回地址')
      const ocr = await api.signatureOcr({ contactName, signatureUrl })
      const resp = ocr.response || {}
      const code = resp.status?.code ?? resp.code
      const data = resp.data
      if (code != null && code !== 200 && code !== '200') {
        message.error(resp.status?.desc || resp.msg || '签名保存失败')
        return false
      }
      if (!data || !data.sameResult) {
        message.error('签名识别失败，请重试')
        return false
      }
      const id = String(f.id)
      setAttachmentStates((prev) => ({
        ...prev,
        [id]: {
          ...prev[id],
          completed: true,
          signatureUrl,
          // 小程序 activity 模式的 onSignatureSaved 只带回 signatureUrl 和 ocrResult
          personalSignatureId: '',
          watermarkSignatureUrl: '',
          ocrResult: data.ocrResult || '',
          signSource: source,
        },
      }))
      setSignPadFor(null)
      message.success('签名保存成功')
      return true
    } catch (e: any) {
      message.error(e instanceof Error ? e.message : '保存签名失败，请重试')
      return false
    }
  }

  // 把用户选的图片转成 png（上传接口按小程序一样上传 png）
  const fileToPngDataUrl = (file: File) => new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(new Error('读取图片失败'))
    reader.onload = () => {
      const img = new Image()
      img.onerror = () => reject(new Error('图片无法解析，请换一张'))
      img.onload = () => {
        const c = document.createElement('canvas')
        c.width = img.naturalWidth
        c.height = img.naturalHeight
        const ctx = c.getContext('2d')
        if (!ctx) { reject(new Error('无法处理图片')); return }
        ctx.fillStyle = '#ffffff'
        ctx.fillRect(0, 0, c.width, c.height)
        ctx.drawImage(img, 0, 0)
        resolve(c.toDataURL('image/png'))
      }
      img.src = String(reader.result || '')
    }
    reader.readAsDataURL(file)
  })

  const onSignatureImageChosen = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files && e.target.files[0]
    e.target.value = ''
    const target = imageTargetRef.current
    if (!file || !target) return
    if (!/^image\//.test(file.type)) {
      message.warning('请选择图片文件')
      return
    }
    try {
      const dataUrl = await fileToPngDataUrl(file)
      setImagePick({ file: target, dataUrl, name: file.name })
    } catch (err: any) {
      message.error(err instanceof Error ? err.message : '读取图片失败')
    }
  }

  const confirmSignatureImage = async () => {
    if (!imagePick) return
    setImageBusy(true)
    try {
      const ok = await submitSignatureImage(imagePick.file, imagePick.dataUrl, 'image')
      if (ok) setImagePick(null)
    } finally {
      setImageBusy(false)
    }
  }

  // 套用已有个人签名：小程序 my-signature（apply 模式）要求签约家长姓名与报名家长姓名一致
  const applyPersonalSignature = (f: ActivityAttachment) => {
    const ps = personalSignature
    if (!ps || !ps.signatureUrl) {
      message.warning('暂无可用签名')
      return
    }
    const contactName = String(form.getFieldValue('contactName') || '').trim()
    if (String(ps.userName || '') !== contactName) {
      message.warning('报名家长姓名与签约家长姓名不一致，请核对信息')
      return
    }
    const id = String(f.id)
    setAttachmentStates((prev) => ({
      ...prev,
      [id]: {
        ...prev[id],
        completed: true,
        signatureUrl: ps.signatureUrl || '',
        personalSignatureId: ps.id != null ? String(ps.id) : '',
        watermarkSignatureUrl: ps.watermarkSignatureUrl || '',
        ocrResult: ps.ocrResult || '',
        signSource: 'personal',
      },
    }))
  }

  const buildRegisterPayload = (values: any) => {
    const path: number[] = values.regionPath || []
    const labels = regionLabels(regionOptions, path)
    return {
      activityId: values.activityId,
      babyIdList: showBaby ? (values.babyIdList || []) : [],
      contactName: String(values.contactName || '').trim(),
      contactPhone: String(values.contactPhone || '').trim(),
      parentIdentityList: values.parentIdentityList || [],
      // 小程序地区选择器回填的 district 是各级名称用空格连接（RegionPicker 的 address）
      district: labels.join(' '),
      provId: path[0] ?? '',
      cityId: path[1] ?? '',
      areaId: path[2] ?? '',
      streetId: path[3] ?? '',
      address: String(values.address || '').trim(),
      waitingFlag: registerModeOf(detail).waiting,
      attachmentList: buildAttachmentListPayload(activityAttachments(detail), attachmentStates),
    }
  }

  const submitRegister = async () => {
    let values: any
    try { values = await form.validateFields() } catch { return }
    const files = activityAttachments(detail)
    if (!attachmentsAllReady(files, attachmentStates)) {
      message.warning('请阅读并同意所有免责文件')
      return
    }
    const mode = registerModeOf(detail)
    const payload = buildRegisterPayload(values)
    const ok = await new Promise<boolean>((resolve) => {
      Modal.confirm({
        title: mode.waiting ? '确认提交候补？' : '确认提交报名？',
        content: (mode.waiting ? '本次为候补。' : '本次为报名。') + '会调用真实报名接口，修改真实报名数据。确定要继续吗？',
        okText: mode.waiting ? '确认提交候补' : '确认报名',
        okButtonProps: { danger: true },
        cancelText: '取消',
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!ok) return
    setRegisterBusy(true)
    try {
      const data = await api.activityRegister({ ...payload, confirmWrite: true })
      const code = data.response?.status?.code
      if (code === 200 || code === '200') {
        message.success(mode.waiting ? '提交候补成功' : '报名成功')
        setRegisterOpen(false)
        await openDetail(values.activityId)
        if (onRegistered) await onRegistered()
      } else {
        message.error(data.response?.status?.desc || '报名失败')
      }
    } catch (e: any) {
      if (e?.needConfirm) message.error(e.message)
      else message.error(e instanceof Error ? e.message : '报名失败')
    } finally {
      setRegisterBusy(false)
    }
  }

  return (
    <>
        <Drawer
          title={detail?.activityName || '活动详情'}
          width={720}
          open={detailOpen}
          onClose={() => setDetailOpen(false)}
          extra={
            <Space>
              {detailAchievementId(detail) ? (
                <Button onClick={() => openAchievement(detailAchievementId(detail), detail?.activityName)}>活动成果</Button>
              ) : null}
              {detail && !detail.cancelStatus && (detail.userRegistrationStatus === 0 || detail.userRegistrationStatus === '0') ? (
                <Button type="primary" loading={registerLoading} onClick={() => openRegister()}>{registerMode.waiting && registerMode.canSubmit ? '名额已满，候补' : '预约报名'}</Button>
              ) : null}
            </Space>
          }
        >
          <Spin spinning={detailLoading}>
            {!detail ? <Empty description={detailLoading ? '加载中' : '没有详情'} /> : (
              <Space direction="vertical" size={12} style={{ width: '100%' }}>
                <Space wrap>{detailStatusTags(detail)}</Space>
                <Text type="secondary">状态依据：活动状态（样例 0 未开始 / 2 已结束）、是否允许报名、用户报名状态、候补人数、报名起止时间。</Text>
                {detail.backgroundImage || detail.bannerUrl ? (
                  <div className="activity-detail-cover"><img src={detail.backgroundImage || detail.bannerUrl} alt={detail.activityName || '活动封面'} /></div>
                ) : null}
                <Descriptions column={1} size="small" bordered>
                  <Descriptions.Item label="活动 ID">{detail.id || detailId}</Descriptions.Item>
                  <Descriptions.Item label="园所">{detail.kindergartenName || '-'}</Descriptions.Item>
                  <Descriptions.Item label="适龄">{detail.suitableAgeDesc || detail.suitableAge || '-'}</Descriptions.Item>
                  <Descriptions.Item label="最多孩子人数">{detail.maxBabiesPerFamily ?? '-'}</Descriptions.Item>
                  <Descriptions.Item label="最多家长人数">{detail.maxParentsPerFamily ?? '-'}</Descriptions.Item>
                  <Descriptions.Item label="类型">{detail.activityTypeDesc || detail.activityType || '-'}</Descriptions.Item>
                  <Descriptions.Item label="主题">{detail.activityThemeMenu || (detail.activityThemes || []).map((t: any) => t.name).join('、') || '-'}</Descriptions.Item>
                  <Descriptions.Item label="活动时间">{detail.startTimeString || fmtTime(detail.startTime)} ~ {detail.endTimeString || fmtTime(detail.endTime)}</Descriptions.Item>
                  <Descriptions.Item label="报名时间">{detail.registrationStartTimeString || fmtTime(detail.registrationStartTime)} ~ {detail.registrationEndTimeString || fmtTime(detail.registrationEndTime)}</Descriptions.Item>
                  <Descriptions.Item label="名额">已报 {detail.registrationCount ?? '-'} / 上限 {detail.maxParentsCount ?? detail.maxTotalFamilies ?? '-'}</Descriptions.Item>
                  <Descriptions.Item label="候补人数">{detail.waitingCount ?? 0}</Descriptions.Item>
                  <Descriptions.Item label="时长（分钟）">{detail.activityDuration ?? '-'}</Descriptions.Item>
                </Descriptions>
                {detail.activityContent ? (
                  <Card size="small" title="活动介绍">
                    <ActivityIntro content={String(detail.activityContent)} />
                  </Card>
                ) : null}
              </Space>
            )}
          </Spin>
        </Drawer>

        <Drawer
          title={'活动成果' + (ach?.activityName || achName ? '：' + (ach?.activityName || achName) : '')}
          width={760}
          open={achOpen}
          onClose={() => setAchOpen(false)}
        >
          <Spin spinning={achLoading}>
            {achMeta ? <div style={{ marginBottom: 8 }}><Text type="secondary">{achMeta}</Text></div> : null}
            {achError ? <Alert type="warning" showIcon message={achError} /> : null}
            {!ach && !achError ? <Empty description={achLoading ? '加载中' : '没有成果'} /> : null}
            {ach ? <AchievementView data={ach} achievementId={achId} /> : null}
          </Spin>
        </Drawer>

        <Modal
          title={registerMode.waiting ? '候补报名' : '活动报名'}
          open={registerOpen}
          onCancel={() => { setRegisterOpen(false); setAttachmentStates({}) }}
          onOk={() => submitRegister()}
          confirmLoading={registerBusy}
          okText={registerMode.waiting ? '确认提交候补' : '确认预约报名'}
          cancelText="取消"
          destroyOnHidden
          width={560}
          // 弹窗高度不超过视口：标题和底部按钮固定，内容在弹窗内部滚动
          style={{ top: 24, paddingBottom: 0 }}
          styles={{
            container: { maxHeight: 'calc(100vh - 48px)', display: 'flex', flexDirection: 'column', overflow: 'hidden' },
            header: { flexShrink: 0 },
            body: { flex: '1 1 auto', minHeight: 0, overflowY: 'auto' },
            footer: { flexShrink: 0 },
          }}
        >
          <Alert
            type={registerMode.waiting ? 'warning' : 'info'}
            showIcon
            style={{ marginBottom: 12 }}
            message={
              <Space size={8} wrap>
                {registerMode.canSubmit ? (
                  <>
                    <span>本次提交：</span>
                    <Tag color={registerMode.waiting ? 'orange' : 'blue'}>{registerMode.waiting ? '候补' : '报名'}</Tag>
                    <span>{registerMode.reason}</span>
                  </>
                ) : (
                  <>
                    <span>按当前名额，若能提交则为：</span>
                    <Tag color={registerMode.waiting ? 'orange' : 'blue'}>{registerMode.waiting ? '候补' : '报名'}</Tag>
                  </>
                )}
                <span>（已报 {detail?.registrationCount ?? '-'} / 上限 {detail?.maxTotalFamilies ?? '-'}）</span>
              </Space>
            }
            description="报名还是候补由活动当前名额自动判断，不能手动切换。提交前会再确认一次，确认后才会调用真实报名接口。"
          />
          {!registerMode.canSubmit && registerMode.label ? (
            <Alert type="error" showIcon style={{ marginBottom: 12 }} message={'按小程序的规则，当前状态不能报名：' + registerMode.reason} />
          ) : null}
          <Form form={form} layout="vertical">
            <Form.Item name="activityId" label="活动 ID" rules={[{ required: true }]}><Input disabled /></Form.Item>
            {showBaby ? (
              <Form.Item
                name="babyIdList"
                label={'选择宝宝' + (detail?.suitableAgeDesc ? '（适龄 ' + detail.suitableAgeDesc + '）' : '') + (maxBabies > 0 ? '，最多 ' + maxBabies + ' 个名额' : '')}
                rules={[{
                  validator: (_, v: any[]) => {
                    const sel = babies.filter((b) => (v || []).some((x) => String(x) === String(b.babyId)))
                    if (sel.length < 1) return Promise.reject(new Error('请选择宝宝'))
                    const groups = new Set(sel.map(babyGroupKey))
                    if (maxBabies > 0 && groups.size > maxBabies) return Promise.reject(new Error('最多可选 ' + maxBabies + ' 个名额，多胞胎同组算 1 个'))
                    return Promise.resolve()
                  },
                }]}
              >
                <Checkbox.Group style={{ width: '100%' }}>
                  <Spin spinning={babiesLoading}>
                    {babiesError ? <Alert type="warning" showIcon message={'宝宝列表加载失败：' + babiesError} /> : null}
                    {!babiesLoading && !babiesError && babies.length === 0 ? <span>没有可选的宝宝</span> : null}
                    <Space direction="vertical" size={4}>
                      {babies.map((b) => {
                        const reason = babyDisabledReason(b)
                        return (
                          <Checkbox key={String(b.babyId)} value={b.babyId} disabled={!!reason}>
                            <Space size={6} wrap>
                              <span>{b.nickname || '宝宝 ' + b.babyId}</span>
                              {b.age ? <span>{b.age}</span> : null}
                              {b.groupId != null && b.groupId !== '' ? <Tag>{b.multipleBirthGroupName || '多胞胎'}</Tag> : null}
                              {reason ? <Tag>{reason}</Tag> : null}
                            </Space>
                          </Checkbox>
                        )
                      })}
                    </Space>
                  </Spin>
                </Checkbox.Group>
              </Form.Item>
            ) : null}
            <Form.Item name="contactName" label="家长姓名" rules={[{ required: true, whitespace: true, message: '请输入家长姓名' }]}><Input placeholder="请输入家长姓名" /></Form.Item>
            <Form.Item name="contactPhone" label="联系电话" rules={[
              { required: true, whitespace: true, message: '请输入联系电话' },
              { pattern: /^1[3-9]\d{9}$/, message: '请输入正确的手机号' },
            ]}><Input placeholder="请输入联系电话" maxLength={11} /></Form.Item>
            <Form.Item
              name="parentIdentityList"
              label={'参加活动的家长' + (maxParents > 0 ? '（最多 ' + maxParents + ' 位）' : '')}
              rules={[
                { required: true, message: '请选择参加活动的家长' },
                {
                  validator: (_, v: string[]) => (maxParents > 0 && (v || []).length > maxParents)
                    ? Promise.reject(new Error('最多选择 ' + maxParents + ' 位家长'))
                    : Promise.resolve(),
                },
              ]}
            >
              <Select
                mode="multiple"
                placeholder="请选择参加活动的家长"
                maxCount={maxParents > 0 ? maxParents : undefined}
                options={identities.map((i) => ({ value: i.code, label: i.name }))}
                notFoundContent={identities.length ? undefined : '身份类型列表为空'}
              />
            </Form.Item>
            <Form.Item
              name="regionPath"
              label="选择区域街道"
              rules={[{
                validator: (_, v: number[]) => {
                  if (!v || !v.length) return Promise.reject(new Error('请选择区域/街道'))
                  const labels = regionLabels(regionOptions, v)
                  // 选到的最后一级还有下级时，说明没选到街道
                  let level: RegionOption[] | undefined = regionOptions
                  let node: RegionOption | undefined
                  for (const x of v) { node = (level || []).find((o) => String(o.value) === String(x)); level = node?.children }
                  if (labels.length !== v.length || (node?.children && node.children.length)) return Promise.reject(new Error('请选择到街道'))
                  return Promise.resolve()
                },
              }]}
            >
              <Cascader
                options={regionOptions}
                placeholder="请选择区域/街道"
                showSearch
                displayRender={(labels) => labels.join(' / ')}
                style={{ width: '100%' }}
              />
            </Form.Item>
            <Form.Item name="address" label="家庭详细住址" rules={[{ required: true, whitespace: true, message: '请输入家庭详细住址' }]}><Input.TextArea rows={2} placeholder="请输入家庭详细住址" /></Form.Item>
            {activityAttachments(detail).length ? (
              <Form.Item
                label="免责文件"
                required
                validateStatus={attachmentsAllReady(activityAttachments(detail), attachmentStates) ? 'success' : 'warning'}
                help={
                  activityAttachments(detail).some((f) => attachmentSignType(f) === 1)
                    ? '含需签字的文件：点「去签字」手写签名，或套用账号已保存的个人签名；全部完成后再提交'
                    : '请阅读并勾选同意全部免责文件后再提交'
                }
              >
                <Space direction="vertical" size={10} style={{ width: '100%' }}>
                  {detail?.disclaimerContent ? (
                    <Alert type="info" showIcon message={String(detail.disclaimerContent)} />
                  ) : null}
                  {activityAttachments(detail).map((f) => {
                    const id = String(f.id)
                    const st = attachmentStates[id] || {}
                    const signType = attachmentSignType(f)
                    const preview = f.previewUrl || f.attachmentUrl || ''
                    const title = f.attachmentName || ('附件 ' + id)
                    return (
                      <Card key={id} size="small" styles={{ body: { padding: 12 } }}>
                        <Space direction="vertical" size={8} style={{ width: '100%' }}>
                          <Space wrap size={8}>
                            <Tag>{signType === 1 ? '需签字' : signType === 2 ? '同意/不同意' : '勾选同意'}</Tag>
                            <span>{title}</span>
                            {preview ? (
                              <a href={preview} target="_blank" rel="noreferrer">预览 / 打开</a>
                            ) : null}
                          </Space>
                          {signType === 0 ? (
                            <Checkbox
                              checked={!!st.completed}
                              onChange={(e) => setAttachmentStates((prev) => ({
                                ...prev,
                                [id]: { ...prev[id], completed: e.target.checked },
                              }))}
                            >
                              我已阅读并同意
                            </Checkbox>
                          ) : null}
                          {signType === 2 ? (
                            <Space wrap>
                              <Checkbox
                                checked={!!st.agree}
                                onChange={(e) => {
                                  const checked = e.target.checked
                                  setAttachmentStates((prev) => ({
                                    ...prev,
                                    [id]: { ...prev[id], agree: checked, unAgree: checked ? false : prev[id]?.unAgree },
                                  }))
                                }}
                              >
                                同意
                              </Checkbox>
                              <Checkbox
                                checked={!!st.unAgree}
                                onChange={(e) => {
                                  const checked = e.target.checked
                                  setAttachmentStates((prev) => ({
                                    ...prev,
                                    [id]: { ...prev[id], unAgree: checked, agree: checked ? false : prev[id]?.agree },
                                  }))
                                }}
                              >
                                不同意
                              </Checkbox>
                            </Space>
                          ) : null}
                          {signType === 1 ? (
                            <Space direction="vertical" size={6} style={{ width: '100%' }}>
                              <Space wrap size={8}>
                                {personalSignature?.signatureUrl && !st.completed ? (
                                  <Button size="small" onClick={() => applyPersonalSignature(f)}>使用已有签名</Button>
                                ) : null}
                                {!personalSignature?.signatureUrl ? (
                                  <Button size="small" onClick={() => {
                                    if (!String(form.getFieldValue('contactName') || '').trim()) {
                                      message.warning('请先填写家长姓名，签名识别要和家长姓名比对')
                                      return
                                    }
                                    imageTargetRef.current = f
                                    imageInputRef.current?.click()
                                  }}>选择图片</Button>
                                ) : null}
                                <Button size="small" type={st.completed ? 'default' : 'primary'} onClick={() => {
                                  if (!String(form.getFieldValue('contactName') || '').trim()) {
                                    message.warning('请先填写家长姓名，签名识别要和家长姓名比对')
                                    return
                                  }
                                  setSignPadFor(f)
                                }}>
                                  {st.completed ? '重新签字' : '去签字'}
                                </Button>
                                {st.completed ? <Tag color="green">{st.signSource === 'personal' ? '已签字（已有签名）' : st.signSource === 'image' ? '已签字（指定图片）' : '已签字'}</Tag> : <Tag>未签字</Tag>}
                              </Space>
                              {st.completed && (st.watermarkSignatureUrl || st.signatureUrl) ? (
                                <img
                                  src={st.watermarkSignatureUrl || st.signatureUrl}
                                  alt="签名"
                                  style={{ maxHeight: 64, maxWidth: 220, border: '1px solid #eee', background: '#fff' }}
                                />
                              ) : null}
                              {personalSignature?.signatureUrl && !st.completed ? (
                                <span style={{ color: '#888' }}>
                                  账号已有个人签名（签约家长：{personalSignature.userName || '-'}）。套用时要求与当前家长姓名「{String(contactNameWatch || '').trim() || '未填写'}」一致。
                                </span>
                              ) : null}
                            </Space>
                          ) : null}
                          {signType !== 0 && signType !== 1 && signType !== 2 ? (
                            <Alert type="error" showIcon message={'未知 signType：' + signType} />
                          ) : null}
                        </Space>
                      </Card>
                    )
                  })}
                </Space>
              </Form.Item>
            ) : null}
          </Form>
        </Modal>
        <input
          ref={imageInputRef}
          type="file"
          accept="image/*"
          style={{ display: 'none' }}
          onChange={onSignatureImageChosen}
        />
        <Modal
          title={'用指定图片签字' + (imagePick?.file.attachmentName ? '：' + imagePick.file.attachmentName : '')}
          open={!!imagePick}
          onCancel={() => { if (!imageBusy) setImagePick(null) }}
          destroyOnHidden
          width={560}
          footer={
            <Space>
              <Button disabled={imageBusy} onClick={() => { setImagePick(null); imageInputRef.current?.click() }}>重新选择</Button>
              <Button disabled={imageBusy} onClick={() => setImagePick(null)}>取消</Button>
              <Button type="primary" loading={imageBusy} onClick={confirmSignatureImage}>确认提交</Button>
            </Space>
          }
        >
          <div style={{ marginBottom: 8 }}>预览：{imagePick?.name}。确认后会上传这张图片，并由服务端识别，与家长姓名一致才算签字成功。</div>
          {imagePick ? (
            <img src={imagePick.dataUrl} alt="签名图片预览" style={{ maxWidth: '100%', maxHeight: 320, border: '1px dashed #999', background: '#fff' }} />
          ) : null}
        </Modal>
        <SignaturePadModal
          open={!!signPadFor}
          fileTitle={signPadFor?.attachmentName}
          onCancel={() => setSignPadFor(null)}
          onConfirm={submitHandSignature}
        />
    </>
  )
})

export default ActivityDetailPanels
