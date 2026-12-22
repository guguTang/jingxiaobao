# 京小宝接口工具

这个目录把原来分开的两部分放在一起，方便后续管理。

```
jingxiaobao/
  README.md
  api-console/     接口记录、回放、改参数请求。原目录名 jingxiaobao-api-replay
    backend/       Go 后端
    frontend/      Vite + React + Ant Design
    records/       已记录的请求
    responses/     抓包时的响应
    captures/      复制过来的 Charles 会话
    legacy/        原来的 Python 服务和页面，备份用
    Makefile       make all-dev 启动，make all-stop 停止
  auth-profile/    从抓包提取登录头，换一份鉴权再调用已记录接口
    auth_profile.py
    profiles/
```

启动接口页面：

```bash
cd /Users/tx/Documents/project/jingxiaobao/api-console
make all-dev
```

页面：http://127.0.0.1:5173/

停止：

```bash
make all-stop
```

换登录鉴权的说明在 `auth-profile/README.md`。

Charles 抓包配置见 `charles-capture.md`。
