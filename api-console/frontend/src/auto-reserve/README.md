# 自动预约模块

京小宝控制台子模块：按区域和/或园所监控活动，发现可预约（报名或候补）时自动组装并提交报名。

## 目录职责

### 后端（`api-console/backend/`）

| 文件 | 职责 |
|------|------|
| `auto_reserve.go` | HTTP：`/api/auto-reserve/*`（配置、启停、日志、签字图、预填、扫描园所） |
| `auto_reserve_store.go` | 配置与监控日志持久化到 `api-console/auto-reserve/` |
| `auto_reserve_logic.go` | 候补/报名判断、宝宝选择、免责文件 attachmentList、缺项检查 |
| `auto_reserve_monitor.go` | 后台轮询调度、搜索过滤、拉详情、组装/提交报名 |
| `auto_reserve_upload.go` | 把配置的签字 PNG 交给共用上传函数 |
| `signature_upload_lib.go` | 抽出的 TOS 上传实现，报名弹窗与自动预约共用 |

### 前端（`api-console/frontend/src/auto-reserve/`）

| 文件 | 职责 |
|------|------|
| `AutoReservePage.tsx` | 页面：监控开关、区域/园所、报名配置、将使用的值、日志 |
| `types.ts` | 类型 |
| `README.md` | 本说明 |

菜单入口在 `App.tsx`「京小宝」下「自动预约」。API 封装在 `api.ts` 的 `autoReserve*` 方法。

## 真实字段

- **区域**：搜索 body 的 `pcode` / `citycode` / `adcode`（来自 `common/treeRegion`）
- **园所**：搜索结果行的 `orgId` / `orgName`（客户端过滤；无单独园所筛选参数）
- **可预约**：详情 `registerModeOf`——`activityStatus===0` 且在报名期内；`registrationCount >= maxTotalFamilies` 时 `waitingFlag=true`（候补）

## 安全默认

- `dryRun` 默认为 `true`：只发现活动并组装请求，**不**真实报名、**不**上传签名
- 缺关键配置（姓名、身份、电话、地址、区域或园所等）时不会自动提交
- 同一 `activityId` 成功或判定不可约后记入 done，避免重复报名


## 园所列表与活动列表（2026-12-17）

- OrgScanList.tsx：按关键字和所在区域扫描后，把扫到的园所以表格列出，勾选即保存为监控园所（只替换配置里的 orgs）。已保存但不在本次扫描结果里的园所也会列出，标记「已保存，未在本次结果中」。
- ActivityListCard.tsx：活动列表展示，每 8 秒读取后端快照；「只刷新列表」只搜索、不报名。
- 后端 auto_reserve_activities.go：每轮监控扫描后刷新活动列表，保存到 auto-reserve/activities.json；接口 GET /api/auto-reserve/activities、POST /api/auto-reserve/activities/refresh。
- 配置 upcomingWindowHours（小时，默认 24）：列表显示当前可预约的活动（activityStatus=0 且 registrationStartTime <= 现在 <= registrationEndTime），以及报名将在该时长内开始的活动（registrationStartTime 在未来且距现在不超过该小时数）。0 表示只显示当前可预约的。只影响显示。
- 列表只覆盖监控搜索的第一页（50 条），与自动预约本身的搜索范围一致。
