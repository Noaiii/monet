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
- 交互模式下的流式回答输出
- 交互模式下的单行状态动画

## 2. 设计原则

1. `cmd/monet` 只做装配，不承载复杂业务逻辑。
2. agent 编排、provider 适配、工具层、终端 UI、审批策略分别演进。
3. 所有写操作继续走统一工具层和审批边界。
4. 交互体验增强优先通过事件流扩展，而不是侵入式修改主流程。
5. 文本输出必须兼容中文与英文。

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
2. 解析工作区根目录、skills 目录、会话文件、日志文件。
3. 根据 `-prompt`、位置参数和 stdin 状态决定运行模式。
4. 选择语言、颜色模式和主题。
5. 创建 provider client、tool 集合、审批器、事件 sink。
6. 加载显式技能并恢复会话状态。

### 4.2 一轮任务执行

1. 用户输入请求。
2. Session 把用户消息加入消息历史。
3. Agent 拼装系统提示、历史消息和工具定义。
4. LLM client 发起请求并返回文本、工具调用和 usage。
5. Agent 把 usage 记入事件流。
6. 若模型返回工具调用：
   - 触发审批或用户选择
   - 执行工具
   - 把工具结果写回消息历史
   - 继续下一轮模型调用
7. 若模型返回最终回答：
   - 记录最终回答事件
   - 输出结果
   - 触发 turn summary 事件
8. 交互层根据事件流输出工具进度、错误、token 信息和汇总。

## 5. 模块设计

### 5.1 CLI 层

位置：`cmd/monet`

职责：

- 解析启动参数
- 构建运行模式
- 组装依赖
- 驱动交互循环

约束：

- 不承担 provider 协议适配
- 不承担工具业务逻辑
- 不承担复杂终端展示状态机

### 5.2 Agent Runtime

位置：`internal/agent`

职责：

- 保存 session 状态
- 组织系统提示和消息历史
- 驱动 LLM -> tool -> LLM 的循环
- 发出结构化事件
- 聚合每轮任务的 usage 和执行状态

关键对象：

- `Agent`：进程级可复用运行时
- `Session`：会话级状态，保存消息、system additions、approver
- `Event`：对日志和终端 UI 的统一事件模型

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
- 命令：`run_command`
- Git：`git_status`、`git_diff`、`git_add`、`git_commit`
- Skill 资源：`list_skill_resources`、`read_skill_resource`
- 用户交互：`ask_user_choice`

### 5.5 Policy 层

位置：`internal/policy`

职责：

- 对高风险工具进行审批
- 在交互模式下收集用户决定
- 在非交互模式下返回可解释错误
- 支持会话级记忆

当前审批对象：

- `apply_patch`
- `run_command`
- `git_add`
- `git_commit`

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
- 把更早历史汇总成 `conversation_summary`
- 可落盘到 session 文件并恢复

### 5.8 终端展示层

位置：`internal/console` 及相关 UI 组件

职责：

- 处理交互输入
- 收集结构化用户选择
- 为后续“任务执行中的用户插话与控制”预留入口
- 订阅 agent 事件流
- 展示等待、工具执行、流式回答、错误、统计
- 管理 ANSI 颜色和主题
- 维护一个轻量状态动画器，在同一行回显当前执行阶段

设计要点：

- 交互显示建立在事件流之上
- 交互选择由独立的 `ChoicePrompter` 负责，避免把终端输入逻辑塞进工具实现
- 长任务控制需要在输入通道和任务执行通道之间增加调度层，而不是简单依赖 sub-agent
- 非交互模式默认避免注入 ANSI 控制符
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

### 8.3 Skill 边界

- skill 只能通过系统提示和专用工具影响行为
- skill 不能直接获得额外权限

## 9. 后续演进方向

当前设计已为以下能力预留演进空间：

- 流式输出
- 更细粒度 token 统计与成本估算
- 风险等级化审批
- 更丰富的用户选择与确认流程
- 配置文件与主题包
