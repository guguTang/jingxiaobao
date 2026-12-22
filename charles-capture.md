# 用 Charles 抓「育见京小宝」小程序

这台 Mac 上的 Charles 是 5.2.3。小程序是「育见京小宝 / 宝贝在家」，AppID `wxa0694812966404bc`。业务接口在 `api.3ren.cn`，埋点在 `xlog.3ren.cn`。

## 每次都要重新配置吗

不用每次从头配。

Charles 根证书只要信任过一次，就会留在钥匙串里。SSL 解密域名也会写进配置文件：

- `/Users/tx/Library/Preferences/com.xk72.charles.config`
- `/Users/tx/Library/Application Support/Charles/profiles/default.cfg.xml`

里面应有：

- `*.3ren.cn`，端口 `443`
- `dl.3ren.cn`，端口 `443`

但重新打开 Charles 之后，窗口里的 Include 列表有可能是空的。2026-12-16 下午就是这样：配置文件里还有这两个域名，正在运行的 SSL Proxying Settings 里 Include 却是空的。这时 Charles 仍然能收到流量，只是 `api.3ren.cn` 会落在 **Encrypted** 里，看不到路径、参数和返回内容。

所以每次打开 Charles 准备抓这个小程序时，先看一眼 Include 列表。列表还在，就不用再加。列表空了，按下面第 3 步补上即可，证书不用重装。

另外，Charles 退出后，系统代理常常会回到 FlClash 的 `127.0.0.1:7890`。下次抓包时要再确认系统代理是否指向 Charles 的 `8888`。

## 每次抓包前检查

1. 打开 Charles。
2. 看菜单 **Proxy**：
   - **macOS Proxy** 要勾上。
   - 如果显示 **Start Recording**，点一下开始录制。正在录制时这里显示的是 **Stop Recording**。
   - 如果显示 **Start SSL Proxying**，点一下打开 SSL 解密。已经打开时显示的是 **Stop SSL Proxying**。
3. 打开 **Proxy → SSL Proxying Settings**。
   - 勾选 **Enable SSL Proxying**。
   - 看 **Include**。应有下面两行，并且前面的勾选是打开的：
     - `*.3ren.cn:443`
     - `dl.3ren.cn:443`
   - 如果没有，点 Include 下面的 **+**，分别填：
     - Host：`*.3ren.cn`，Port：`443`
     - Host：`dl.3ren.cn`，Port：`443`
   - Host 和 Port 要分开填。不要把 `443` 写进 Host，否则会变成 `*.3ren.cn443`，这条规则不会生效。
   - 点 **Done** 保存。
4. 确认系统代理。在终端执行：

```bash
scutil --proxy
```

HTTP 和 HTTPS 都应是开启，地址 `127.0.0.1`，端口 `8888`。如果仍是 `7890`，说明流量还在走 FlClash，回到第 2 步打开 **macOS Proxy**。

5. 打开或刷新「育见京小宝」。解密成功时，请求会出现在 `api.3ren.cn` 下面，能看到方法和路径，例如 `POST /baby-map-center/poi/getSimplePage`。如果 `api.3ren.cn:443` 只出现在 **Encrypted** 里，就是还没解密。

改完 Include 之前已经建立的连接，可能仍停在 Encrypted。刷新小程序，让它重新发请求。

## 证书只需做一次

如果 HTTPS 已经解密，但小程序报证书错误，或者请求失败，再检查 Charles 根证书。

1. Charles 菜单 **Help → SSL Proxying → Install Charles Root Certificate**。
2. 打开「钥匙串访问」，找到 `Charles Proxy CA`。
3. 打开这张证书，把 SSL 设为 **始终信任**。
4. 关掉并重新打开微信和小程序，再刷新一次。

证书已经信任过，就不要重复安装。

## 抓不到时按这个顺序看

1. Charles 是否在运行，并且在监听 `8888`。
2. 系统代理是否是 `127.0.0.1:8888`，而不是 FlClash 的 `7890`。
3. 是否正在录制。
4. SSL Proxying 是否打开。
5. Include 里是否还有 `*.3ren.cn:443` 和 `dl.3ren.cn:443`。
6. 刷新小程序后再看。新请求应出现在对应主机下，而不是只在 **Encrypted**。

## 抓完以后

退出 Charles 后，如果要恢复原来的上网方式，确认系统代理是否回到了 FlClash 的 `127.0.0.1:7890`。不要在还要继续抓包时关掉 Charles 的 macOS Proxy。
