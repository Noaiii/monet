# monet

[English](README.md) | [简体中文](README.zh-CN.md)

`monet` 是一个用 Go 编写的本地编码 Agent CLI，设计目标类似 Claude Code、Codex 这类终端编码助手。
它运行在你的工作区内，连接 OpenAI 兼容接口，帮助完成文件查看、补丁编辑、Git 相关修改，以及可选的 Shell 执行。

## 项目特点

- 终端环境下默认进入交互模式
- 支持 `-prompt` 和位置参数的一次性执行
- 支持管道输入，方便脚本集成
- 支持 OpenAI 兼容模型接口
- 采用补丁式文件编辑，并带本地安全校验
- 通过 `-allow-shell` 显式开启 Shell 能力
- 对高风险操作提供审批流程
- 支持会话恢复、任务日志和本地 skills
- 面向用户的输出支持中文和英文

## 快速开始

构建本地二进制：

```bash
./scripts/build.sh
```

一次性执行：

```bash
OPENAI_API_KEY=your-key \
./monet -base-url https://api.openai.com/v1 -model gpt-4.1-mini \
  -prompt "总结这个仓库并给出下一步建议。"
```

交互模式：

```bash
./monet -api-key "$OPENAI_API_KEY" -base-url https://example.com/v1 -model my-model
```

管道模式：

```bash
echo "总结这个仓库" | ./monet -api-key "$OPENAI_API_KEY" -base-url https://example.com/v1 -model my-model
```

## 运行方式

- 如果没有传 `-prompt`，也没有位置参数：
  - stdin 是终端：进入交互模式
  - stdin 是管道：把管道内容当成一次性 prompt
- 在交互模式下，Monet 会显示等待状态和工具执行状态，并支持 `/status`、`/pause`、`/cancel`、`/continue`、`/retry`
- `apply_patch`、`run_command`、`git_add`、`git_commit` 这类高风险操作默认要经过审批；开启 `-auto-approve` 后可自动通过

## 常用参数

- `-base-url`：OpenAI 兼容 API 地址
- `-model`：模型名
- `-api-key`：API Key
- `-root`：工作区根目录
- `-lang`：`zh` 或 `en`
- `-allow-shell`：向模型暴露 Shell 执行能力
- `-auto-approve`：自动批准高风险操作
- `-config`：显式配置文件路径
- `-session-file`：保存会话状态以便恢复
- `-resume`：恢复已保存会话
- `-log-file`：输出 JSONL 任务日志
- `-skill`：启用一个或多个本地 skill
- `-request-timeout-sec`：Provider 请求超时秒数

完整参数请执行：

```bash
./monet -h
```

## 配置

Monet 支持分层配置，优先级从低到高如下：

1. 内置默认值
2. `~/.config/monet/config.json`
3. `<root>/.monet.json`
4. 环境变量
5. 命令行参数

示例：

```json
{
  "model": "gpt-4.1-mini",
  "language": "zh",
  "theme": "ocean",
  "session_file": ".monet/session.json",
  "request_timeout_sec": 300,
  "allow_shell": true
}
```

## Skills

本地 skills 目录结构为 `skills/<name>/SKILL.md`。

示例：

```bash
./monet -skill backend-review -prompt "Review the changes in api/"
```

交互模式下支持：

- `/skill list`
- `/skill show`
- `/skill use <name>`
- `/skill clear`

## 会话与日志

- `-session-file <path>`：每轮成功执行后保存会话状态
- `-resume`：恢复已保存的会话和已启用 skills
- `-log-file <path>`：追加写入 JSONL 结构化任务日志

## 项目结构

```text
cmd/monet             CLI 入口
internal/agent        Agent 循环与编排
internal/console      交互式终端体验
internal/config       配置与环境变量解析
internal/llm/openai   OpenAI 兼容客户端
internal/policy       审批策略
internal/sessionstore 会话存取
internal/skills       本地 skill 加载
internal/tools        文件、补丁、Git、Shell 工具
```

## 当前状态

项目目前仍处于 MVP 阶段，重点是做一个简单、可信赖的本地编码工作流。

## License

MIT，见 `LICENSE`。
