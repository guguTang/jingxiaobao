export type AutoReserveOrg = { orgId: string; orgName: string }

export type AutoReserveJob = {
  id: number
  name: string
  accountName: string
  enabled: boolean
  dryRun: boolean
  intervalSeconds: number
  regionPath: number[]
  regionLabels: string[]
  orgs: AutoReserveOrg[]
  contactName: string
  parentIdentityList: string[]
  signatureImageName?: string
  contactPhone?: string
  address?: string
  district?: string
  provId?: string | number
  cityId?: string | number
  areaId?: string | number
  streetId?: string | number
  upcomingWindowHours?: number
  /** 监控范围里的人员限制：null/undefined 表示不限制 */
  limitChildAge?: number | null
  limitBabyCount?: number | null
  limitParentCount?: number | null
  updatedAt?: string
  hasSignature?: boolean
  /** 账号默认配置来自哪个任务，用于预览该账号签字图 */
  sourceJobId?: number
  signatureTouched?: boolean
}

export type AutoReserveLog = {
  id: string
  at: string
  level: string
  activityId?: string
  activityName?: string
  orgId?: string
  orgName?: string
  waiting?: boolean
  dryRun?: boolean
  message: string
  payloadSummary?: Record<string, unknown>
}

export type AutoReserveMonitor = {
  jobId?: number
  loopRunning: boolean
  enabled?: boolean
  dryRun?: boolean
  intervalSec?: number
  accountName?: string
  lastTick?: string
  lastError?: string
  tickCount?: number
  hasSignature?: boolean
  doneCount?: number
}
