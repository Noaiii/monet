# Monet 系统详细设计

## 1. 文档范围

本文档描述 `monet` 的模块级实现设计，重点回答以下问题：

1. 每个核心模块具体负责什么
2. 模块之间通过什么状态和事件协作
3. 交互、审批、恢复和安全边界如何落地

系统背景、总体架构和执行路径总览见 [system-design-overview.md](./system-design-overview.md)。

## 2. 模块详细设计

### 2.1 CLI 层

位置：`cmd/monet`

职责：

- 解析启动参数
- 解析配置优先级
- 解析命名 profile 与默认 provider 预设
- 构建运行模式
- 组装依赖
- 驱动交互循环

约束：

- 不承担 provider 协议适配
- 不承担工具业务逻辑
- 不承担复杂终端展示状态机

配置优先级：

- 默认值
- 全局配置文件 `~/.config/monet/config.json` 基础层
- 工作区配置文件 `<root>/.monet.json` 基础层
- 工作区本地私有配置 `<root>/.monet.local.json` 覆盖层
- 激活 profile
  激活顺序：`default_profile` < `MONET_PROFILE` < `-profile`
- 环境变量
- 命令行 flags

配置补充：

- profile 只激活一个，避免多个 provider 预设叠加导致含义漂移
- `api_key_env` 可由基础层或 profile 提供，用于指定默认读取哪个环境变量作为 API key
- `OPENAI_API_KEY` 与 `-api-key` 仍保留更高优先级，避免破坏已有使用习惯
- `-show-config` 会输出一份不含密钥明文的配置诊断 JSON，包含可用 profiles，便于排查 profile、配置文件和启动参数问题
- 工作区 `.monet.json` 被视为低信任来源，不能直接设置 `base_url`、`api_key_env`、`allow_shell`、`auto_approve` 等高风险字段
- `.monet.local.json` 作为本机私有覆盖层，可承载这类高风险偏好，降低把敏感行为写进仓库配置的概率

### 2.2 Agent Runtime

位置：`internal/agent`

职责：

- 保存 session 状态
- 组织系统提示和消息历史
- 驱动 LLM -> tool -> LLM 的循环
- 在需要时把低风险子任务委托给隔离的只读 sub-agent
- 发出结构化事件
- 聚合每轮任务的 usage 和执行状态

关键对象：

- `Agent`：进程级可复用运行时
- `Session`：会话级状态，保存消息、system additions、approver
- `Event`：对日志和终端 UI 的统一事件模型

当前委托策略：

- 通过虚拟工具 `delegate_read_only` 触发只读型子任务
- 子 Agent 默认隔离消息、计划、`task_brief` 和审批状态
- 当前只显式共享 `skills` 与 `session:*` 级 memoized additions
- 子 Agent 结果以摘要形式回到父任务，不直接暴露中间工具往返
- 子任务生命周期通过 `delegate_started / delegate_completed / delegate_failed / delegate_cancelled` 事件回流到根级事件流
- 子任务取消当前直接复用父上下文，父任务取消时子任务会一起停止

实现约束：

- 主循环必须显式区分模型等待、工具执行、整理回答和失败终止阶段，避免交互层状态失真
- 委托型子任务不能绕过主任务的审批边界，也不能直接写工作区
- usage、最近错误、恢复边界和当前阶段都需要写入 runtime state，供 `/status` 和恢复逻辑复用

### 2.3 LLM Provider 适配层

位置：`internal/llm`、`internal/llm/openai`

职责：

- 定义 provider 无关的请求/响应结构
- 把内部消息和工具定义映射到 OpenAI-compatible 协议
- 解析最终文本、tool calls 和 usage

设计要点：

- 接口保持窄，只暴露 `Create`
- 通过可选流式接口扩展 `CreateStream`
- usage 作为可选字段，provider 缺失时不报错

实现约束：

- 流式模式需要兼容 provider 不返回 `[DONE]` 的情况，优先以 `finish_reason` 结束
- 应为“流式首包迟迟不到”的场景提供超时回退，避免界面长期卡在等待状态
- provider 原始错误要被归一化为用户可理解的失败摘要，而不是直接暴露底层实现噪声

### 2.4 Tool 层

位置：`internal/tools`

职责：

- 提供稳定工具定义
- 校验 JSON 参数
- 限制访问边界
- 返回适合模型消费的纯文本结果

当前工具分组：

- 文件系统：`list_files`、`read_file`、`search_text`
- 编辑：`apply_patch`
- 命令：`run_command`（仅在显式开启 shell 能力时注册，支持 `zsh`/`bash`/`sh`）
- Git：`git_status`、`git_diff`、`git_prepare_pr`、`git_add`、`git_commit`
- Skill 资源：`list_skill_resources`、`read_skill_resource`
- 用户交互：`ask_user_choice`、`ask_user_input`
- 虚拟委托：`delegate_read_only`（由 agent runtime 内部处理，不直接落在 `internal/tools`）

当前工具元数据：

- 每个内置工具都有统一元数据，首版覆盖 `read_only`、`destructive`、`concurrency_safe`、`user_facing_name`
- 只读子任务工具集不再硬编码工具名，而是优先复用元数据中的 `read_only + concurrency_safe`

当前权限自检：

- 工具可在本地先返回 `allow / ask / deny / passthrough`
- `read_file`、`apply_patch`、`git_add` 已接入敏感路径/内容保护
- `.git/`、`.monet/` 等控制路径默认拒绝
- `.env`、证书、私钥等敏感路径会升级为“需要额外确认”
- 可疑凭据内容的补丁会升级为“需要额外确认”

实现约束：

- `apply_patch` 必须严格遵守统一补丁语法，并在解析失败时给出明确的修复建议
- `apply_patch` 在 hunk 匹配阶段仅对 whitespace-only 空行差异做窄范围本地兜底；匹配成功后保留原文件对应空白行内容，避免为了补丁容错引入额外空白抖动
- `run_command` 只在显式开启 shell 能力时暴露给模型，默认不注册
- 工具结果应优先返回对模型和用户都能直接消费的摘要，而不是原始大块输出

### 2.5 Policy 层

位置：`internal/policy`

职责：

- 对高风险工具进行审批
- 在交互模式下收集用户决定
- 在非交互模式下返回可解释错误
- 支持会话级记忆
- 对风险工具做分级和摘要展示，降低用户判断成本

当前审批对象：

- `apply_patch`
- `run_command`
- `git_add`
- `git_commit`

当前策略补充：

- 审批提示展示风险等级、原因和参数摘要
- `git_commit` 审批会额外注入当前分支上下文，并在主分支或 detached HEAD 下给出安全提示
- `git_commit` 审批会额外展示已暂存路径预览，并提醒未暂存/未跟踪改动不会进入本次提交
- 审批记忆按“同类风险动作”而不是简单按工具名复用
- 工具自检返回 `ask` 时，即使原工具默认不审批，也会进入外层统一审批链路
- 同一轮里已被拒绝的同类请求会被本地熔断，避免模型重复发起相同高风险动作

实现约束：

- 审批 UI 必须暂停状态动画，避免提示和输入被覆盖
- 审批失败、拒绝和取消需要区分展示，否则用户无法判断是否还能继续当前任务
- 高风险摘要应偏向“影响范围”和“后果说明”，而不是只罗列参数原文

### 2.6 Skill 层

位置：`internal/skills`

职责：

- 发现和加载本地 skill
- 提取描述信息
- 构建附加系统提示
- 管理 skill 资源边界

当前策略：

- `SKILL.md` 进入系统提示
- `references/`、`scripts/`、`assets/` 只通过专用工具按需读取

实现约束：

- skill 的主体说明要可控、可审查，不能隐式执行脚本
- 模型读取 skill 资源必须经过专用工具，保持审计链
- skill 是“附加上下文”，不应破坏主产品的基本交互心智

### 2.7 会话与上下文层

位置：`internal/contextmgr`、`internal/sessionstore`

职责：

- 管理消息历史
- 压缩旧消息
- 序列化/恢复会话状态

当前策略：

- 保留最近若干消息
- context waterline 同时参考消息条数和估算字符体积，而不是只看消息数
- 当 history 接近窗口上限时，先对陈旧消息做一轮轻量清理，避免过早进入整段 compact
- 轻量清理当前包含：大工具输出裁剪、过时工具往返折叠、重复失败摘要去重
- 在 compact 阶段把更早历史汇总成 `conversation_summary`
- 当 waterline 进入 `saturated` 时，会进一步缩短 retained window 并压缩摘要条目，显式抑制上下文继续膨胀
- compact 同时会提取保守版 `stable facts`，只保留少量高价值、长期有效的用户偏好和约束，避免它们随着旧消息被裁掉
- 额外维护结构化 `task_brief`，稳定记录目标、约束、进展、风险和下一步
- 额外维护 `last_context_report`，记录最近一次上下文整理的水位和影响，供 `/status` 与恢复场景复用
- 用户通过 `ask_user_input` / `ask_user_choice` 返回的关键约束会自动写入 `task_brief`
- `ask_user_choice` 返回的已确认方案会进入 `task_brief.decisions`，供长任务后续轮次稳定复用
- 用户通过 `/plan skip`、`/plan move` 做出的计划控制动作也会进入 `task_brief.decisions`
- 可落盘到 session 文件并恢复
- 交互层额外保存 recoverable prompt、排队输入和 recoverable plan，减少长任务异常退出后的损失

实现约束：

- `stable facts` 与 `task_brief` 必须分区管理，避免长期偏好和当前任务态相互污染
- 恢复态必须足够保守，宁可少恢复，也不要伪造已确认事实
- 历史压缩过程需要保留“为什么压缩、压缩影响了什么”的可见性

### 2.8 终端展示层

位置：`internal/console` 及相关 UI 组件

职责：

- 处理交互输入
- 收集结构化用户选择
- 协调主提示、审批、用户选择和长任务前台控制的共享输入
- 订阅 agent 事件流
- 展示等待、工具执行、流式回答、错误、统计
- 管理 ANSI 颜色和主题
- 维护一个轻量状态动画器，在同一行回显当前执行阶段

设计要点：

- 交互显示建立在事件流之上
- 用户选择与文本澄清由独立的 `UserPrompter` 负责，避免把终端输入逻辑塞进工具实现
- 文本澄清与结构化选择复用同一个用户提问器，保持共享输入、动画暂停和提示风格一致
- 所有 stdin 读取都通过共享输入协调器串行化，避免主循环、审批和用户选择并发抢输入
- 自由文本澄清使用单行输入协议，结果直接作为工具返回值写回当前轮消息历史
- 长任务控制通过“事件跟踪 + 输入轮询”实现，避免后台常驻读 stdin 导致审批卡住
- 等待模型响应期间捕获到的前台输入会统一回显，降低“输入是否生效”的歧义
- 流式解码以 `finish_reason` 作为主要完成信号，避免兼容 provider 不发送 `[DONE]` 时把会话卡在“正在整理回答”
- OpenAI-compatible client 会为“流式首包等待”设置保守阈值；若长时间没有收到首个 stream event，则取消流式请求并自动回退到普通请求
- 审批与用户选择开始前暂停状态动画，结束后按需恢复，避免提示和输入被覆盖
- 交互状态机会额外保存最近一次可恢复 prompt，用于 `/continue` 和 `/retry`
- `/pause` 会通过取消当前子任务来让任务停在可恢复边界，同时保留本地排队的补充输入
- `/status` 直接读取 session 已累计 usage，给出当前会话级 token 可见性
- `/status` 会额外读取当前工作区的 Git 快照，展示分支和 dirty summary
- `/status` 会读取 session 的 `task_brief`，展示当前任务目标和下一步
- `/status` 会展示最近约束与最近决策，帮助用户确认关键上下文没有丢
- `/status` 会展示最近进展，帮助用户在长任务中快速确认最近完成了什么
- 普通单轮任务完成后也会把最终回答摘要沉淀为最近进展，避免状态信息只偏向计划模式
- `/status` 会优先展示 `task_brief` 中最近的阻塞风险，帮助用户判断是继续、重试还是改约束
- `/status` 会展示 context waterline、估算上下文体积变化和最近一次整理影响，帮助用户理解为什么上下文被压缩或裁剪
- `stable facts` 进入 memoized prompt 区，而 `task_brief` 仍保持在 volatile 区，显式区分“长期偏好”与“当前任务态”
- `/status` 现可识别“只读子任务进行中”阶段，并展示当前子任务目标，避免长任务委托期间状态失真
- `/status` 会显示最近一次运行中错误的瞬时快照，减少用户在长任务里来回翻日志定位失败点
- 新一轮开始前会先清掉旧的 blocker 风险，避免状态页在重试时继续显示上一次失败原因
- `/status` 与失败提示都会显示恢复边界，明确 `/continue` 会从哪一步或哪条请求开始
- runtime state 会额外保存 recovery preference，用于在重启后仍明确推荐 `/continue` 或 `/retry`
- TaskTracker 会保留当前阶段投影，让 `/status` 明确显示是在等模型、跑工具还是整理回答
- 交互层会把本地排队中的补充输入和可恢复提示作为展示 hint 注入 `/status`，避免用户误判“输入是否记住”
- 失败摘要会结合工具类型和错误原因推断“是否未落地任何改动”，降低用户误判
- reporter 在工具失败后会先输出“当前任务仍在继续”的提示，再恢复等待动画，减少用户对执行状态的误判
- 委托失败会直接展示失败原因；委托取消不会再被误报为失败，避免和 `/pause`、`/cancel` 的最终结果相互打架
- 计划模式应复用现有交互输入，不额外引入复杂子界面
- TaskTracker 会在计划创建、步骤推进和失败时触发恢复 checkpoint，供交互层写入 session runtime state
- 非交互模式默认避免注入 ANSI 控制符
- 状态动画会追加紧凑的累计耗时，例如 `· 12s` 或 `· 2m05s`，让长等待更可信
- 主题只影响表现层，不影响日志和模型上下文

### 2.9 日志层

位置：`internal/tasklog`

职责：

- 以 JSONL 记录事件
- 为离线排查和行为审计提供数据

记录内容：

- 用户输入
- 模型回答
- 工具调用与结果
- 错误
- token usage
- 轮次摘要

实现约束：

- 日志事件要尽量复用运行时事件模型，避免双份语义
- 日志写入失败不应拖垮主流程，但要向用户暴露降级事实
- 日志内容要避免泄露不必要的敏感信息

### 2.10 计划模式与任务控制

建议位置：`internal/agent` 内部子模块，后续可视复杂度再拆出 `internal/planner`

职责：

- 在复杂任务下生成简洁计划
- 保存计划步骤、状态和当前执行点
- 协调“先计划后执行”与“边执行边更新计划”
- 为执行中插话、暂停、取消、调整步骤提供统一入口

设计要点：

- 默认仍是单会话、单输入流，不引入额外交互面板
- 计划是执行控制结构，不是额外的聊天模式分叉
- 计划状态应可序列化，便于中断恢复
- 计划步骤与工具审批边界保持独立，不能绕过审批

当前首版实现：

- 通过额外一次无工具模型调用生成 numbered plan
- 计划保存在 session state 中，可随会话恢复
- 支持“先给计划”与“按计划继续执行”
- 按步骤执行时，每一步作为独立子轮次推进，并通过事件流展示步骤开始/完成
- 空闲时支持 `/plan show|run|clear|skip|move`
- 执行中支持 `/status`、`/pause`、`/cancel` 和补充输入排队到下一轮
- 计划渲染结果会进入事件流，供状态跟踪器和终端展示复用

## 3. 关键数据结构

### 3.1 LLM Response

响应结构应包含：

- `content`
- `tool_calls`
- `usage`

其中 `usage` 至少包含：

- 输入 token
- 输出 token
- 总 token

设计要求：

- provider 缺失 usage 时允许为空，但 runtime 要能够处理“未知 usage”状态
- tool call 需要能稳定映射回工具名、参数和调用顺序

### 3.2 Agent Event

事件结构应支持：

- 事件类型
- turn 编号
- 内容
- 工具名与参数
- 错误
- usage

典型事件：

- `user_turn`
- `assistant_stream_start`
- `assistant_stream_delta`
- `assistant_stream_end`
- `model_response`
- `tool_call`
- `tool_result`
- `assistant_response`
- `turn_complete`
- `turn_error`

设计要求：

- 事件模型要同时服务终端展示、任务日志和状态跟踪
- 对用户可见的重要状态变化必须有显式事件，避免控制台只能靠推断

### 3.3 Task Brief 与 Runtime State

除消息历史外，runtime 还需要维护一组结构化任务态：

- `task_brief`：目标、约束、进展、风险、下一步、已确认决策
- `runtime_state`：当前阶段、最近错误、恢复边界、恢复偏好、补充输入队列
- `last_context_report`：最近一次上下文整理的水位、裁剪动作和影响

设计要求：

- 这些结构应尽量可序列化，便于会话恢复
- 字段设计要偏保守，只记录后续轮次真正需要复用的信息

## 4. 交互式状态展示设计

### 4.1 展示目标

让用户在不阅读完整模型输出的情况下，也能迅速知道：

- 当前是否在等待模型
- 当前正在执行哪个工具
- 是否需要用户批准或选择
- 本轮消耗了多少 token
- 结果是否成功完成

### 4.2 展示层次

1. Banner 与提示：低噪声、可识别
2. 运行状态：等待、工具调用、工具完成、错误
3. 最终回答：优先级最高
4. 统计信息：结果之后补充展示

### 4.3 颜色策略

- `prompt`：区分输入区域
- `status/info`：等待与普通状态
- `tool`：工具执行
- `success`：成功完成
- `warning`：审批、用户选择、需要注意的信息
- `error`：失败或拒绝
- `muted`：说明性文案

### 4.4 交互可信赖原则

- 任何“还能继续输入”的场景，都必须有稳定提示和清晰回显
- 动画只能说明“系统仍在工作”，不能覆盖审批、错误和用户输入
- `/status` 应优先呈现对决策有帮助的事实，而不是内部实现噪声

## 5. 安全边界细则

### 5.1 工作区边界

- 所有文件路径必须解析到工作区内
- 越界路径直接拒绝

### 5.2 审批边界

- 写文件、执行命令、Git 修改必须审批
- 非交互模式不等待用户输入
- 审批信息至少包含风险等级、原因和摘要

### 5.3 Skill 边界

- skill 只能通过系统提示和专用工具影响行为
- skill 不能直接获得额外权限

### 5.4 恢复边界

- `/continue` 只能基于真实保留的最近边界恢复，不能伪造“已完成”的步骤
- `/retry` 只复用最近失败请求，不复用用户未确认的推断性状态
- 长任务失败后需要明确说明“推荐下一步”和“已完成部分”

## 6. 后续演进方向

当前设计已为以下能力预留演进空间：

- 流式输出
- 更细粒度 token 统计与成本估算
- 风险等级化审批
- 更丰富的用户选择与确认流程
- 计划模式与步骤执行控制
- 配置文件与主题包

后续演进约束：

- 新能力优先复用现有事件流、共享输入和审批边界
- 新交互必须证明自己能提升“简单、可信赖”的主路径，而不是只增加能力面
