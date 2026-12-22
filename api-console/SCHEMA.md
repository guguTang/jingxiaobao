# 京小宝 api-console 持久化说明

## 数据库

- 默认：**SQLite**，文件 `data/jingxiaobao.db`（相对 api-console 根目录）。
- GORM 兼容 SQLite 与 PostgreSQL。

### SQLite（默认）

```bash
export JXB_DB_DRIVER=sqlite
export JXB_DB_PATH=data/jingxiaobao.db
```

### PostgreSQL

```bash
export JXB_DB_DRIVER=postgres
export JXB_DB_DSN="host=127.0.0.1 user=jxb password=SECRET dbname=jxb port=5432 sslmode=disable TimeZone=Asia/Shanghai"
```

首次启动 AutoMigrate 建表；`meta.files_migrated_v1=done` 未写入时导入旧 JSON（幂等）。导入后原文件保留备份，运行时以数据库为准。

## 主要表

- settings / meta
- auth_profiles
- saved_requests
- request_groups / request_group_items（group_id 空字符串=未分组）
- param_endpoints / deleted_requests
- auto_reserve_jobs（绑定 account_name；签字图 BLOB）
- auto_reserve_job_orgs / auto_reserve_logs / auto_reserve_done / auto_reserve_dry_seen / auto_reserve_activities

replay-results、param-results 仍落磁盘。
