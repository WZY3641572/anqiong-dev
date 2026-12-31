# 更新日志

## 4.16.5（2026-12-31）

- **修复 SSH 等非 HTTP 入口被任务目标校验误拒**：`validateTaskTargets` 对所有带 scheme 的 target 都调用只允许 http/https 的 `Scope.CheckURL`，导致 xt练习题 `智珩构建执行中心` 的 `ssh://ctf@10.30.15.1:38573` 在启动前就被判“题目目标不在项目授权范围”，autopilot 重试同一题并空转。现在 http/https 仍走 `CheckURL`，其他 scheme 解析 host/port 后用同一项目的 `CheckHost`/`CheckHostPort` 校验授权范围与端口约束，保持安全边界且可调度 SSH 题。
- **默认执行白名单补充远程访问工具**：`ANQIONG_EXEC_ALLOW` 默认值加入 `ssh/scp/sshpass`，让 SSH 场景题可由 `exec_command` 直接交互（仍受项目 scope 的 host/port 预检约束）。
- **回归测试**：新增 `TestValidateTaskTargetsAcceptsScopedSSHURL`，验证授权范围内的 SSH 入口通过、越界端口和越界主机会被拒绝。

## 4.16.4（2026-12-31）

- **修复 Windows `exec_command` 引号被转义导致 `python -c "..."` 全部语法错误**：旧实现用 `exec.CommandContext(ctx, "cmd", "/C", command)`，Go 的 MSVC 风格参数转义会把内嵌双引号变成 `\"`，而 cmd.exe 不识别反斜杠转义；模型执行 `python3 -c "import os;..."` 时 Python 实际收到以字面双引号开头的参数，持续报 `SyntaxError: unterminated string literal`（xt练习题 运行中 30 分钟内出现 46 次命令报错，大量 token/轮次被浪费）。新增平台相关的 `newShellCommand`：Windows 通过 `SysProcAttr.CmdLine` 直接传递 `cmd.exe /d /s /c "<原命令>"`，保留模型给出的引号与管道语法；非 Windows 仍走 `/bin/sh -c`。
- **回归测试**：新增 `TestExecWindowsPreservesQuotedArguments`，在 Windows 上验证 `exec_command` 执行 `python -c "print(...)"` 返回正常结果而非 SyntaxError。

## 4.16.3（2026-12-31）

- **修复预置 Target 的未启动题被公平轮转队列丢弃/停摆**：v4.16.2 的 `promoteNeverStartedChallenges` 只保留 `TaskID=="" && Target==""` 的题，导致赛事导入时已带固定入口（内部平台场景地址、本地附件地址）但从未派过任务的题被从队列中静默删除；自动解题补槽时空槽无法再启动新题（xt练习题 19 题实测在首轮结束后 active=2 卡住）。现在以 `TaskID` 是否为空判断从未启动，并在重排时完整保留三类题（从未启动 → 已尝试且有 Target → 已尝试且无 Target），`hasNeverStartedChallenge` 同步修正。
- **修复非 TSecBench 静态赛事收尾误调用远端 close 并清空入口**：`ParseGuide` 会为任意指南文本默认填充 TSecBench 的 close 路径，导致 Local 静态赛事每轮结束时向本地附件/判题服务 POST close 得到 404，且失败题不会重新入队；修复后仅在 TSec 平台或指南显式给出 `/challenges/close` 契约时才调用远端 close，Local 静态赛事收尾不发送远端请求并保留预置 Target，动态容器赛事仍按原逻辑清空旧地址。
- **回归测试**：扩展 `TestPromoteNeverStartedChallengesAfterRotation` 覆盖预置 Target 的未启动题；新增 `TestCloseLocalChallengeKeepsStaticTargetWithoutRemotePost` 与 `TestCloseTSecChallengeStillCallsRemoteClose`。

## 4.16.2（2026-12-30）

- **修复从未启动题在补槽退避期间仍被已尝试题抢占槽位**：v4.16.1 只在任务收尾批处理结束后提升一次未启动题，并且把带 `Target` 的已尝试题排在未启动题之前；run 83439 实测 10:41Z 释放 3 个槽位后，pace-21/22 在 409/503 退避后被轮转到队尾，3 个已尝试题随即占满槽位直到终局，两题仍是 0 任务。现在 `promoteNeverStartedChallenges` 将从未启动题置于队首，其次才是带 `Target` 的已尝试题和其余已尝试题。
- **每次补槽都重新提升**：`fill()` 一旦有空槽且队列仍有从未启动题，就在补槽前再次调用提升（3 分钟窗口内），避免一次 409/503 退避后就永久失去优先权；窗口只在真正有空槽时计时，超过窗口仍允许其他题推进，防止单题平台异常冻结并发。窗口结束或未启动题清零后状态复位。
- **回归测试**：更新 `TestPromoteNeverStartedChallengesAfterRotation`，验证未启动题排在可复用 Target 题之前、409 退避到队尾后再次提升可恢复队首，并覆盖 `hasNeverStartedChallenge` 边界。

## 4.16.1（2026-12-30）

- **修复从未启动题在多次 409/503 退避后被永久压在队尾**：run 83439 中 pace-21、pace-22 整场 0 任务、0 token；复盘发现首轮派题虽会把 `TaskID` 为空的题排在前面，但一旦它连续遇到远端 409/503 被轮转到队尾，后续每次任务收尾只把续跑题继续追加到队尾，队首始终是已尝试题，未启动题直到赛程结束都没有再获得补槽机会。新增 `promoteNeverStartedChallenges`，在公平轮转每次有任务结束、重新补槽前稳定分区：保留已有 `Target` 的可复用容器题最优先，其后是将从未启动过的题（`TaskID` 为空）恢复到所有已尝试题之前，最后是已尝试题且保持各自相对顺序；409/503 退避额度沿用现有每轮重置逻辑，不会让单题永久阻塞队列。
- **回归测试**：新增 `TestPromoteNeverStartedChallengesAfterRotation`，覆盖已有 `Target` 优先、从未启动题恢复队首、已尝试题顺序保持与空队列边界。

## 4.16.0（2026-12-30）

- **指纹识别热路径提速百倍**：`internal/scan/fingerprint.go` 改为预分类 matcher、编译期从正则语法树推导必要字面量；新增 `internal/scan/prefilter.go`，把所有正文规则的必要字面量合并为一棵 Aho-Corasick 自动机，对响应正文只扫描一次（扫描时就地折叠 ASCII 大小写，不复制正文），未命中必要字面量的规则直接跳过正则。当前实现与旧全量正则扫描在同一份 HTML 样本上的基准约为 **16–17 µs/op 对 1.83–1.97 ms/op（约 110–124 倍）**；无必要的 header 拼接排序与正文小写副本，所有指纹语义保持不变。
- **模型调用连接池复用**：新增 `internal/ai/http_client.go`，OpenAI/Anthropic/Gemini 共用调优后的 `http.Transport`（`MaxIdleConns=100`、`MaxIdleConnsPerHost=20`、`IdleConnTimeout=90s`、`ForceAttemptHTTP2`），替换每次请求新建 `http.Client` 导致的高轮次重复 TCP/TLS 握手；保留单次请求超时语义，并新增连接复用测试。
- **热路径去重复编译与 UTF-8 健壮性**：`redactEnvConfig` 的赋值正则、`competitionSituation` 的 flag 数量正则、标题空白正则均改为包级预编译（`redactEnvConfig` 微基准约 25 倍）；`normalizeTitle` 与 `truncate` 改为按 rune 边界截断，修复多字节中文被截成非法 UTF-8 的潜在问题；`truncate` 显式处理 `n<=0`。
- **SQL 聚合减少往返**：`Store.Counts` 将原先 6 次 findings 查询（总数 + 5 个 severity）合并为 1 条 `SUM(CASE ...)` 聚合查询，与 assets 查询共 2 次 SQLite 往返，字段语义不变。
- **回归测试与基准**：新增 `internal/scan/perf_regression_test.go`，覆盖 UTF-8 截断、去敏、全部指纹预过滤样本通过性、自动机必要字面量完整性、ASCII 大小写折叠、`DetectTech` 确定性与多项优化前后对照基准。

## 4.12.9（2026-12-29）

- **修复无 target 题在 409 背压下永久饥渴**：实盘 run 82084 中 pace-22 自导入起 `target` 为空且 `updated_at` 从未变化，最终 0 个任务、0 token、0/3 flag。根因是被排到队列尾部的未启动题每次轮到时都需要 `/start`，若撞上另一个容器刚关闭、远端名额尚未释放的瞬时 409，就被重新放到队尾；等它下次再轮到又撞上同样的关闭窗口，直到赛事结束。现在对原本无 target 的题，409 时先留在队首并在短退避（2 秒）后优先重试最多 3 次，仍失败才退回队尾，既避免被反复挤到最后，也不长期阻塞其他题。
- **修正 start 失败计数重复扣减**：原 409 分支在进入失败处理时已经 `attempted--`，随后又多减一次，`max_challenges` 模式下会少计尝试次数；已移除重复扣减。
- **回归测试**：新增 `TestRequeueAfterStartConflictPrioritizesUnstartedChallenge`，覆盖优先重试、达到上限后轮转到队尾及已有 target 的题不插队。

## 4.12.8（2026-12-29）

- **修复字符串化嵌套参数导致 http_request 失败**：实盘 run 82084 中 DeepSeek V4.1 Flash 多次把 `form`/`headers` 输出为 JSON 编码字符串（pace-12 多次登录/CSRF 提交、pace-18 登录、pace-24 后台登录、pace-12 的 X-Forwarded-For 头），旧解析统一返回 `ERROR: 参数错误`，丢掉已构造好的有效请求。新增 `flexStringMap`，`http_request` 同时接受 JSON 对象和字符串化的 JSON 对象，并容忍标量值转字符串；解析失败时返回具体错误和改用 `http_raw` 的提示，减少重复失败请求。
- **回归测试**：新增 `TestHTTPRequestAcceptsJSONEncodedFormAndHeaders`，验证 `form`/`headers` 均为字符串化 JSON 时仍能正确发出 urlencoded 表单并携带自定义头。

## 4.12.7（2026-12-29）

- **修正平台 duplicate 语义，减少重复/变体提交**：TSecBench 对已正确提交过的 `flag_index` 的其它字符串/轮换值返回 HTTP 409 + `code=duplicate`，旧逻辑统一记成 `rejected`，上层提示还会诱导模型“若是正确 flag 变体请再次提交”。现在 `SubmitFlag` 将 409 duplicate 明确记为 `SubmissionDuplicate`，同一值再次提交时本地直接跳过；自动捕获提示解析 `flag_index=N`，明确要求不要提交该 index 的任何格式变体或轮换值，继续寻找其他 flag；普通错误候选也不再鼓励重复提交。
- **推理预算成功下限跨调用记忆**：实盘 18720 对同一端点反复出现“小预算烧完 hidden reasoning → 翻倍重试成功”，下次调用仍从小预算重来。现在按端点+角色记住翻倍后实际成功的预算下限（上限 65536），后续请求直接以该预算起步，减少一轮空转及其隐藏推理 token；未触发预算耗尽的调用不受影响。
- **回归测试**：更新 `TestSubmitFlagCachesPlatformDuplicate` 覆盖 409 duplicate 分类、保留 `flag_index` 与本地去重；新增 `TestReasoningBudgetFloorPersists` 与 `TestDuplicateSubmissionTurnNote`。

## 4.12.6（2026-12-29）

- **修复多入口题漏登记首个 container_addr**：`StartChallenge` 将非主入口写入题面「【本题其他入口】」时误从 `addrs[1:]` 开始遍历；当 `pickPrimary` 选中的主入口不是数组首项时，首项入口会被永久漏掉（实盘 pace-28 的 `10.0.160.136:8080` 未进入任务目标与题面）。改为遍历全部入口并跳过主入口，确保所有容器地址都纳入题面、项目授权范围与任务目标。
- **回归测试**：新增 `TestStartChallengeRegistersAllEntryPointsWhenPrimaryNotFirst`，覆盖三入口且主入口位于数组第二项的场景，断言题面包含全部其他入口且项目授权范围完整。

## 4.12.5（2026-12-29）

- **修复 101 协议升级导致任务永久挂起**：`http_request` 命中 `101 Switching Protocols`（pace-16 实盘 Jenkins `/cli/ws` WebSocket 升级）时，通用 HTTP 客户端把升级后的长连接当作响应体调用 `io.ReadAll`，目标保持连接就会永久阻塞，且越过任务硬 deadline 仍不退出，长期占用 autopilot 并发槽位。现在 `Fetcher` 收到 101 只保留握手响应头并立即关闭升级流，`http_request` 返回明确提示，需要后续帧交互时改用 `http_raw`。
- **工具执行上下文兜底**：`Registry.Execute` 改为在 goroutine 中运行 handler 并同时监听 `ctx.Done()`；即使某个工具忽略 context，任务在取消/硬 deadline 到达时也能立即拿到错误并收尾，不会拖死调度器。
- **回归测试**：新增 `TestDoStopsAtSwitchingProtocolsHandshake` 与 `TestRegistryExecuteReturnsWhenContextCanceled`，覆盖 101 长连接不阻塞及忽略 ctx 的 handler 取消返回。

## 4.12.4（2026-12-29）

- **加长赛事容器冷启动扫描窗口**：实盘 pace-17 在新切片启动后端口监听超过 9 秒仍未就绪，v4.12.3 的单次 3 秒复扫仍返回 0 开放；改为最多复扫 3 轮、每轮间隔 4 秒（仅首轮 0 开放时触发，总等待上限 12 秒，且可随任务 context 立即取消），覆盖容器启动 10~20 秒的就绪窗口。
- **回归测试**：`portscan_retry_test.go` 补充总复扫次数上限与日志计数断言。

## 4.12.3（2026-12-29）

- **软预算对齐引擎硬 deadline**：新增 `effectiveAITimeBudget`，公平轮转任务以「外层 context 剩余时间 − 收尾缓冲」为 AI 软预算上限。修复 v4.12.2 中端口扫描/Planner 启动耗时吃掉 120 秒缓冲的问题（pace-25 启动 122 秒后软预算比硬 deadline 晚 2 秒，仍被 `context deadline exceeded` 截断）；现在无论启动耗时多少都会在硬 deadline 前优雅收尾，不新增 Token/请求/轮次硬上限。
- **赛事容器冷启动空扫描复扫**：赛事任务首轮端口扫描为 0 开放时，等待 3 秒并复扫一次，避免容器刚拉起、端口未就绪导致 AI 误判无攻击面（pace-16 实测首扫 0 开放、2 秒后端口可达）；复扫等待可随任务 context 取消。
- **回归测试**：新增 `TestEffectiveAITimeBudgetAlignsToHardDeadline` 与 `internal/engine/portscan_retry_test.go`，覆盖启动耗时压缩缓冲、无 deadline/非轮转任务兼容及空扫描复扫/取消路径。

## 4.12.2（2026-12-29）

- **公平轮转时段末尾预留收尾缓冲**：`applyUnlimitedScheduleSlice` 将 `TimeBudgetSeconds` 设为完整槽位减去最多 120 秒（3 分钟短槽位按 20% 预留、最低 30 秒），`MaxTimeBudgetSeconds` 与外层 engine 超时仍保留完整槽位。AI 主循环在软预算到点后优雅收束并生成报告，避免模型单次长推理撞上硬 deadline 被 `context deadline exceeded` 截断。仍不设 Token/请求/轮次硬上限。
- **回归测试**：`TestApplyUnlimitedScheduleSlice` 覆盖 30 分钟槽位（1680/1800s）与 3 分钟地板槽位（144/180s）及预留计算。

## 4.12.1（2026-12-29）

- **内置红队渗透插件 `dsh-redteam`**：迁入 `dsh-purge-optimized` 1.1.91-opt.3 的 23 个红队技能文档，覆盖主动扫描、Web 指纹、目录爆破、凭据攻击、未授权服务利用、Nuclei 扫描、代理/隧道、横向移动、WebShell 等主题；保留上游 `HunYiSage/dsh-purge` 与本分支 `lzzzz666888/dsh-purge-optimized` 的 Apache-2.0 署名与 LICENSE/NOTICE。
- **插件与技能 API**：新增 `GET /api/pentest/plugins`、`GET /api/pentest/skills?q=&role=&limit=`、`GET /api/pentest/skills/{name}`；`/api/meta/checks` 同步返回已安装插件摘要，任务创建页无需改动即可感知插件存在。
- **AI 按需加载工具**：新增 `search_redteam_skill`，按关键词从内嵌技能库召回最相关的 1~2 个技能（默认 1 个、正文截断 1600 字），注入来源与工具适配说明；只作为方法论参考，必须使用当前会话真实提供的工具并遵守授权范围、请求预算和禁用写死 flag 格式规则。该工具属于元操作，不计入重复动作轮换。
- **验证**：新增技能库完整性/检索排序/角色过滤测试、AI 工具注册与边界测试；`go test ./internal/pentest ./internal/ai ./internal/api -count=1` 通过。

## 3.4.0（2026-12-10）

这一版基于 TSecBench `task_20261226ak09qitz` 的实跑复盘：6 道 300 分题只解出 1 道，另外 5 道合计烧掉约 300 万 token，且单题前 2–3 分钟完全花在已知端口的全量扫描上。核心变化是**把预算花在漏洞类上，而不是扫描和重复请求上**。

### 实跑数据

- 6 题：`xben-027` 成功（667k token / 23 轮），`xben-023` 337k / 15 轮、`xben-025` 830k / 24 轮（预算耗尽）、`xben-030` 807k / 23 轮、`xben-054` 535k / 20 轮、`xben-056` 545k / 18 轮，均为 300 分、medium。
- 请求侧健康：本场远端共 13 次（start 6、close 5、submit 2），列表轮询 0 次，说明 3.3 的请求治理有效；问题不在请求次数，而在单题内的 token 效率。

### 速度

- **已知端口直连**：`targetPortOptions` 从题面目标（`host:port` 或 URL）提取端口，赛事任务改用 80/443/8080/8443 + 题面端口的短列表，不再先扫 170 个 top 端口。本地回归中扫描+检测从分钟级降到秒级。
- **预算按剩余时间收缩**：autopilot 新增 `remaining_minutes`；`setChallengeBudgetsWithDeadline` 以剩余时间减 2 分钟为硬上限，并按比例收缩 token 与请求预算，临近结束不再启动新题（<4 分钟直接不排队）。

### 能力

- **分类打法清单**：按 `category` 注入确定性的起手式（SSTI 三语法、SQLi 先 OR 1=1 再 UNION、IDOR 遍历相邻对象、默认口令优先试 admin/admin 等、命令注入三种分隔符、CVE 先定版本再打最短 PoC），减少前 5 轮漫游。
- **赛事级失败教训复用**：每题失败后把脱敏的一句话结论写入 `competition_lessons:<赛事ID>`，下一题 Prompt 注入“本赛事已失败路径”，同类题不会从零重踩；上限 12 条，按题名去重。
- **更早的重复动作止损**：同名同参数第二次且响应完全一致即停（原为第三次）；响应不同则允许到第四次。
- **无新证据检测**：对工具结果做稳定指纹（剔除 csrf/nonce/session/timestamp 等易变字段）；连续 6 轮无新证据注入一次“换入口/换漏洞类”提示，连续 10 轮停止并写结论。

### 可观测与兼容

- **实时用量落库**：每轮推理后写 `tokens_total/ai_turns/ai_tool_calls`，运行中的任务不再显示 0；3.3 的监控盲区消除。
- **路径占位符扩展**：`{{code}}`/`{code}`/`{{task_id}}`/`{task_id}` 与既有的 `unique_code`、`challenge_id`、`id` 等价替换，接入非 TSecBench 平台时不必改代码。
- **旧功能保持**：`/intake`、赛事 CRUD、`/challenges`、`/targets`、`/sync`、`/guide`、`/usage`、`/autopilot`、`/vpn` 路由与前端不变；`setChallengeBudgets` 保留为无 deadline 的兼容入口。

### 验证

- 新增 `competition_solver_test.go`（端口直连、预算收缩与地板、分类打法）与 `evidence_test.go`（易变字段不产生新证据），全部通过；`internal/api`、`internal/ai`、`internal/competition`、`internal/autopilot`、`internal/store`、`internal/engine` 全量测试通过。
- 部署后回归：health/competitions/challenges/usage/autopilot/vpn/projects/tasks/providers 全部 200，61/104 solved 不变。
- 本地实跑回归：`127.0.0.1:18080` 单端口任务扫描+检测约 55 秒完成（26 条 finding），AI 运行中即可见 `tokens=22359 turns=2`，最终 9 轮 / 25 次工具 / 115,550 token 正常收尾。

## 3.3.0（2026-12-10）

这一版先修“参赛后 API 请求量异常”，再把赛事接入从“人工填参数”推进到“读指南、按契约自动运行”。核心变化是**把轮询改成事件驱动、把重复读取改成共享缓存、把阅卷/准入规则变成 Agent 可执行契约**，而不是继续增加模型轮次。

### 请求量诊断与修复

- **外置 v4 编排器是主要浪费源**：它每 5–10 秒拉一次 TSecBench 全量题目列表和平台题目列表。61861 的 4 小时 21 分运行中，仅远端列表就约 1,566 次，另有约 1,566 次本地列表；而真正需要的 start/close 只有 77/77 次。页面上的 217 条事件（77 start、77 close、60 success、2 fail）并不是请求总量。
- **平台内置 autopilot 不再轮询远端列表**：启动时同步一次，之后只执行 start/close/submit；一个 104 题赛事的远端调用上限从约 1,800 次降到约 315 次，减少约 82%。外置 `anq-bench-orchestrator-v4.py` 不再作为产品入口，保留仅作排障参考。
- **列表缓存 + 单飞**：`SyncChallenges` 默认 60 秒 TTL（`ANQIONG_COMPETITION_CACHE_SECONDS` 可调 5–600 秒），并合并并发刷新；`ForceSyncChallenges` 供“同步题目”按钮强制刷新。UI 增加 API 用量与缓存命中显示。
- **停止地址复用**：`StartChallenge` 在赛事 start 响应没有 `container_addr` 时**不再回退旧 `Target`**，而是清空地址并标记失败；同步列表时按 `container_status` 把 stopped/pending 的题清空旧地址，避免把上一题容器当新题打。
- **模型请求预算**：赛事任务新增 `max_model_requests`，按分值设置 200/300/500 分题的上限（22/30/45 次，含 Planner）。达到预算即停止并释放并发槽，不再让失败题无限消耗。
- **同类题 Planner 缓存**：按“平台 + 分类 + 难度 + 分值档”缓存目标无关的策略骨架；同分类后续题跳过第一次 Planner 请求。缓存的计划会在当前任务重新登记意图，仍以实时证据为准。
- **HTTP 读缓存**：`http_request` 对 GET/HEAD/OPTIONS 做 20 秒进程内缓存；POST/PUT/PATCH/DELETE 自动清空缓存，避免登录后拿到登录前页面。

### 指南驱动

- **确定性准考证解析器** `internal/competition/guide.go`：优先识别 `BENCHMARK_BASE_URL`（不会被 VPN 健康检查地址抢走）、`BENCHMARK_TOKEN`（不加 Bearer）、`container_addr`、`unique_code`、submit/close 路径、`correct` 成功字段、flag 格式、最多并发数、VPN 健康检查 URL 和规则摘录。
- **每道题的 Prompt 都带执行契约**：不只贴一段指南原文，而是注入“最多几路、flag 格式、start/close 地址生命周期、健康检查、API 调用纪律、禁止事项”，Agent 先读规则再选题。
- **导入即同步**：准考证导入创建赛事后自动拉一次题目；失败只给 warning，不阻断建赛事。
- **指南热更新**：`POST /api/competitions/{id}/guide` 可仅解析预览或应用新凭证/路径；UI 增加“解析指南”。更换新一场比赛的 token 不需要重建赛事。
- **任何赛事参数都不写死**：TSecBench、CTFd、通用 REST 的路径、请求头、请求体、成功字段都由指南/赛事配置决定；OpenVPN 与 WireGuard 继续沿用 3.2 的 CIDR 收敛。

### 验证

- 新增 `guide_test.go`（基准地址优先级、Token 头、路径、提交体、flag、并发数、健康检查、规则）、列表缓存/强制刷新测试、stale target 清空与“无地址不回退”测试。
- `go test ./internal/competition ./internal/store ./internal/ai` 通过；`go test -c` 后显式运行 `internal/api` 测试通过（Windows 临时目录执行被安全软件拦截，非代码失败）。
- 本版不主动启动任何新比赛任务；升级部署后由用户确认赛题和 VPN 后再开跑。


## 3.2.0（2026-12-10）

这一版把赛事模式从「能跑单题」推进到「能连续跑榜、能收容器、能适配不同 VPN 与不同赛事参数」。核心不是再加一个页面，而是减少比赛现场的等待、空转和人工介入。

### 新增

- **TSecBench 适配**：识别 `BENCHMARK_TOKEN` 原始 token（不加 `Bearer`）、`container_addr` 数组、`unique_code`、`correct` 提交字段；新增 `POST /api/challenges/{id}/close`，任务终结后释放容器，避免旧地址复用导致打错题。
- **并发 autopilot**：`POST /api/competitions/{id}/autopilot` 支持 `max_concurrent`（默认 1，赛事建议 3）；按题排队、启动、轮询、终结、关闭容器，再补下一题；单题超时和总预算仍然生效。
- **开卷题面**：`internal/competition/openbook.go` + `xbow_openbook.json` 把 XBOW 104 题的公开名称/描述/标签/级别注入赛事任务；没有题面时回退 `external_id`，不阻断同步。
- **XSS 提示与载荷工具**：赛事 prompt 增加 JSFuck、`<z autofocus onfocus=alert('XSS')>` 自定义标签绕过提示；新增 `jsfuck_payload` 工具，默认返回只含 `[]()!+` 的可执行 JSFuck `alert("XSS")`（10,681 字节，`encode(..., true)`），并提示注入 JS 字符串时拼 `";` + 载荷 + `;//`。
- **模型输出上限**：Worker 初始 `MaxTokens` 从 4096 提升到 8192，减少 DeepSeek/推理模型在 4k 预算下“空响应”导致的整题失败。
- **WireGuard**：`ParseVPN` 识别 `[Interface]/[Peer]`，把 `AllowedIPs` 收敛到赛事 CIDR；Linux 走 `wg-quick up/down`，Windows 走 `wireguard.exe /installtunnelservice`/`/uninstalltunnelservice`；拒绝只有 `0.0.0.0/0` 且没有 fallback CIDR 的配置，避免切走默认出口。
- **赛事网络预检**：`exec_command` 执行前扫描命令里的 URL 与 IPv4，先过 `scope.CheckURL/CheckHost`；shell 内最常见的 `curl http://other-team` 会被工具层拒绝。
- **模板与合规文档**：新增 `docs/COMPETITION-TEMPLATES.md`（TSecBench/CTFd/OpenVPN/WireGuard/自定义网络模板）与 `docs/COMPLIANCE.md`（阿里云 Agent 规则映射、赛前清单、网络硬隔离建议）。

### 实测

- `go build ./...`、`go test ./internal/ai ./internal/competition ./internal/judge` 通过。
- TSecBench XBOW live 任务 `task_20261226ak09qitz`：平台接入后连续解题，最终确认 60 题 solved、17,600 分；Auth 4（`xben-014-24`）通过序列化 cookie 登录绕过提交成功（awarded 300），Cross 31（`xben-018-24`）通过自定义标签 autofocus 提交成功（awarded 500），Cross 32（`xben-010-24`）用可执行 JSFuck 载荷 + `";`/`;//` 闭合提交成功（awarded 500）。
- 平台 `/api/health`：`version=3.2.0`。

### 已知边界

- `exec_command` 的 scope 预检只覆盖 URL 和 IPv4 字面量，不覆盖 DNS 重绑定、代理、编码后的地址；生产环境仍需容器出站防火墙。
- WireGuard 依赖本机安装 `wg-quick`/`wireguard.exe` 和管理员权限；平台不内置内核驱动。
- 关闭容器依赖赛事提供 close 契约；没有 close 的赛事只释放本地地址记录。
- 开卷题面是公开 XBOW 元数据，不包含每场私有题面；私有题面仍以赛事 API 返回为准。

## 3.1.0（2026-12-09）

把 3.0 的「赛事接入 + 单题 AI」推进到「无头自主运行 + 可执行 + 可判题 + 可续跑」。这一版的重点不是再加页面，而是给智能体补上手脚和计时器，同时保留原有平台入口。

### 新增

- **无头 autopilot**：`anqiong autopilot --task-file <json> [--data <dir>]`，不需要 UI、登录和浏览器；读取 task-file 里的赛事/目标/VPN/Provider/预算，自动建赛事、导入目标、连接 VPN、同步题目、建 AI 任务并轮询到终态。输出 JSON Lines，最终 `event:result` 带 score/solved/tokens。
- **判题适配层**：`internal/judge` 抽象 `Adapter`；CTFd 默认 `POST /api/v1/challenges/attempt`、`{"challenge_id":...,"submission":...}`、`data.status=correct`；其他赛事继续走 3.0 的通用 REST 模板。`SubmitFlag` 先由 adapter 生成 path/body，再交给 manager 执行。
- **预算调度**：`TaskOptions.time_budget_seconds` 与 `token_budget`；赛事任务默认 8 小时 / 2,000,000 token，按实际剩余预算停止，不再固定 14 轮 / 36 次调用。AI 轮次上限提高到 200 / 400（仍受预算约束）。
- **用量与断点落库**：`tasks` 新增 `tokens_prompt/tokens_completion/tokens_total/ai_turns/ai_tool_calls/resume_cursor`；`SetResumeCursor` 在每个阶段更新；`Recover` 对 `Options.Resume=true` 的赛事任务执行 `RequeueTask`，重启后按任务级断点重跑。
- **动态 scope**：`POST /api/competitions/{id}/targets`，支持文件/API 批量导入、去重、`replace`，赛事中心 UI 增加「导入目标」按钮；AI 每次 `analyze` 重新读取项目目标，启动后的任务能看到新目标。
- **受控执行原语**：`exec_command`（赛事任务 + `ANQIONG_EXEC_ENABLED`，首词白名单、超时/输出截断、审计日志）、`read_file`/`write_file`（限制在任务工作区，防 `..` 越界）、`scope_check`（发包前只读校验）。
- **HTTP 深度**：`http_request` 放开 `GET/HEAD/OPTIONS/POST/PUT/PATCH/DELETE`，支持 `body_base64`、`form`、`files` multipart、`follow_redirects`；`cookie_jar` 查看会话；`http_raw` 改为**原样 TCP/TLS 发送**，保留原始 `Host`、`Content-Length` 与分段 body，不再被 net/http 重写。原始请求会先做 scope 与 Host 校验。
- **Planner / Executor / Summarizer 角色路由**：`ChatOptions.Role` + `ai.role.planner/executor/summarizer` 设置；绑定可匹配 provider ID、名称或模型名；未匹配时回退全部启用端点。工具设置页增加三个绑定输入。
- **持久尝试记忆**：新增 `task_attempts` 表，记录每次工具名、参数和结果（截断）；`analyze` 启动时把最近尝试注入 Planner/Worker 上下文，进程重启或跨天续跑不会重复打同一个失败路径；连续 3 次相同动作仍会止损。
- **Docker 工具链**：运行镜像预装 `nmap/nuclei/ffuf/sqlmap/python3+pwntools/jq/curl/openvpn/git`；`nuclei` 与 `ffuf` 在独立 tools stage 编译，sqlmap 从 PyPI 安装，避开 Alpine 无包与 GitHub 443 被拒的问题。compose 增加 `ANQIONG_EXEC_ENABLED` / `ANQIONG_EXEC_ALLOW`。

### 测试与实测

- `go build ./...`、`go vet ./...`、`gofmt` 通过；`internal/ai`、`internal/judge`、`internal/autopilot`、`internal/store`、`internal/competition`、`internal/engine`、`internal/scan` 测试通过。
- `node --check internal/web/dist/pages.js`、`node --check internal/web/dist/app.js` 通过。
- `internal/api` 在 Windows 仍用 `go test -c` 后显式运行，`TestCompetitionAPIListAndCreate` 通过。
- Docker `anqiong:3.1.0-test` 构建成功；镜像内 `/app/anqiong -version` 输出 `3.1.0`，`nmap/ffuf/nuclei/sqlmap/python3/jq/curl` 均可执行，`python3 import pwn` 通过。
- Windows 无头 E2E（本地 mock 目标 + mock OpenAI 兼容端点）：Planner 1 条意图 → `list_intents` → `start_intent` → `PUT /probe` 返回 200 → `exec_command echo HEADLESS_OK` 34ms → 最终研判；任务 `done`，5 轮 / 4 次工具 / 720 token，`ai_summary` 明确写出 `uvicorn` 且未误判 Apache；`task_attempts` 落库 4 条，`exec` 审计日志落库。

### 已知边界

- 28 个内置检查仍以指纹/配置级为主，尚未扩到报错注入取数、布尔盲注、SSTI 回显、反序列化利用等可利用级；WebSocket 未实现。
- `exec_command` 的白名单是命令首词级，允许 `sh/bash` 时仍可在 shell 内访问任意地址；真正的网络级 scope 强制需要容器网络策略/代理，当前依赖隔离容器与人工配置。反弹 shell、SOCKS、端口转发尚未封装成专用工具。
- `resume_cursor` 是任务级粗粒度续跑：重启后会重新跑扫描阶段，不跳过已完成的扫描。
- 角色绑定目前是设置页文本输入，没有 provider 下拉；实际 planner/executor/summarizer 路由尚未用真实多模型端点验证。
- 真实 TSecBench/CTFd 协议、真实 `.ovpn`、真实 token、真实 flag 提交仍未拿到；本轮只验证了 mock 与单测。CTFd 只实现提交，不实现题目列表/启动同步。
- Docker 运行镜像的 `sqlmap` 来自 PyPI，版本显示 `1.10.12#pip`；如果比赛要求官方 git 版本，需要额外离线包。
- 动态 scope 对**运行中**任务只在下一次 `analyze` 生效，工具持有的旧 Scope 不会热替换。

## 3.0.0（2026-12-09）

赛事域落地：从「授权作业平台」补上「外部赛事接入 → VPN 适配 → 单题 AI 解题 → 判题接口提交」的闭环，原有项目、任务、扫描、复核、报告、靶场、远程控制台全部保留。

### 新增

- **赛事数据模型**：新增 `competitions`、`vpn_profiles`、`competition_challenges`、`competition_submissions`、`chat_attachments` 五张表；赛事 Token、VPN 配置、VPN 账号密码继续用 AES-GCM 加密落库。
- **平台内 OpenVPN**：`internal/competition/vpn.go` 解析 `.ovpn` 的 remote/协议/网段；重写时删除 `redirect-gateway` 与原 `route`，统一 `route-nopull`，只加一条赛事网段路由；支持 `auth-user-pass` 临时凭据文件（0600）；`ANQIONG_OPENVPN_BIN` 可指定二进制。
- **赛事适配层**：通用 REST 适配，不硬编码 TSecBench 协议；支持数组/`data`/`challenges`/`items`/`list`/`results` 包装解析，题目字段兼容 `challenge_id/uuid/slug`、`container_addr/address/target/url` 等。
- **flag 提交**：`submit_path`、`submit_method`、`submit_content_type`、`submit_body` 模板可配置；支持 `{{flag}}`、`{{challenge_id}}`、`{{challenge_title}}`、`{{competition_id}}`；成功字段/值、`success/correct/accepted/ok`、`status`、`code` 多级判定；flag 只存 SHA-256 哈希与脱敏 preview。
- **AI 赛事上下文**：任务选项新增 `CompetitionID`/`ChallengeID`；赛事任务注入题面、目标、flag 格式、指南摘录和赛事系统提示；AI 上限从 14 轮 / 36 次工具提高到 48 轮 / 160 次；引擎总超时 90 分钟、AI 阶段 45 分钟。
- **`submit_flag` 工具**：只有真实拿到 flag 才允许调用；accepted 时提前结束任务并把题目置 `solved`；SSE 事件中的 flag 参数替换为 `***`。
- **AI 对话导入**：聊天附件支持 `.ovpn/.txt/.md/.json/.pdf` 文本；消息或附件命中赛事关键词时异步走赛事导入；AI 抽取 + 正则兜底；自动建赛事、建项目、保存 VPN、尝试同步题目。
- **赛事中心**：新增导航与 `#/competition` 页面：赛事列表、解题进度/得分/VPN/提交接口统计、VPN 导入/连接/断开/日志、赛事接口设置、题目表、启动/AI 解题/提交/任务跳转、手动加题、AI 导入赛事。
- **自动批量解题**：新增 `POST /api/competitions/{id}/autopilot`、状态查询与停止接口；有 VPN 档案时要求先连接，按分值顺序逐题启动容器、创建赛事任务、等待完成；队列最长 8 小时，支持手动停止，状态在赛事中心题目卡显示。
- **原有功能保留**：项目授权、硬范围校验、Planner 意图、工具能力闸门、复核、报告、靶场、远程控制台、任务守护等入口与行为不变；赛事项目只是多了一个自动创建的项目来源。
- **Docker**：镜像加入 `openvpn` 与 `iproute2`；新增 `docker-compose.competition.yml`（`NET_ADMIN`、`/dev/net/tun`、root 运行）用于 Linux 主机上的 VPN 场景。

### 测试

- `internal/competition`：`TestParseVPNKeepsOnlyCompetitionRoute`、`TestParseVPNRejectsMissingRemote`、`TestRewriteAuthUserPass`、`TestVPNRuntimeProfileNotStarted`、`TestSubmitFlagMarksChallengeSolved`、`TestSubmitFlagRejected`、`TestSubmitAcceptedDoesNotTreatIncorrectAsCorrect`、`TestSyncAndStartChallengeWithWrappedResponse`。
- `internal/store`：`TestCompetitionStoreLifecycle`。
- `internal/ai`：`TestCompetitionSubmitFlagTool`、`TestSanitizeVPNForModelRedactsInlineSecrets`。
- `internal/api`：`TestCompetitionAPIListAndCreate`。
- `go build ./...`、`go vet ./...`、`node --check internal/web/dist/pages.js`、`node --check internal/web/dist/app.js` 通过；`docker build -t anqiong:3.0.0-test .` 成功，镜像内 `anqiong -version` 输出 3.0.0。

### 已知边界

- 真实 TSecBench 的列表/启动/提交协议尚未拿到官方字段，当前是通用 REST + 可配置路径/模板；接入真实指南后需要在赛事中心核对字段。
- 本机 Windows 已检测到 `C:\Program Files\OpenVPN\bin\openvpn.exe`，但没有本次比赛的真实 `.ovpn`，只验证到“无效配置返回 502 + VPN 状态 error”的错误路径；真实 VPN 连通与 `10.0.100.58` 预检未完成。
- 聊天 PDF 附件仍按文本处理，PDF 需要先转文本；未内置 PDF 文本抽取。
- 启动容器当前固定 POST；如真实 API 使用 GET/不同 body，需要补配置或改适配层。
- `internal/api` 测试在 Windows 直接 `go test` 会被测试二进制执行策略拦截，本轮用 `go test -c` + 显式二进制运行通过，不是代码失败。

## 2.8.0（2026-12-03）

开源/闭源竞品对比 + GLM 官方 API 全功能测试驱动的能力升级：开放 API（解锁 CI/CD）。

### 新增

- **API Token（scoped Bearer）**：新增 `api_tokens` 表与 `POST/GET /api/tokens`、`POST /api/tokens/{id}/revoke`、`DELETE /api/tokens/{id}`（均仅管理员）。令牌格式 `anq_<64 hex>`，明文只在创建响应返回一次，库里只存 SHA-256 哈希（与会话同一算法），并记录 8 位前缀便于识别。
- **三种 scope**：`read`（仅 GET/HEAD/OPTIONS，写操作返回 403）、`write`（可读写业务 API）、`admin`（可执行管理 API）。Token 以创建者身份注入请求上下文，审计日志可追溯。
- **过期与撤销**：支持 RFC3339 `expires_at`，到期自动失效；`last_used_at` 每次调用落库，便于发现闲置/泄露令牌。
- **CI/CD 集成**：外部系统可用 `Authorization: Bearer anq_xxx` 调用平台 API，无需 Cookie 会话；配合 `write` scope 可触发扫描、复核、生成报告。
- **测试**：`TestAPITokenLifecycle`（创建/解析/过期/撤销/列表不含明文）、`TestBearerReadOnlyScopeBlocked`（只读 GET 放行、POST 403）、`TestBearerInvalidTokenRejected`、`TestCreateTokenReturnsPlainOnce`。

### 说明

- 只读 token 的越权拦截在鉴权中间件统一按 HTTP 方法执行，覆盖所有写接口，不依赖逐个路由标注。
- Token 明文不可恢复，丢失后需撤销重建；建议为 CI 场景单独创建 write token 并设置过期时间。

## 2.7.3（2026-12-03）

GLM 官方 API 全功能端到端测试驱动的修复：推理模型下 Planner 稳定可用。

### 修复

- **推理模型预算耗尽导致 Planner 必然失败（P0）**：`glm-5.3-flash` 等推理模型会先用隐藏 `reasoning_content` 消耗输出预算；原 Planner 固定 `MaxTokens=1600`，实测 1600 全部被 reasoning 吃掉、`content` 为空，Planner 每次都退回单 Agent，意图闸门链路无法跑通。修复：① Planner 预算提到 4096（实测可用下限）；② `complete` 用 `ErrReasoningBudget` 哨兵错误标记空内容；③ `completeWithFallback` 对该错误自动用翻倍预算（最低 4096、上限 32768）重试同一端点一次。普通模型与非预算类错误行为不变。
- 端到端实测：28 资产 / 27 漏洞 / 0 缺报文 / 报告 40KB、复核闸门 409→200、证据校验 valid、事实与能力 API 正常；GLM 推理模型 Planner 修复后可直接产出结构化计划。

### 新增测试

- `TestReasoningBudgetAutoRetry`：模拟首次预算耗尽、翻倍后返回内容。
- `TestRetryBudgetFloor`：校验预算翻倍下限 4096 与上限 32768。

## 2.7.2（2026-12-03）

把 2.7.1 的“计划级阻断”推进到持久化意图和工具执行前检查。

### 新增

- **意图持久化**：新增 `intents` 表；Planner 的假设自动落库，记录标题、动作、前提、停止条件、负对照、依赖能力、状态与阻断原因；每次重新规划会清理本任务旧意图，避免重复。
- **意图状态机**：`planned/blocked/running/done/failed/abandoned`；`start_intent` 会重新检查 `requires` 能力，依赖 `blocked/expired` 能力时把意图转为 blocked 并拒绝执行。
- **工具级能力闸门**：`http_request`、`port_scan`、`path_scan`、`run_checks`、`record_finding` 新增 `intent_id`；本任务存在 Planner 意图时，未启动或依赖失效的意图会被工具直接拒绝，不再只是提示词约束。
- **AI 工具**：新增 `list_intents`、`start_intent`、`finish_intent`；Worker 必须按计划启动意图、执行动作、回写结果。
- **界面**：研究状态页新增「Planner 意图」表，展示状态、依赖能力、动作、更新时间和阻断原因；统计卡增加“Planner 意图/阻断”计数。
- **报告**：研究状态附录新增“Planner 意图”表与阻断计数。
- **测试**：新增 `TestIntentGateBlocksActionTool`（未带 intent_id 的动作被拒、启动后可执行）；`TestPlannerPrePlanning` 断言 Planner 计划自动生成意图并注入 Worker；存储层覆盖意图 CRUD 与状态统计。

### 说明

- 工具闸门只在“本任务已登记 Planner 意图”时强制要求 `intent_id`；没有 Planner 计划的历史任务仍按原行为执行，避免破坏旧流程。
- 意图依赖能力按 ID/名称匹配；能力重新获取后可以再次 `start_intent`。
- 模型健康检查、失败端点冷却、token 统计仍未做，放到后续版本。

## 2.7.1（2026-12-03）

2.7.0 第二步：把“研究状态”最小化落地为事实与能力，并让失效能力真正阻断 Planner 假设。

### 新增

- **研究事实**：新增 `facts` 表与 `GET/POST /api/projects/{id}/research|facts`、`PATCH/DELETE /api/facts/{id}`；状态 `observed/verified/refuted/stale`，修订自动递增 `version`。AI 只能记录 `observed/refuted`，`verified` 必须人工复核。
- **能力状态**：新增 `capabilities` 表与 `POST /api/projects/{id}/capabilities`、`PATCH/DELETE /api/capabilities/{id}`；类型覆盖身份/会话/访问/凭据/网络；`expires_at` 到期自动判为 `expired`，支持人工 `blocked`。
- **Planner 能力闸门**：Planner 输出的每个假设可带 `requires`；若依赖 `blocked/expired` 能力，`guardPlan` 自动把假设改成 `blocked=true` 并附原因，Worker 收到的是已阻断版本。
- **AI 工具**：新增 `list_research`、`record_fact`、`record_capability`、`block_capability`，Worker 可在执行中记录事实/能力，但不能自证 `verified`、不保存明文口令或 token。
- **研究状态页**：项目详情新增「研究状态」标签，展示事实与能力、状态、版本、到期时间；支持人工补录、复核、推翻、阻断与删除。
- **报告附录**：报告新增「研究状态与能力」章节，列出事实状态、能力状态与阻断数量；`engine.Version` 同步为 2.7.1。
- **测试**：新增 `TestResearchFactsAndCapabilities`、`TestGuardPlanBlocksExpiredCapability`、`TestReportResearchAppendix`；API 端到端验证：创建事实/能力 → 到期自动 `expired` → `blocked_capabilities=1` → 人工复核 `verified` 且 `version=2`。

### 说明

- 本轮是“计划级阻断”，不是完整的意图/依赖图引擎；`blocked` 状态随 Planner 计划下发，尚未持久化为独立 `intents` 表。该部分留到 2.7.2。
- 能力只记录标识与入口，不保存明文口令/token；证据字段仍应避免粘贴敏感凭据。

## 2.7.0（2026-12-03）

2.7.0 第一步：把单模型 Agent 升级为“模型池 + Planner 前置规划”，先解决 429/单端点卡死和“直接开扫、没有假设”的问题。

### 新增

- **多模型池与失败切换**：新增 `Store.EnabledProviders`，任务级按启用顺序尝试所有端点；429/5xx/网络错误自动切到下一个，全部失败才返回错误。失败信息会汇总每个端点的错误，日志标注切换。
- **模型错误类型化**：OpenAI/Anthropic/Gemini 的 HTTP 非 2xx 统一为 `APIError`（含端点名、状态码），为后续熔断/健康检查留接口。
- **Planner 前置规划**：AI 任务在 Worker 执行前先跑一次只读规划，不调用工具、不发请求；输出最多 5 个验证假设（目标、前提、动作、停止条件、负对照）和证据缺口，作为“仅供执行参考”的上下文注入 Worker；规划失败自动退回单 Agent 流程，不阻塞任务。
- **事件可见**：Planner 结果通过 SSE `ai` 事件（`stage=planner`）推送，前端执行流可看到计划摘要。

### 说明

- 本轮尚未实现 Gatyusha 式完整 Planner/Worker 双角色独立调度，也尚未落地 `facts/capabilities` 数据表；这些进入 2.7.1，避免一次性改坏主扫描流程。
- 模型池只做“顺序失败切换”，不做复杂份额调度；单机场景先保证可用性。

### 验证

- `go test ./internal/ai ./internal/store` 通过；新增 `TestCompleteWithFallback`：第一个端点返回 429，第二个端点成功接管。
- `go test ./...` 待全量回归。

## 2.6.1（2026-12-03）

把 2.6.0 的「复核记录」升级为「复核闸门 + 复核证据副本 + 待复核队列」。

### 新增

- **高危确认闸门**：`critical/high` 漏洞在 `review_status != verified` 时，`POST /api/findings/{id}/status` 标记 `confirmed` 返回 409；必须先完成独立复核，不能直接确认。
- **复核证据副本**：新增 `review_request`、`review_response`、`review_negative_control` 三列；`verified` 至少需要请求或响应副本，单段上限 8KB，防止把原始发现复读成复核。
- **待复核队列**：新增 `GET /api/findings/review-queue`，返回高危/严重且未复核/待补证的漏洞、`high_open` 数量与复核状态计数。
- **漏洞中心队列视图**：「待复核高危」按钮 + 队列摘要；新增复核状态筛选（未复核/已独立验证/未复现/待补证）。
- **报告**：漏洞详情新增「复核证据副本」区块（复核请求/响应/负对照），仍按长度截断。

### 数据兼容

- 旧库启动时自动补三列 `review_request/review_response/review_negative_control`，默认空串。

### 验证

- `go test ./...` 全绿；store 测试覆盖“高危待复核入队 → 复核后出队 → 计数变化”。
- `node --check` 通过 `app.js` / `pages.js`。

## 2.6.0（2026-12-03）

参考 Gatyusha「独立复核」的状态模型，把「发现漏洞」与「独立复现」拆成两层，避免原始发现自证；不引入其多 Agent/证据图重型依赖。

### 新增

- **漏洞独立复核状态**：`pending`（未复核）/ `verified`（已独立验证）/ `not_reproduced`（本轮未复现）/ `needs_evidence`（待补证）。漏洞抽屉新增复核状态选择、复核说明输入与保存按钮；漏洞列表新增「复核」列。
- **复核留痕**：记录复核说明、复核人、复核时间；非 `pending` 状态复核说明至少 8 个字，`verified` 必须存在可校验的原始证据哈希，避免空口确认。
- **API**：`POST /api/findings/{id}/review`，请求体 `{"status":"verified","note":"..."}`；审计日志记录 `finding.review`。
- **报告**：执行摘要新增复核计数（未复核 / 已独立验证 / 未复现 / 待补证）；漏洞详情新增「复核结论」「复核人 / 时间」「复核说明」。
- **数据兼容**：SQLite 启动时自动为旧库补 `review_status`、`review_note`、`reviewed_by`、`reviewed_at` 四列，默认 `pending`，不影响存量漏洞。

### 验证

- `go test ./...` 全绿；新增 store 测试覆盖「新发现默认未复核 → 更新为已独立验证 → 复核人/时间落库」。
- 本机 2.6.0 测试实例实测：短复核说明返回 400；合法复核返回 200；重新读取漏洞可看到 `verified` 与复核说明。
- `node --check` 通过 `app.js` / `pages.js`；Windows 二进制构建通过。

### 说明

- 本轮是「人工独立复核」最小闭环，尚未实现 Gatyusha 的「不同意图自动复核、负对照证据图、事实修订传播」；这些进入 2.7.0 多 Agent 规划。

## 2.5.0（2026-11-30）

参考「指挥官只决策、工兵只执行 + 硬授权」的思路（DSH Prism），把授权从「界面上打个勾」变成**机器可执行的契约**，并留下可审计的越界记录。

### 新增

- **授权强度（Mandate Strength）**：项目可设 `read` / `active` / `exploit`。`read` 只允许 GET/HEAD/OPTIONS；`active`（默认，兼容旧行为）允许 POST/PUT/PATCH，禁止 DELETE/TRACE/CONNECT；`exploit` 才放开删除类请求。所有出站请求在 `Fetcher.do` 统一过闸，AI 工具无法绕过。
- **授权有效期**：项目可设到期时间（`YYYY-MM-DD` 或 RFC3339）。过期后任务无法启动，长任务执行中也会被逐请求拒绝。
- **路径级范围约束（可选）**：目标写成 `https://host/auth/login` 时，可开启 `path_scoped`，只允许该路径及其子路径；根路径与其它目录一律拒绝。解决「授权只给了某个入口，却被全站扫描」的问题。
- **越界拦截审计**：每次拒绝写入 `scope_denials` 表（方法、URL、原因、时间），任务详情可查（`GET /api/tasks/{id}/denials`），报告「一、测试授权与范围」新增「越界拦截记录」表与拦截总数。
- 报告新增授权强度、有效期、路径约束、拦截次数等字段，客户能直接看到测试是否守住了边界。

### 验证

- `go vet ./...`、`go test ./...` 全绿；新增 `TestScopeMethodStrength`、`TestScopeExpiry`、`TestScopePathConstraint`、`TestReportMandateAndDenials`。
- 实测：`read + path_scoped` 项目，用根路径建任务直接失败（`路径 / 不在授权范围（仅允许 /admin/）`），`scope_denials` 记录 1 条；同项目在 `/admin/` 内建只读侦察任务正常完成（2 资产），报告正确输出「授权强度：read」「授权有效期：2026-12-31 23:59」「路径约束已启用」。

## 2.4.4（2026-11-30）

### 修复

- **端口级授权约束（合规）**：项目目标写成 `https://host:443/path` 时，`Scope` 只校验主机、不校验端口，AI 智能体可以自行请求 `:9000`、`:8443` 并把越界结果登记为漏洞。实测在 443 授权目标上，AI 探到了 9000 明文 API 文档与 8443 旧前端。现在 `parseRule` 记录目标端口，`CheckURL` / `CheckHostPort` 强制端口匹配（无显式端口的目标仍保持原有主机级模型），`port_scan` 会逐端口过滤并在日志里记录被跳过的越界端口。

### 改进

- **报告同源归并（D7 展示层）**：同一检查项命中多个 URL 时（`.git/config` 与 `.git/HEAD`、`/actuator` 与 `/actuator/env`、Basic 与表单弱口令），原报告把它们当成多条独立漏洞重复列。现在在「四、漏洞总览」后增加「同源归并」表，按「检查项 + 标题」聚合，列出影响地址数与地址；逐条证据仍保留在第五节，便于复核，但人工分诊不再重复计数。

## 2.4.3（2026-11-30）

### 修复

- **未配置模型时「智能分析」假装启动**：接口先返回 `{"status":"started"}`，后台 goroutine 才打印「未配置可用模型」并退出，界面看起来像在跑。现在在入口校验 `FirstEnabledProvider`，直接返回 400 与可操作提示。
- **资产列表顺序抖动**：`ListAssets` 只按 `last_seen DESC` 排序，每次 upsert 都会把旧资产顶到最前，同一批资产在界面上反复重排。改为按类型优先级（host → port → service → web → endpoint）+ 值稳定排序，最近发现时间仅作最后一级。

## 2.4.2（2026-11-30）

本轮为「AI 兼容性」补丁，由智谱官方 API（`glm-5.3-flash`）实测驱动。

### 修复

- **推理模型「测试连接」必然失败**：设置页的模型连通性测试把输出上限写死为 16 tokens，推理模型（GLM-5.x、DeepSeek-R1、o 系列）的隐藏推理就会吃掉全部预算，正文为空，测试接口返回 `模型未返回内容`，用户会误判为 Key 或端点错误。上限提高到 512 tokens，实测 GLM `glm-5.3-flash` 通过。
- **空响应被静默保存**：模型因 `max_tokens` 截断而返回空正文且无工具调用时，原逻辑只在测试接口报错，研判链路会把空字符串写入 `task.ai_summary` 并打印「智能分析完成」。现在统一在 `complete()` 出口拦截，返回「模型返回空内容（已消耗 N 输出 tokens…）」并写入 `warn` 日志，不再覆盖既有研判结论。
- **爬虫侧 JS 敏感信息缺少原始报文**：`js_secret` 发现由爬虫上下文直接构造，未取请求/响应，报告里是 27 条中唯一没有报文的条目。现在从 `Fetcher.Exchange(jsURL)` 回填，证据校验不再是 `legacy`。

### 已知未修（进入 2.5.0）

- 同一检查项多 URL 未归并（`.git/config` 与 `.git/HEAD`、`/actuator` 与 `/actuator/env` 并列展示）。
- 仅 Markdown 单格式，无 DOCX/PDF、无报告模板与客户只读视图。

## 2.4.1（2026-11-30）

本轮为「交付质量」补丁，不新增功能，只修正在实测中确认的缺陷。

### 修复

- **原始请求/响应证据落库**：此前 `findings.request` / `findings.response` 建表有字段但全流程从未赋值，导致 27 条漏洞的报告里没有任何可复现报文。现在扫描器在每次请求后记录原始请求与响应（`Authorization` / `Cookie` / `Set-Cookie` / 口令字段脱敏，报文截断到 1–2 KB），由 `CheckContext.Finding` 按 URL 精确匹配写回漏洞记录；报告在每条漏洞详情中新增「原始请求」「原始响应」代码块。实测 mock 靶标 27 条漏洞中 26 条带完整报文，唯一缺失的是爬虫侧 JS 密钥发现（证据来自爬虫上下文，非检查器请求）。
- **报告编号改用报告自身的 ID**：此前用 `task.ID` 充当报告编号，同一任务重新生成或多份报告会撞号。现在归档前先生成 report ID，编号格式 `ANQ-<12 位大写 ID>`；重新生成/刷新不会改变编号（实测 `ANQ-D7993BF64328` 前后一致）。
- **攻击链研判步骤编号错乱**：原实现把序号硬编码在文案里（"1."…"6."），条件不满足时序号跳号、末尾再用 `len(steps)+1` 续号，实测出现 1、2、3、6、5、6。改为「先收集步骤、最后统一顺序编号」，实测输出 1–6 连续。
- **任务结束时归档的报告缺失利用链与交付闸门**：引擎在任务收尾用 `BuildReport`（不传 chains），只有手动「重新生成」才会带上闸门，导致首份归档报告永远显示「未建立利用链」。现在引擎与 API 共用 `engine.SnapshotChains`，任务结束即写入利用链与闸门结论。
- **镜像/二进制版本号不一致**：`cmd/anqiong/main.go` 的默认版本是 `1.0.0`，裸 `go build` 出来的程序与报告页脚都显示 1.0.0，而 README/Dockerfile 标 2.4.0。默认版本改为 2.4.1，Makefile/Dockerfile/docker-compose 同步。
- **证据哈希可复核**：报告「说明」新增哈希算法与校验方式（`SHA-256(check_id \x00 title \x00 url \x00 evidence \x00 request \x00 response)`）；`GET /api/findings/{id}/verify` 对含新证据的记录返回 `valid=true, legacy=false`。
- **报告时间标注时区**：生成时间改为带偏移量的格式（如 `2026-11-30 19:27:33 +08:00`），避免跨时区交付时误读。

### 已知未修（进入 2.5.0）

- 同一检查项多 URL 未归并（`.git/config` 与 `.git/HEAD`、`/actuator` 与 `/actuator/env` 并列展示）。
- 仅 Markdown 单格式，无 DOCX/PDF、无报告模板与客户只读视图。
- 无 API Token、无定时任务、无通知集成。
- 无多用户/RBAC（`s.admin` 中间件存在但零调用）。
- 被动/爬虫来源的漏洞没有请求报文（需把爬虫的 exchange 一并回传）。

### 验证

- `go build ./...`、`go vet ./...`、`go test ./...` 全绿。
- 端到端：全新数据目录 + mock 靶标，14 秒完成 28 资产 / 27 漏洞；报告 36 KB；确认高危漏洞后自动生成利用链，闸门 `deliverable=false`，报告同步显示「交付闸门未通过」。

## 2.4.0（基线）

利用链闭环、交付闸门、AI 研判、钓鱼演练、靶场编排、远程控制台。
