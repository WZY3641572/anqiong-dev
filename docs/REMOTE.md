# 远程控制台（GUI 单向通道）

平台的第一层远程执行能力，面向 **Guacamole / VNC / RDP Web** 这类“目标可达、平台不可达”的单向跳板。

## 组成

- `remote-console/server.mjs`：本地无头 Chrome + CDP 侧车，监听 `127.0.0.1:8791`
- `scripts/anqiong-ui-proxy.js`：把 `/remote/*` 转发到 8791，平台同源嵌入
- 平台页面：`#/remote`，侧栏「远程控制台」

## 能力

| 动作 | 说明 |
| --- | --- |
| 打开会话 | 输入 Guacamole / VNC / RDP Web 地址，平台启动无头 Chrome |
| 截图 | 约 1.2s 刷新，保留在平台侧 |
| 点击 | 截图坐标按 1400x900 映射回远程桌面 |
| 文本 | 逐键发送（ASCII，可调延迟）；另有 `Input.insertText` 整段插入，对普通可编辑页面有效，Guacamole 画布可能不转发 |
| 特殊键 | Enter / Tab / Esc / F12 / Ctrl+Space / Ctrl+Shift+J |
| 断开 | 关闭 Chrome 与调试连接 |

## 新会话与诊断（2.3.0）

- 每次连接使用**独立 Chrome 调试端口**，不再固定 9333
- 打开新地址前会结束旧 Chrome **进程树**，等待退出并清理临时 profile
- 顶部提供「新会话」「诊断」：
  - 新会话：关闭旧会话、清空 URL
  - 诊断：返回当前页面 `href/title/ready` 以及目标 HTTP 状态
- 如果页面仍显示旧靶场，点「新会话」再填新地址；不要直接复用旧输入框

## 启动

```bat
scripts\start-remote-console.cmd
```

然后访问 `http://127.0.0.1:8788/#/remote`。

## 通道自检与已知限制

平台内置 `POST /remote/api/guac`，支持 `click / move / keycode / text / probe` 五种原语，直接调用 Guacamole 的 `sendMouseState`、`tunnel.sendMessage`。

`probe` 会回显协议、连接状态和实际下发的隧道消息。真实环境测试结果：

| 检查项 | 结果 |
| --- | --- |
| Guacamole 协议 | vnc |
| 连接状态 | CONNECTED |
| 鼠标事件 | 有效，可点击、可移动光标 |
| `sendKeyEvent(0xFFE3, 0x76)` | 下发为 `key|65507|true` / `key|118|true` |
| 键盘输入 | 无效，远程画面无变化 |

`65507` = `0xFFFF` 是 Guacamole 的“无效键”占位符，说明该 VNC 会话端禁用了键盘输入（Guacamole VNC 侧 `disable-input` / 只读类配置）。这不是平台实现缺陷，属于目标会话的策略限制。

因此当前该目标的可执行面只有：

- 打开 / 关闭会话
- 截图取证
- 鼠标移动与点击
- 键盘原语（通道存在，但该会话不接收）

要恢复键鼠全通道，需要在 Guacamole 侧解除键盘禁用，或改用带控制通道的 RDP 会话。

## 边界

这是 **GUI 通道**，不是命令/HTTP 执行代理。长 payload、输入法和焦点问题仍然存在；平台只保证“动作与截图在平台侧留痕”。要获得稳定的命令/HTTP 面，需要下一层的 Remote Agent：

- Agent 主动回连平台（需要可回连通道）
- 或平台提供一行式引导，由人工在跳板机执行
- Agent 的动作同样经过项目范围、通道能力、审批级别与审计

## 下一步

1. Remote Agent：命令、HTTP、文件读取、截图，结果结构化回传
2. Action Graph：动作 → 证据 → 结论，自动进入报告
3. Planner：根据资产/凭据/战例选择下一动作，不写死题目步骤
