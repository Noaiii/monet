# Monet 系统设计

## 1. 概述

`monet` 是一个使用 Go 编写的本地编码代理 CLI。系统目标是在单机、单进程、标准库优先的前提下，提供以下能力：

- 默认交互式协作
- 单次执行与管道执行
- OpenAI-compatible 对话式模型调用
- 本地工具调用与补丁式编辑
- skill 注入与资源按需读取
- 会话恢复、历史压缩和任务日志
- 审批、用户选择、多语言输出
- 交互终端中的状态展示、颜色主题与 token 使用反馈
- 长任务执行中的用户插话、取消和控制
- 失败或取消后的继续执行与重试
- 复杂任务下的计划拆分与分步执行
- 交互模式下的流式回答输出
- 交互模式下的单行状态动画
- 运行中任务的恢复 checkpoint

## 2. 设计原则

1. `cmd/monet` 只做装配，不承载复杂业务逻辑。
2. agent 编排、provider 适配、工具层、终端 UI、审批策略分别演进。
3. 所有写操作继续走统一工具层和审批边界。
4. 交互体验增强优先通过事件流扩展，而不是侵入式修改主流程。
5. 文本输出必须兼容中文与英文。
6. 默认交互保持简单可信赖，复杂能力采用渐进暴露而不是堆叠命令。

## 3. 总体架构

```text
+-------------------+
| CLI               |
| cmd/monet         |
+---------+---------+
          |
          v
+-------------------+       +----------------------+
| Agent Runtime     | ----> | LLM Client           |
| internal/agent    |       | internal/llm/openai  |
+---------+---------+       +----------------------+
          |
          +-----------------------------+
          |                             |
          v                             v
+-------------------+       +----------------------+
| Tool Layer        |       | Event Sink Pipeline  |
| internal/tools    |       | agent + console/log  |
+---------+---------+       +----------------------+
          |
          +-----------+-----------+-----------+
          |           |           |           |
          v           v           v           v
+-------------+ +-------------+ +-------------+ +-------------+
| Policy      | | Skills      | | Session     | | UI Styling  |
| internal/   | | internal/   | | Persistence | | console/ui  |
| policy      | | skills      | | / tasklog   | | layer       |
+-------------+ +-------------+ +-------------+ +-------------+
```

## 4. 关键执行路径

### 4.1 启动阶段

1. CLI 解析 flags 和环境变量。
2. 解析工作区根目录，并按顺序合并默认值、配置文件基础层、激活 profile、环境变量和 flags。
3. 解析 skills 目录、会话文件、日志文件。
4. 根据 `-prompt`、位置参数和 stdin 状态决定运行模式。
5. 选择语言、颜色模式和主题。
6. 创建 provider client、tool 集合、审批器、事件 sink。
7. 加载显式技能并恢复会话状态。

### 4.2 一轮任务执行

1. 用户输入请求。
2. Session 把用户消息加入消息历史。
3. Agent 拼装系统提示、历史消息和工具定义。
4. LLM client 发起请求并返回文本、工具调用和 usage。
5. Agent 把 usage 记入事件流。
6. 若模型返回工具调用：
   - 触发审批、结构化选择或自由文本澄清
   - 执行工具
   - 把工具结果写回消息历史
   - 继续下一轮模型调用
7. 若启用计划模式：
   - 先生成计划并保存当前步骤状态
   - 逐步执行每个步骤
   - 允许在步骤边界更新计划或插入用户控制
8. 若模型返回最终回答：
   - 记录最终回答事件
   - 输出结果
   - 触发 turn summary 事件
9. 交互层根据事件流输出工具进度、错误、token 信息和汇总。

## 5. 模块设计

### 5.1 CLI 层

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
- 激活 profile
  激活顺序：`default_profile` < `MONET_PROFILE` < `-profile`
- 环境变量
- 命令行 flags

配置补充：

- profile 只激活一个，避免多个 provider 预设叠加导致含义漂移
- `api_key_env` 可由基础层或 profile 提供，用于指定默认读取哪个环境变量作为 API key
- `OPENAI_API_KEY` 与 `-api-key` 仍保留更高优先级，避免破坏已有使用习惯
- `-show-config` 会输出一份不含密钥明文的配置诊断 JSON，便于排查 profile、配置文件和启动参数问题

### 5.2 Agent Runtime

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
- 子任务生命周期通过 `delegate_started / delegate_completed / delegate_failed` 事件回流到根级事件流
- 子任务取消当前直接复用父上下文，父任务取消时子任务会一起停止

### 5.3 LLM Provider 适配层

位置：`internal/llm`、`internal/llm/openai`

职责：

- 定义 provider 无关的请求/响应结构
- 把内部消息和工具定义映射到 OpenAI-compatible 协议
- 解析最终文本、tool calls 和 usage

设计要点：

- 接口保持窄，只暴露 `Create`
- 通过可选流式接口扩展 `CreateStream`
- usage 作为可选字段，provider 缺失时不报错

### 5.4 Tool 层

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

### 5.5 Policy 层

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

### 5.6 Skill 层

位置：`internal/skills`

职责：

- 发现和加载本地 skill
- 提取描述信息
- 构建附加系统提示
- 管理 skill 资源边界

当前策略：

- `SKILL.md` 进入系统提示
- `references/`、`scripts/`、`assets/` 只通过专用工具按需读取

### 5.7 会话与上下文层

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

### 5.8 终端展示层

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
- 计划模式应复用现有交互输入，不额外引入复杂子界面
- TaskTracker 会在计划创建、步骤推进和失败时触发恢复 checkpoint，供交互层写入 session runtime state
- 非交互模式默认避免注入 ANSI 控制符
- 状态动画会追加紧凑的累计耗时，例如 `· 12s` 或 `· 2m05s`，让长等待更可信
- 主题只影响表现层，不影响日志和模型上下文

### 5.9 日志层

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

### 5.10 计划模式与任务控制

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

## 6. 关键数据结构

### 6.1 LLM Response

响应结构应包含：

- `content`
- `tool_calls`
- `usage`

其中 `usage` 至少包含：

- 输入 token
- 输出 token
- 总 token

### 6.2 Agent Event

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

## 7. 交互式状态展示设计

### 7.1 展示目标

让用户在不阅读完整模型输出的情况下，也能迅速知道：

- 当前是否在等待模型
- 当前正在执行哪个工具
- 是否需要用户批准或选择
- 本轮消耗了多少 token
- 结果是否成功完成

### 7.2 展示层次

1. Banner 与提示：低噪声、可识别
2. 运行状态：等待、工具调用、工具完成、错误
3. 最终回答：优先级最高
4. 统计信息：结果之后补充展示

### 7.3 颜色策略

- `prompt`：区分输入区域
- `status/info`：等待与普通状态
- `tool`：工具执行
- `success`：成功完成
- `warning`：审批、用户选择、需要注意的信息
- `error`：失败或拒绝
- `muted`：说明性文案

## 8. 安全边界

### 8.1 工作区边界

- 所有文件路径必须解析到工作区内
- 越界路径直接拒绝

### 8.2 审批边界

- 写文件、执行命令、Git 修改必须审批
- 非交互模式不等待用户输入
- 审批信息至少包含风险等级、原因和摘要

### 8.3 Skill 边界

- skill 只能通过系统提示和专用工具影响行为
- skill 不能直接获得额外权限

## 9. 后续演进方向

当前设计已为以下能力预留演进空间：

- 流式输出
- 更细粒度 token 统计与成本估算
- 风险等级化审批
- 更丰富的用户选择与确认流程
- 计划模式与步骤执行控制
- 配置文件与主题包
