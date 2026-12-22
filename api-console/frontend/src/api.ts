async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const res = await fetch(path, options)
  const data = await res.json()
  if (!res.ok) {
    const err = new Error((data && data.error) || '请求失败') as Error & { needConfirm?: boolean; status?: number }
    err.needConfirm = !!(data && data.needConfirm)
    err.status = res.status
    throw err
  }
  return data as T
}

export const api = {
  getGroups: () => request<import('./types').GroupLayout>('/api/groups'),
  saveGroups: (layout: import('./types').GroupLayout) =>
    request<import('./types').GroupLayout>('/api/groups', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(layout),
    }),
  listRequests: () => request<{ appid?: string; name?: string; requests: import('./types').RequestSummary[] }>('/api/requests'),
  getRequest: (id: number) => request<import('./types').RequestDetail>('/api/requests/' + id),
  history: () => request<{ runs: import('./types').HistoryRun[] }>('/api/history'),
  historyDetail: (stamp: string) => request<{ stamp: string; results: import('./types').ReplayResult[] }>('/api/history/' + stamp),
  replay: (body: { ids: number[]; overrides?: Record<string, { url?: string; body?: string }>; confirmWrite?: boolean }) =>
    request<{ stamp: string; results: import('./types').ReplayResult[] }>('/api/replay', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  invoke: (body: { id: number; params: Record<string, string>; omit: string[]; confirmWrite?: boolean }) =>
    request<import('./types').InvokeResult>('/api/invoke', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  createFromCurl: (curl: string, title?: string) =>
    request<{ ok: boolean; id: number; method: string; url: string; title?: string }>('/api/requests', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ curl, title: title || '' }),
    }),
  deleteRequest: (id: number) =>
    request<{ ok: boolean; id: number }>('/api/requests/' + id, { method: 'DELETE' }),
  renameRequest: (id: number, title: string) =>
    request<{ ok: boolean; id: number; title: string }>('/api/requests/' + id, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ title }),
    }),
  saveRequest: (id: number, body: {
    method: string
    url: string
    headers: { name: string; value: string; enabled: boolean }[]
    body: string | null
  }) =>
    request<{ ok: boolean; id: number }>('/api/requests/' + id, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  debug: (body: {
    id: number
    method: string
    url: string
    headers: { name: string; value: string; enabled: boolean }[]
    body: string | null
    confirmWrite?: boolean
  }) =>
    request<import('./types').DebugResult>('/api/debug', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  activityMeta: () => request<{ templates: Record<string, { id: number; method: string; url: string; title: string } | null> }>('/api/activity/meta'),
  activitySearch: (body: Record<string, unknown>) =>
    request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/search', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  activityDetail: (activityId: string | number) =>
    request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/detail?activityId=' + encodeURIComponent(String(activityId))),
  activityAchievement: (achievementId: string | number) =>
    request<{ templateId: number; httpStatus: number; achievementId: string; response: any }>('/api/activity/achievement?achievementId=' + encodeURIComponent(String(achievementId))),
  activityRegions: () => request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/regions'),
  activityMine: () => request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/mine'),
  activityBabies: (activityId: string | number, suitableAge?: string) =>
    request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/babies?activityId=' + encodeURIComponent(String(activityId)) + '&suitableAge=' + encodeURIComponent(String(suitableAge || ''))),
  activityIdentities: () => request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/identities'),
  activityLastRegistration: () => request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/lastRegistration'),
  activityRegister: (body: Record<string, unknown>) =>
    request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/register', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  signatureRecords: () => request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/signatureRecords'),
  signatureUpload: (pngBase64: string) =>
    request<{ signatureUrl: string; key: string; host: string; size: number }>('/api/activity/signatureUpload', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ pngBase64 }),
    }),
  signatureOcr: (body: { contactName: string; signatureUrl: string }) =>
    request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/signatureOcr', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  activityCancel: (body: { registrationId: string | number; confirmWrite?: boolean }) =>
    request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/cancel', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  activityCancelWaiting: (body: { registrationId: string | number; confirmWrite?: boolean }) =>
    request<{ templateId: number; httpStatus: number; response: any }>('/api/activity/cancelWaiting', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),

  mineParentStatus: () => request<{ templateId: number; httpStatus: number; response: any }>('/api/mine/parentStatus'),
  mineParentInfo: () => request<{ templateId: number; httpStatus: number; response: any }>('/api/mine/parentInfo'),
  mineActivities: (status?: number) =>
    request<{ templateId: number; httpStatus: number; response: any }>('/api/mine/activities' + (status == null ? '' : '?status=' + status)),

  activityAuthList: () =>
    request<{
      profilesDir: string
      current: any
      profiles: import('./types').AuthProfileSummary[]
      guide: string[]
    }>('/api/activity/auth'),
  activityAuthSetCurrent: (name: string) =>
    request<{
      profilesDir: string
      current: any
      profiles: import('./types').AuthProfileSummary[]
      guide: string[]
    }>('/api/activity/auth/current', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name }),
    }),
  activityAuthImport: (form: FormData) =>
    request<{ ok: boolean; profile: import('./types').AuthProfileSummary; path: string }>('/api/activity/auth/import', {
      method: 'POST',
      body: form,
    }),
  activityAuthValidate: () =>
    request<{
      ok: boolean
      profile: string
      mode: string
      applied: string[]
      fingerprints: Record<string, string>
      httpStatus: number
      bizCode?: string
      bizDesc?: string
      error?: string
      response?: any
      templateId?: number
    }>('/api/activity/auth/validate', { method: 'POST' }),

autoReserveOverview: (account?: string) =>
  request<{ jobs: import('./auto-reserve/types').AutoReserveJob[]; monitors: import('./auto-reserve/types').AutoReserveMonitor[]; enabledCount: number; db?: { driver: string; sqlitePath?: string } }>(
    '/api/auto-reserve/status' + (account ? ('?account=' + encodeURIComponent(account)) : ''),
  ),
autoReserveProfiles: () =>
  request<{ profiles: { name: string; note?: string }[]; current: string }>('/api/auto-reserve/profiles'),
autoReserveJobs: (account?: string) =>
  request<{ jobs: import('./auto-reserve/types').AutoReserveJob[] }>(
    '/api/auto-reserve/jobs' + (account ? ('?account=' + encodeURIComponent(account)) : ''),
  ),
autoReserveJob: (id: number) =>
  request<{ job: import('./auto-reserve/types').AutoReserveJob; monitor: import('./auto-reserve/types').AutoReserveMonitor; missing: string[]; missingIfSign: string[] }>(
    '/api/auto-reserve/jobs/' + id,
  ),
autoReserveCreateJob: (body: Partial<import('./auto-reserve/types').AutoReserveJob>) =>
  request<{ ok: boolean; job: import('./auto-reserve/types').AutoReserveJob }>('/api/auto-reserve/jobs', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  }),
autoReserveUpdateJob: (id: number, body: Partial<import('./auto-reserve/types').AutoReserveJob>) =>
  request<{ ok: boolean; job: import('./auto-reserve/types').AutoReserveJob; monitor: import('./auto-reserve/types').AutoReserveMonitor }>(
    '/api/auto-reserve/jobs/' + id, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) },
  ),
autoReserveDeleteJob: (id: number) =>
  request<{ ok: boolean }>('/api/auto-reserve/jobs/' + id, { method: 'DELETE' }),
autoReserveStartJob: (id: number) =>
  request<{ ok: boolean; job: import('./auto-reserve/types').AutoReserveJob; monitor: import('./auto-reserve/types').AutoReserveMonitor }>(
    '/api/auto-reserve/jobs/' + id + '/start', { method: 'POST' },
  ),
autoReserveStopJob: (id: number) =>
  request<{ ok: boolean; job: import('./auto-reserve/types').AutoReserveJob; monitor: import('./auto-reserve/types').AutoReserveMonitor }>(
    '/api/auto-reserve/jobs/' + id + '/stop', { method: 'POST' },
  ),
autoReserveRunOnceJob: (id: number) =>
  request<{ ok: boolean }>('/api/auto-reserve/jobs/' + id + '/run-once', { method: 'POST' }),
autoReserveJobLogs: (id: number) =>
  request<{ logs: import('./auto-reserve/types').AutoReserveLog[]; total?: number }>('/api/auto-reserve/jobs/' + id + '/logs'),
autoReserveDeleteJobLog: (id: number, logId: string) =>
  request<{ ok: boolean; deleted: number }>('/api/auto-reserve/jobs/' + id + '/logs/' + encodeURIComponent(logId), { method: 'DELETE' }),
autoReserveJobPrefill: (id: number) =>
  request<Record<string, unknown>>('/api/auto-reserve/jobs/' + id + '/prefill'),
autoReserveJobScanOrgs: (id: number, body: { regionPath?: number[]; keywords?: string }) =>
  request<{ orgs: (import('./auto-reserve/types').AutoReserveOrg & { nameMatch?: boolean; activityCount?: number; activities?: import('./auto-reserve/ActivityListCard').AutoReserveOrgActivity[] })[]; rowCount: number; total?: number; pages?: number; truncated?: boolean; keywords?: string }>(
    '/api/auto-reserve/jobs/' + id + '/scan-orgs', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) },
  ),
autoReserveJobUploadSignature: (id: number, file: File) => {
  const fd = new FormData()
  fd.append('file', file)
  return request<{ ok: boolean; signatureImageName: string; size: number }>('/api/auto-reserve/jobs/' + id + '/signature', { method: 'POST', body: fd })
},
autoReserveJobDeleteSignature: (id: number) =>
  request<{ ok: boolean }>('/api/auto-reserve/jobs/' + id + '/signature', { method: 'DELETE' }),
autoReserveJobActivities: (id: number) =>
  request<{ snapshot: import('./auto-reserve/ActivityListCard').AutoReserveActivitySnapshot; upcomingWindowHours: number }>(
    '/api/auto-reserve/jobs/' + id + '/activities',
  ),
autoReserveJobActivitiesRefresh: (id: number) =>
  request<{ snapshot: import('./auto-reserve/ActivityListCard').AutoReserveActivitySnapshot; upcomingWindowHours: number }>(
    '/api/auto-reserve/jobs/' + id + '/activities/refresh', { method: 'POST' },
  ),
autoReserveAccountPrefill: (account: string) =>
  request<Record<string, unknown>>('/api/auto-reserve/account-prefill?account=' + encodeURIComponent(account)),
autoReserveAccountDefaults: (account: string) =>
  request<{ defaults: import('./auto-reserve/types').AutoReserveJob | null }>(
    '/api/auto-reserve/account-defaults/' + encodeURIComponent(account),
  ),
autoReserveClearJobDone: (id: number) =>
  request<{ ok: boolean }>('/api/auto-reserve/jobs/' + id + '/clear-done', { method: 'POST' }),
autoReserveClearJobLogs: (id: number) =>
  request<{ ok: boolean; deleted?: number }>('/api/auto-reserve/jobs/' + id + '/clear-logs', { method: 'POST' }),

}
