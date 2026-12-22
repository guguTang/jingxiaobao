# 育见京小宝接口记录、回放与参数请求

小程序 appid：`wxa0694812966404bc`。抓包记录在 `index.json` / `records/` / `responses/`，目前共 26 条。

本目录已用 **Golang 后端 + Vite/React/Ant Design 前端** 重构本地工具；原来的 `server.py`、`params.py`、`web/` 仍保留作备份，不再作为默认启动方式。

## 技术栈

- 前端：Vite + React + TypeScript + **Ant Design**（适合管理端/后台类界面）
- 后端：Go（`backend/`），热更新用 air
- 开发：`make all-dev` 同时启动前后端，都支持热更新

## 快速开始

```bash
cd /Users/tx/Documents/project/jingxiaobao/api-console
make all-dev
```

- 前端页面：http://127.0.0.1:5173/
- 后端 API：http://127.0.0.1:8765/ （例如 `/api/requests`）
- 前端通过 Vite 代理把 `/api` 转到 8765
- 在前台看两边日志；**Ctrl-C 会停掉前端和后端**

若本机还没有 air：

```bash
go install github.com/air-verse/air@latest
```

`make all-dev` 也会在缺少 air 时自动安装。若旧的 Python 服务仍占 8765，`make all-dev` 会先调用 `./stop.sh`。

### 其他 make 目标

```bash
make backend-dev    # 只起 Go 热更新
make frontend-dev   # 只起 Vite
make build          # 构建 frontend/dist 与 backend/bin/jxb-api
make stop-python    # 停旧 Python 服务
make help
```

## 页面用法

1. 左侧是已记录接口列表（含标题、「新增」「会改数据」、埋点标记）。
2. 点开一条后，上方是**参数表**：名称、位置、类型、抓包样例、中文语义、本次请求的值。
3. 改参数后点「用这些参数请求」；取消某行勾选表示这次不带该参数；「恢复抓包参数」还原。
4. 下方仍可改地址/请求体后做**原样回放**（回放选中 / 回放当前）。
5. 22 报名、26 取消报名会改真实数据：页面确认 + 服务端拒绝无确认标记的写请求。
6. 回放历史在左下角。

## 敏感信息

- Authorization、`X-DT-accessToken`、埋点 `api_key` 在页面和 API 响应里隐藏。
- 电话、地址在参数样例、请求体展示、响应展示里隐藏。
- **磁盘上的 `records/` 不改**；真正发出请求时仍用记录里的原始值。
- 日志不打印这些值。

## 目录结构

```
api-console/
  Makefile
  scripts/dev.sh
  backend/           # Go API（air 热更新）
  frontend/          # Vite + React + Ant Design
  index.json         # 接口索引（1–26）
  records/ responses/
  params.py params.json server.py web/   # Python 旧实现备份
  replay-results/ param-results/
```

## 已记录接口摘要

- 1–20：live-1450 与较早 live-1520
- 21–26：用户 15:30 保存的 live-1520 新增业务接口（未读汇总、报名、签到二维码、报名详情、我的活动、取消报名）

参数语义见 `params.json`；Go 运行时从 `backend/params.go` 识别。Python 的 `write_params.py` 仍可用。
