# 用另一个微信登录后的鉴权调用京小宝接口

这个文件夹是独立的，和回放项目 \`/Users/tx/Documents/project/jingxiaobao/api-console/\` 分开。回放项目只读使用，这里不改它。

内容：

- \`README.md\`：本文档
- \`auth_profile.py\`：从 HAR 提取登录头、保存为命名配置、用配置调用已记录接口的工具
- \`profiles/\`：保存的鉴权配置（目录权限 700，文件权限 600）

## 1. 前提

要用另一个微信账号登录后的鉴权来调用这些接口，前提是**对方知情并同意**，或者这份登录态本来就是你有权使用的（例如你自己的另一个账号、公司分配给你测试的账号）。

登录头相当于这个账号的临时身份。拿到以后就能以这个账号的身份查看它的报名、签到等信息，也可能替它报名或取消报名。所以：

- 先征得对方同意，说清楚要调用哪些接口、做什么用。
- 只调用对方同意范围内的接口。报名 \`register\` 和取消报名 \`cancelRegistration\` 会改对方的真实数据，除非对方明确同意，否则不要调用。
- 用完后删除对应的配置文件，并请对方重新登录或退出登录，让旧的登录态失效。
- 不要把配置文件发给别人、提交到代码仓库或贴到聊天里。

本文档不涉及、也不建议从别人的手机、微信本地存储或未经同意的流量里取出凭据。

## 2. 这些接口用什么登录头

已记录的 26 条接口里，业务接口（\`api.3ren.cn\`）带这两个请求头：

| 请求头 | 说明 |
| --- | --- |
| \`Authorization\` | 小程序的登录凭据，较早和较晚的记录里都有。 |
| \`X-DT-accessToken\` | 登录后的访问令牌，15:18 以后的记录里才出现（记录 7–17、21–26）。 |

埋点请求（\`xlog.3ren.cn\`，记录 6、18、19、20）不带这两个头。

另外请求里还有 \`X-DT-clientId\`，它在各条记录里相同，看起来是客户端标识而不是账号登录态，本工具不替换它。

## 3. 做法

### 3.1 取得对方登录后的抓包

在对方同意的前提下，让对方在**已经配置好代理、并且信任抓包证书**的环境里登录微信，打开「育见京小宝」小程序，随便浏览一下需要登录的页面（例如「我的活动」），让小程序发出带登录头的请求。

- 用 Charles：对方操作完后，File → Export Session → HTTP Archive (.har)。
- 用 Proxyman：File → Export → HAR，或者用命令行 \`proxyman-cli export-log --format har --output xxx.har\`。

导出的 HAR 里有完整的登录头，按私密文件对待。

目前 Proxyman 还不能解密 HTTPS（见第 5 节），所以现在实际可用的是 Charles 导出的 HAR。

### 3.2 提取并保存为命名配置

\`\`\`bash
cd /Users/tx/Documents/project/jingxiaobao/auth-profile

python3 auth_profile.py extract \
  --har /path/to/对方的.har \
  --name zhangsan \
  --note "对方同意提供，仅用于 xx 测试"
\`\`\`

工具只看 \`api.3ren.cn\` 的请求，取其中带登录头、时间最晚的一条，保存 \`Authorization\` 和 \`X-DT-accessToken\` 到 \`profiles/zhangsan.json\`，权限 600。

如果一份 HAR 里有多组不同的登录头（例如中途换了账号），工具会列出打码后的候选，可以用 \`--pick first\` 或 \`--pick <序号>\` 选择。

### 3.3 查看已保存的配置

\`\`\`bash
python3 auth_profile.py list
\`\`\`

只显示配置名、来源文件、是否有这两个头、打码后的前后少量字符，不显示完整值。

### 3.4 用这份配置调用已记录的接口

\`\`\`bash
# 列出已记录接口的编号
python3 auth_profile.py records

# 用 zhangsan 的登录态调用 25 号「我的活动列表」
python3 auth_profile.py call --profile zhangsan --id 25

# 覆盖参数：把 16 号的 activityId 改成 44943
python3 auth_profile.py call --profile zhangsan --id 16 --set activityId=44943

# 请求体参数用 body. 前缀，查询参数用 query. 前缀
python3 auth_profile.py call --profile zhangsan --id 7 --set body.pageIndex=2

# 只看将要发送的内容，不发送
python3 auth_profile.py call --profile zhangsan --id 25 --dry-run
\`\`\`

调用时的规则：

- 记录里的其他请求头（User-Agent、Referer、Content-Type 等）保持原样，只把登录头换成配置里的值。
- 配置里有 \`X-DT-accessToken\` 时，替换或补上这个头。
- 配置里没有 \`X-DT-accessToken\` 时，去掉记录里原有的这个头，避免把一个账号的 \`Authorization\` 和另一个账号的令牌混在一起。
- 22 号报名、26 号取消报名会改数据，默认拒绝，返回码 3。确实需要并且对方同意时才加 \`--confirm-write\`。
- 请求不走系统代理，不会被 Proxyman 或 Charles 拦截，也就不会因为它们的证书报错。
- 输出里的登录头、\`api_key\`、手机号、地址、联系人姓名都会打码。\`--save\` 保存的结果文件也是打码后的。

### 3.5 用完以后

\`\`\`bash
rm profiles/zhangsan.json
\`\`\`

## 4. 工具参数

\`\`\`
python3 auth_profile.py [--profiles-dir 目录] [--replay-dir 目录] <子命令> ...

extract --har 文件 --name 名称 [--host api.3ren.cn] [--pick latest|first|序号] [--note 备注] [--force]
list
records
call --profile 名称 --id 编号 [--set [query.|body.]参数=值]... [--omit 参数]...
     [--dry-run] [--confirm-write] [--save] [--max-chars 3000] [--timeout 20]
\`\`\`

## 5. Proxyman 能否代替 Charles

检查时间：2026-12-16 16:30 左右（北京时间）。只做了查看和导出，没有改任何设置。

**结论：Proxyman 已经能接管系统代理、记录流量并导出，但目前还不能解密 HTTPS，所以还不能代替 Charles 抓这个小程序的接口内容，也就不能用来提取登录头。MCP 目前没有启用。**

已经具备的能力：

- Proxyman 26.7.0 已安装在 \`/Applications/Proxyman.app\`，正在运行，监听 9090。
- 系统 HTTP/HTTPS 代理是 \`127.0.0.1:9090\`，也就是 Proxyman。
- \`proxyman-cli export-log --format har\` 能成功导出。16:29 导出的 HAR 有 191 条，其中能看到 16:29:05 左右到 \`api.3ren.cn\`、\`d1.3ren.cn\`、\`xlog.3ren.cn\`、\`servicewechat.com\` 的连接，说明小程序流量确实经过了 Proxyman。
- Proxyman 自带 \`mcp-server\`，程序本身能启动。

目前还不行的地方：

- 导出的 HAR 里 190 条是 CONNECT 隧道，只有 1 条普通 HTTP 请求，没有任何解密后的 HTTPS 请求，也没有任何 \`Authorization\` 头。到 \`api.3ren.cn\` 的都只是 CONNECT，看不到路径、参数和登录头。
- Proxyman 的 \`certificates\` 目录是空的，登录钥匙串和系统钥匙串里都没有找到 Proxyman 证书。Proxyman 本地页面 \`127.0.0.1:10090\` 显示 “Missing Proxyman CA Certificate”。
- 用本工具读取这份 Proxyman 导出时，会提示“只有 CONNECT 说明 HTTPS 没有被解密”。

MCP：

- \`mcp-server\` 能完成 initialize，并列出 119 个工具。
- 实际调用 \`get_version\`、\`get_certificate_status\`、\`get_flows\`、\`get_proxy_status\` 都返回错误：“Proxyman is not running, MCP is stopped, or MCP has been disabled …”。Proxyman 本身在运行，所以原因是 MCP 没有启用。
- \`~/Library/Application Support/com.proxyman.NSProxy/mcp-handshake.json\` 不存在。
- 所以现在还不能通过 MCP 读取 Proxyman 的流量。导出目前用 \`proxyman-cli export-log\` 就可以，不依赖 MCP。

要代替 Charles 还差这些设置（需要你决定后再做，本次没有做）：

1. 在 Proxyman 里安装 CA 证书：Certificate 菜单 → Install Certificate on this Mac，并在钥匙串里设为信任。
2. 对相关域名开启 SSL Proxying，至少包括 \`api.3ren.cn\`，需要的话加上 \`d1.3ren.cn\`、\`xlog.3ren.cn\`。
3. 如果小程序跑在手机或另一台设备上，那台设备也要设置代理并信任 Proxyman 证书。
4. 重新打开小程序操作一次，再导出 HAR，确认里面出现解密后的 \`api.3ren.cn\` 请求，而不是只有 CONNECT。
5. 如果想让外部工具通过 MCP 读取流量，还要在 Proxyman 设置里打开 MCP。

状态变化：16:33 再看时，Proxyman 主程序已经不在运行，只剩它的 HelperTool；Charles 进程仍在运行（15:15 启动）。系统 HTTP/HTTPS/SOCKS 代理已经变成 127.0.0.1:7890，这是 FlClash。这一步不是本次操作做的，本次没有退出 Proxyman，也没有改系统代理。之后要用 Proxyman 抓包，需要先重新打开 Proxyman，并确认系统代理指向它的 9090 端口。上面关于解密和 MCP 的结论来自 16:29 前后 Proxyman 还在运行时的检查和导出。

## 6. 验证记录

- 从 \`/Users/tx/Desktop/charles-capture/live-1520-user.har\` 提取出配置 \`verify-1520-user\`，有 \`Authorization\` 和 \`X-DT-accessToken\`，文件权限 600。
- 从 \`/Users/tx/Documents/project/jingxiaobao/api-console/live-1450.har\` 提取出配置 \`verify-1450\`，只有 \`Authorization\`，文件权限 600。
- 用 \`verify-1520-user\` 调用只读接口 25「我的活动列表」、21「社区代言未读汇总」、16「活动报名详情」（\`activityId\` 改为 44943），都返回 HTTP 200。
- 22、26 在没有 \`--confirm-write\` 时被拒绝，没有发送。
- 这两份抓包里的登录态和记录里保存的是同一个账号，所以线上调用成功说明这份登录态仍然有效，但不能单独证明“换成了另一份登录头”。替换逻辑另外用一个本地假配置、拦截请求不联网的方式验证过：实际要发出的 \`Authorization\` 和 \`X-DT-accessToken\` 等于配置里的值。

这两份验证配置来自你本人已有的抓包，只用于验证工具。不需要时可以删掉。

