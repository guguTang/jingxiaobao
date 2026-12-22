export type ParamDef = {
  key: string
  name: string
  location: string
  type: string
  example: unknown
  label: string
  meaning: string
  inferred: boolean
  cache: boolean
  sensitive: boolean
}

export type RequestSummary = {
  id: number
  method: string
  url: string
  kind: string
  capturedAt?: string
  originalStatus?: number
  title?: string
  writesData?: boolean
}

export type RequestDetail = RequestSummary & {
  name?: string
  headers: { name: string; value: string; secret?: boolean }[]
  body?: string | null
  hasBody?: boolean
  originalResponse?: string
  params: ParamDef[]
  otherSamples?: { capturedAt?: string; url?: string; note?: string; response?: string }[]
}

export type Comparison = { same: boolean; diffs: string[] }

export type InvokeResult = {
  id: number
  method: string
  title?: string
  writesData?: boolean
  sentUrl: string
  sentBody?: string | null
  status?: number | null
  error?: string | null
  response?: string
  originalResponse?: string
  comparison?: Comparison
}

export type ReplayResult = {
  id: number
  method: string
  url: string
  originalStatus?: number
  replayStatus?: number | null
  error?: string | null
  droppedAuth?: boolean
  response?: string
  originalResponse?: string
  comparison?: Comparison
}

export type HistoryRun = {
  stamp: string
  count: number
  summary: { id: number; method?: string; url?: string; replayStatus?: number; error?: string | null }[]
}

export type DebugResult = {
  id: number
  method: string
  sentUrl: string
  sentBody?: string | null
  status?: number | null
  error?: string | null
  elapsedMs?: number
  size?: number
  response?: string
  headers?: { name: string; value: string }[]
  droppedAuth?: boolean
  writesData?: boolean
  title?: string
}

export type GroupDef = {
  id: string
  name: string
  items: number[]
}

export type GroupLayout = {
  groups: GroupDef[]
  ungrouped: number[]
}


export type AuthProfileSummary = {
  name: string
  createdAt: string
  note?: string
  sourceFile?: string
  exporter?: string
  hasAuthorization: boolean
  hasXDTAccessToken: boolean
  headers: Record<string, string>
  authFingerprint?: string
  xdtFingerprint?: string
}
