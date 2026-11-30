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
| 文本 | 普通模式逐键发送；Guacamole 兼容模式走 X11 keysym 原始隧道，支持 Windows/Linux 锁屏登录 |
| 特殊键 | 普通模式 Enter / Tab / Esc / F12；兼容模式 Enter / Tab / Esc / 组合键 |
| 断开 | 关闭 Chrome 与调试连接 |

## 启动

```bat
scripts\start-remote-console.cmd
```

然后访问 `http://127.0.0.1:8788/#/remote`。

## 任意比赛入口

远程控制台不绑定某个赛题或某个 Guacamole 实例。任何以 HTTP(S) 暴露的比赛入口都可以直接粘贴连接：

- Guacamole 的 `#/client/...` 会话 URL（含一次性 token）
- VNC / RDP / SSH 的 Web 网关页面
- 普通 Web 控制台、赛事平台、跳板页面
- Windows 或 Linux 桌面，只要入口是浏览器可达的

工具栏的「保存入口」把名称和 URL 保存在**本机浏览器 localStorage**，用于多场比赛之间快速切换；不写入项目、数据库或 Git。含 token 的 URL 也建议赛后清理浏览器存储。密码不保存，登录时通过「兼容键盘」临时发送。

连接完成后会自动做一次无副作用的入口探测：

- 存在 Guacamole 管理对象：显示协议（vnc/rdp/ssh）并启用兼容键盘
- 普通网页：显示为浏览器入口，使用普通键盘模式

## 通道自检与兼容模式

平台内置 `POST /remote/api/guac`，支持 `click / move / keycode / text / key / combo / info / probe`，直接调用 Guacamole 的 `sendMouseState`、`tunnel.sendMessage`。`info` 只读取协议/连接状态，不发送按键，用于入口自动识别。

`info` 只读协议与连接状态，不发送按键；UI 的「通道探测」走这条路径。`probe` 仍保留给需要检查 Guacamole 键值映射的场景，它会显式发送 `Ctrl+V` 组合键，不作为日常探测按钮。真实环境测试结果：

| 检查项 | 结果 |
| --- | --- |
| Guacamole 协议 | vnc |
| 连接状态 | CONNECTED |
| 鼠标事件 | 有效，可点击、可移动光标 |
| 浏览器键盘事件 | 部分 VNC 会话会映射成 `0xFFFF` 无效键 |
| 兼容模式 X11 keysym | 有效，已验证 Enter、数字/字母、Ctrl+Esc |
| Windows 锁屏登录 | 已验证 Administrator 登录 |

### 为什么需要兼容模式

Guacamole 的浏览器端 `sendKeyEvent` 在部分 VNC 会话会被服务端策略或键值转换拦截，表现为 `key|65507` / `0xFFFF`，画面没有输入。平台现在保留普通键盘事件，同时新增 **Guacamole 原始 X11 keysym 通道**：

- 文本：按字符映射 X11 keysym；大写和需要 Shift 的符号自动组合 Shift
- 命名键：Enter / Tab / Esc / Backspace / Delete / 方向键 / Home / End / PageUp / PageDown / F1–F12
- 组合键：Control / Shift / Alt / Meta + 任意键
- UI：远程控制台右侧「兼容键盘」「兼容键」「兼容组合键」

这层对 Windows 和 Linux 的 VNC/X11 会话通用；RDP/SSH 页面仍可优先使用普通模式。密码只在当前会话中发送，不落盘、不写入项目配置。

`65507` / `0xFFFF` 是 Guacamole 的“无效键”占位符，不代表平台通道缺失；用兼容模式可以绕过该键值转换。

## 边界

这是 **GUI 通道**，不是命令/HTTP 执行代理。长 payload、输入法和焦点问题仍然存在；平台只保证“动作与截图在平台侧留痕”。要获得稳定的命令/HTTP 面，需要下一层的 Remote Agent：

- Agent 主动回连平台（需要可回连通道）
- 或平台提供一行式引导，由人工在跳板机执行
- Agent 的动作同样经过项目范围、通道能力、审批级别与审计

## 下一步

1. Remote Agent：命令、HTTP、文件读取、截图，结果结构化回传
2. Action Graph：动作 → 证据 → 结论，自动进入报告
3. Planner：根据资产/凭据/战例选择下一动作，不写死题目步骤
