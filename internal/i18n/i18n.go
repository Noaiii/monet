package i18n

import (
	"fmt"
	"strings"
)

type Messages struct {
	Language string
}

type catalog struct {
	assistantLanguageInstruction         string
	interactiveTitle                     string
	interactiveIntro                     string
	activeSkills                         func([]string) string
	sessionCleared                       string
	assistantLabel                       string
	helpLines                            []string
	noSkillsFound                        string
	noActiveSkills                       string
	skillActivated                       func(string) string
	skillsCleared                        string
	skillCommandUsageError               string
	skillUseUsage                        string
	unknownSkillSubcommand               func(string) string
	approveTool                          func(string) string
	approveOptions                       string
	approvalRisk                         func(string) string
	approvalSummary                      func(string) string
	approvalReason                       func(string) string
	approvalInputRetry                   string
	approvalRequiredNonInteractive       func(string, string) string
	approvalDenied                       func(string) string
	approvalCommand                      func(string) string
	approvalPatchPreview                 func(string) string
	approvalPaths                        func(string) string
	approvalCommitMessage                func(string) string
	approvalCommitIncludes               func(string) string
	approvalCommitExcludes               func(int, int) string
	approvalCommitNoStagedChanges        string
	approvalNoArguments                  string
	approvalWarningProtectedBranch       func(string) string
	approvalWarningDetachedHead          string
	approvalReasonReadOnlyCommand        string
	approvalReasonCommandMayChange       string
	approvalReasonDangerousCommand       func(string) string
	approvalReasonPatchEditsFiles        func(int) string
	approvalReasonPatchDeletesFiles      func(int) string
	approvalReasonPatchTouchesMany       func(int) string
	approvalReasonGitAddScoped           func(int) string
	approvalReasonGitAddBroad            func(int) string
	approvalReasonGitCommit              string
	approvalReasonMalformedRequest       string
	permissionReasonProtectedPath        string
	permissionReasonSensitivePath        string
	permissionReasonSensitiveContent     string
	permissionDenied                     func(string, string) string
	permissionRepeatedDenied             func(string) string
	planHeader                           string
	planStepRunning                      func(int, int, string) string
	planStepCompleted                    func(int, int, string) string
	waitingForResponse                   string
	runningTool                          func(string) string
	runningDelegate                      func(string) string
	delegateCompleted                    func(string) string
	delegateFailed                       func(string) string
	delegateCancelled                    func(string) string
	toolFailed                           func(string) string
	taskFailed                           string
	failureReason                        func(string) string
	failureReasonProviderRequestTimeout  func(string) string
	failureReasonProviderResponseTimeout func(string) string
	failureReasonProviderStreamTimeout   string
	failureSuggestion                    func(string) string
	failureProgress                      func(string) string
	failureNoWorkspaceChanges            string
	suggestionMalformedToolArguments     string
	suggestionRegeneratePatch            string
	suggestionNarrowTaskOrContinue       string
	suggestionRetryProvider              string
	suggestionInspectAndRetry            func(string) string
	suggestionRetryOrRefine              string
	choiceHeader                         string
	choicePrompt                         string
	choiceInputRetry                     string
	choiceSelected                       func(string) string
	choiceRequiredNonInteractive         string
	userInputHeader                      string
	userInputPrompt                      string
	userInputRetry                       string
	userInputReceived                    string
	userInputRequiredNonInteractive      string
	taskControlHint                      string
	taskBusyUseCommands                  string
	taskCancellationRequested            string
	taskCancelled                        string
	taskPauseRequested                   string
	taskPaused                           string
	taskInputQueued                      string
	taskContinuingQueuedInput            string
	taskQueuedInputDroppedAfterError     string
	taskQueuedInputPreserved             string
	taskToolFailureContinuing            string
	noRetryAvailable                     string
	noContinuableTask                    string
	recoveryBoundaryPrompt               func(string) string
	recoveryBoundaryPlan                 func(string) string
	recoveryHint                         string
	recoveryHintContinue                 string
	recoveryHintRetry                    string
	noActiveTask                         string
	statusHeader                         string
	statusUsageSummary                   func(int, int, int) string
	statusContextWaterline               func(string) string
	statusContextCompaction              func(int, int, int, int, int, int, int, int) string
	statusTaskObjective                  func(string) string
	statusTaskConstraint                 func(string) string
	statusTaskDecision                   func(string) string
	statusTaskProgress                   func(string) string
	statusTaskRisk                       func(string) string
	statusRuntimeError                   func(string) string
	statusTaskNextStep                   func(string) string
	statusPhaseWaitingModel              string
	statusPhasePlanning                  string
	statusPhaseRunning                   string
	statusPhaseAssistant                 string
	statusPhaseTool                      func(string) string
	statusPhaseDelegate                  string
	statusPhasePlanStep                  string
	statusQueuedInput                    func(string) string
	statusBranch                         func(string) string
	statusDetachedHead                   string
	statusWorkspaceClean                 string
	statusWorkspaceDirty                 func(int, int, int) string
	statusWorkspaceUnavailable           func(string) string
	statusCurrentTool                    func(string) string
	statusCurrentDelegate                func(string) string
	statusCurrentStep                    func(int, int, string) string
	noPendingPlan                        string
	planCleared                          string
	planSkipped                          func(string) string
	planMoved                            func(int, int) string
	planMoveUsage                        string
	planCommandUsageError                string
	planBusyCancelFirst                  string
	planRunPrompt                        string
	usageSummary                         func(int, int, int, int, int, int) string
}

var catalogs = map[string]catalog{
	"zh": {
		assistantLanguageInstruction: "Respond to the user in Simplified Chinese unless they explicitly ask for another language.",
		interactiveTitle:             "Monet 交互模式",
		interactiveIntro:             "输入问题后回车发送，/help 查看帮助，/clear 清空会话，/exit 退出。",
		activeSkills: func(names []string) string {
			return "当前已启用 skill: " + strings.Join(names, ", ")
		},
		sessionCleared: "会话已清空。",
		assistantLabel: "Monet",
		helpLines: []string{
			"/help  查看帮助",
			"/clear 清空当前会话历史",
			"/status 查看当前运行状态",
			"/continue 继续当前计划或恢复最近失败任务",
			"/retry  原样重试最近失败任务",
			"/pause 暂停当前运行中的任务",
			"/cancel 取消当前运行中的任务",
			"/plan show         查看当前计划",
			"/plan run          继续执行当前计划",
			"/plan clear        清空当前计划",
			"/plan skip         跳过下一步计划",
			"/plan move a b     调整计划步骤顺序",
			"/skill list         列出可用 skills",
			"/skill show         查看当前启用的 skills",
			"/skill use <name>   启用一个 skill",
			"/skill clear        清空当前启用的 skills",
			"/exit  退出交互模式",
		},
		noSkillsFound:          "没有发现可用的 skill。",
		noActiveSkills:         "当前没有启用任何 skill。",
		skillActivated:         func(name string) string { return "已启用 skill: " + name },
		skillsCleared:          "已清空当前启用的 skills。",
		skillCommandUsageError: "skill 命令需要一个子命令: list, show, use, clear",
		skillUseUsage:          "用法: /skill use <name>",
		unknownSkillSubcommand: func(sub string) string {
			return fmt.Sprintf("未知的 skill 子命令 %q", sub)
		},
		approveTool:    func(toolName string) string { return "是否批准执行 " + toolName + "？" },
		approveOptions: "[y]是 / [n]否 / [a]本会话始终允许: ",
		approvalRisk: func(level string) string {
			return "风险等级: " + riskLabel("zh", level)
		},
		approvalSummary: func(summary string) string {
			return "摘要:\n" + summary
		},
		approvalReason:     func(reason string) string { return "原因: " + reason },
		approvalInputRetry: "请输入 y、n 或 a。",
		approvalRequiredNonInteractive: func(toolName string, level string) string {
			return fmt.Sprintf("%s 需要审批（%s风险）；请在交互模式下运行或传入 -auto-approve", toolName, riskLabel("zh", level))
		},
		approvalDenied:  func(toolName string) string { return fmt.Sprintf("已拒绝 %s", toolName) },
		approvalCommand: func(command string) string { return "命令: " + command },
		approvalPatchPreview: func(preview string) string {
			return "补丁预览:\n" + preview
		},
		approvalPaths:          func(paths string) string { return "路径: " + paths },
		approvalCommitMessage:  func(message string) string { return "提交信息: " + message },
		approvalCommitIncludes: func(paths string) string { return "本次提交将包含已暂存路径: " + paths },
		approvalCommitExcludes: func(modified, untracked int) string {
			return fmt.Sprintf("工作区另有未暂存 %d / 未跟踪 %d，本次提交不会包含它们。", modified, untracked)
		},
		approvalCommitNoStagedChanges:  "当前没有已暂存改动，这次提交很可能失败。",
		approvalNoArguments:            "无参数。",
		approvalWarningProtectedBranch: func(branch string) string { return "警告: 当前提交将直接落在分支 " + branch + "。" },
		approvalWarningDetachedHead:    "警告: 当前处于 detached HEAD，建议先切到目标分支再提交。",
		approvalReasonReadOnlyCommand:  "该命令看起来只读，或仅用于检查/验证。",
		approvalReasonCommandMayChange: "该命令可能修改工作区内容，或产生额外副作用。",
		approvalReasonDangerousCommand: func(signal string) string { return "命令包含高风险模式: " + signal },
		approvalReasonPatchEditsFiles:  func(count int) string { return fmt.Sprintf("补丁会创建或修改 %d 个文件。", count) },
		approvalReasonPatchDeletesFiles: func(count int) string {
			return fmt.Sprintf("补丁包含删除文件操作，共涉及 %d 个文件。", count)
		},
		approvalReasonPatchTouchesMany: func(count int) string { return fmt.Sprintf("补丁涉及 %d 个文件，范围较大。", count) },
		approvalReasonGitAddScoped:     func(count int) string { return fmt.Sprintf("会把 %d 个指定路径加入暂存区。", count) },
		approvalReasonGitAddBroad: func(count int) string {
			return fmt.Sprintf("会把整个工作区或较大范围的 %d 个路径加入暂存区。", count)
		},
		approvalReasonGitCommit:          "会基于当前已暂存内容创建新的 Git 提交。",
		approvalReasonMalformedRequest:   "工具参数不完整或无法解析，需要用户额外确认。",
		permissionReasonProtectedPath:    "请求涉及受保护的工作区控制路径，默认不允许继续执行。",
		permissionReasonSensitivePath:    "请求涉及可能包含密钥或凭据的敏感路径，需要你额外确认。",
		permissionReasonSensitiveContent: "请求内容看起来包含密钥或凭据，需要你额外确认。",
		permissionDenied: func(toolName, reason string) string {
			return fmt.Sprintf("已阻止 %s: %s", toolName, reason)
		},
		permissionRepeatedDenied: func(toolName string) string {
			return fmt.Sprintf("本轮中类似的 %s 请求已被拒绝，已直接阻止重复执行。", toolName)
		},
		planHeader: "执行计划",
		planStepRunning: func(index, total int, title string) string {
			return fmt.Sprintf("计划步骤 %d/%d 进行中: %s", index, total, title)
		},
		planStepCompleted: func(index, total int, title string) string {
			return fmt.Sprintf("计划步骤 %d/%d 已完成: %s", index, total, title)
		},
		waitingForResponse: "正在等待模型响应...",
		runningTool:        func(name string) string { return "正在执行工具: " + name },
		runningDelegate:    func(task string) string { return "正在执行只读子任务: " + task },
		delegateCompleted:  func(summary string) string { return "只读子任务已完成: " + summary },
		delegateFailed:     func(task string) string { return "只读子任务失败: " + task },
		delegateCancelled:  func(task string) string { return "只读子任务已取消: " + task },
		toolFailed:         func(name string) string { return "工具执行失败: " + name },
		taskFailed:         "本轮执行失败",
		failureReason: func(reason string) string {
			if strings.TrimSpace(reason) == "" {
				return ""
			}
			return "原因: " + reason
		},
		failureReasonProviderRequestTimeout: func(timeout string) string {
			return "原因: 在 " + timeout + " 内未等到模型开始响应，请求已超时。"
		},
		failureReasonProviderResponseTimeout: func(timeout string) string {
			return "原因: 在 " + timeout + " 内未读完整个模型响应，请求已超时。"
		},
		failureReasonProviderStreamTimeout: "原因: 在请求超时时间内未读完整个流式响应，当前轮已超时。",
		failureSuggestion: func(suggestion string) string {
			if strings.TrimSpace(suggestion) == "" {
				return ""
			}
			return "建议: " + suggestion
		},
		failureProgress: func(progress string) string {
			if strings.TrimSpace(progress) == "" {
				return ""
			}
			return "已完成部分: " + progress
		},
		failureNoWorkspaceChanges:        "未对工作区应用任何修改。",
		suggestionMalformedToolArguments: "模型返回了格式不合法的工具参数；建议重试，或更换更稳定的模型/Provider。",
		suggestionRegeneratePatch:        "让模型重新生成严格符合 apply_patch 格式的补丁，再继续执行。",
		suggestionNarrowTaskOrContinue:   "缩小任务范围，或基于当前结果继续下一轮，而不是一次做太多事。",
		suggestionRetryProvider:          "这更像是 Provider 或网络问题；建议稍后重试，必要时切换接口地址或模型。",
		suggestionInspectAndRetry: func(toolName string) string {
			return fmt.Sprintf("先检查 %s 的输入和当前工作区状态，再决定是否重试。", toolName)
		},
		suggestionRetryOrRefine:          "请根据上面的原因调整输入后重试，必要时把任务拆小。",
		choiceHeader:                     "需要你的选择",
		choicePrompt:                     "请输入编号、ID 或标签: ",
		choiceInputRetry:                 "无效选择，请重新输入编号、ID 或标签。",
		choiceSelected:                   func(label string) string { return "已选择: " + label },
		choiceRequiredNonInteractive:     "当前操作需要用户选择；请在交互模式下运行",
		userInputHeader:                  "需要你的补充说明",
		userInputPrompt:                  "请输入补充说明: ",
		userInputRetry:                   "输入不能为空，请补充后重试。",
		userInputReceived:                "已收到你的补充说明。",
		userInputRequiredNonInteractive:  "当前操作需要用户补充说明；请在交互模式下运行",
		taskControlHint:                  "任务执行中，可输入 /status 查看进度，/pause 暂停，/cancel 取消，或直接输入补充约束排队到下一轮。",
		taskBusyUseCommands:              "当前任务仍在执行，请使用 /status、/pause、/cancel，或直接输入补充约束。",
		taskCancellationRequested:        "正在取消当前任务...",
		taskCancelled:                    "当前任务已取消。",
		taskPauseRequested:               "正在暂停当前任务...",
		taskPaused:                       "当前任务已暂停。",
		taskInputQueued:                  "已记录补充输入，本轮结束后继续处理。",
		taskContinuingQueuedInput:        "继续处理刚才记录的补充输入...",
		taskQueuedInputDroppedAfterError: "本轮失败，未自动继续刚才排队的补充输入；如需继续，请重新发送。",
		taskQueuedInputPreserved:         "已保留排队中的补充输入，继续时会在当前轮后处理。",
		taskToolFailureContinuing:        "工具执行失败，但当前任务仍在继续。",
		noRetryAvailable:                 "当前没有可重试的请求。",
		noContinuableTask:                "当前没有可继续的任务或计划。",
		recoveryBoundaryPrompt:           func(preview string) string { return "恢复边界: 最近请求 " + preview },
		recoveryBoundaryPlan:             func(step string) string { return "恢复边界: " + step },
		recoveryHint:                     "可输入 /continue 继续当前计划或恢复刚才失败/取消的请求；如需原样重试最近一次请求，可输入 /retry。",
		recoveryHintContinue:             "推荐下一步: /continue 从最近恢复边界继续；如需原样重试最近一次请求，可输入 /retry。",
		recoveryHintRetry:                "推荐下一步: /retry 原样重试最近一次请求；如需基于当前状态继续，也可输入 /continue。",
		noActiveTask:                     "当前没有运行中的任务。",
		statusHeader:                     "当前状态",
		statusUsageSummary: func(sessionIn, sessionOut, sessionTotal int) string {
			return fmt.Sprintf(
				"会话累计 Token: 输入 %d / 输出 %d / 总计 %d",
				sessionIn,
				sessionOut,
				sessionTotal,
			)
		},
		statusContextWaterline: func(stage string) string { return "上下文水位: " + contextWaterlineLabel("zh", stage) },
		statusContextCompaction: func(before, after, beforeRunes, afterRunes, trimmed, folded, deduped, summaryLines int) string {
			return fmt.Sprintf(
				"最近整理: 消息 %d -> %d，估算上下文 %d -> %d 字符，裁剪工具输出 %d，折叠工具往返 %d，去重失败 %d，摘要行 %d",
				before,
				after,
				beforeRunes,
				afterRunes,
				trimmed,
				folded,
				deduped,
				summaryLines,
			)
		},
		statusTaskObjective:     func(objective string) string { return "当前任务目标: " + objective },
		statusTaskConstraint:    func(constraint string) string { return "最近约束: " + constraint },
		statusTaskDecision:      func(decision string) string { return "最近决策: " + decision },
		statusTaskProgress:      func(progress string) string { return "最近进展: " + progress },
		statusTaskRisk:          func(risk string) string { return "当前阻塞: " + risk },
		statusRuntimeError:      func(reason string) string { return "当前运行错误: " + reason },
		statusTaskNextStep:      func(next string) string { return "下一步: " + next },
		statusPhaseWaitingModel: "当前阶段: 正在等待模型响应",
		statusPhasePlanning:     "当前阶段: 正在生成或调整计划",
		statusPhaseRunning:      "当前阶段: 任务进行中",
		statusPhaseAssistant:    "当前阶段: 正在整理回答",
		statusPhaseTool:         func(name string) string { return "当前阶段: 正在执行工具 " + name },
		statusPhaseDelegate:     "当前阶段: 正在执行只读子任务",
		statusPhasePlanStep:     "当前阶段: 正在执行计划步骤",
		statusQueuedInput:       func(preview string) string { return "排队中的补充输入: " + preview },
		statusBranch:            func(branch string) string { return "当前分支: " + branch },
		statusDetachedHead:      "当前处于 detached HEAD。",
		statusWorkspaceClean:    "工作区状态: 干净",
		statusWorkspaceDirty: func(staged, modified, untracked int) string {
			return fmt.Sprintf("工作区状态: 已暂存 %d / 已修改 %d / 未跟踪 %d", staged, modified, untracked)
		},
		statusWorkspaceUnavailable: func(reason string) string { return "工作区状态不可用: " + reason },
		statusCurrentTool:          func(name string) string { return "当前工具: " + name },
		statusCurrentDelegate:      func(task string) string { return "当前子任务: " + task },
		statusCurrentStep: func(index, total int, title string) string {
			return fmt.Sprintf("当前步骤: %d/%d %s", index, total, title)
		},
		noPendingPlan:         "当前没有待执行计划。",
		planCleared:           "已清空当前计划。",
		planSkipped:           func(title string) string { return "已跳过下一步: " + title },
		planMoved:             func(from, to int) string { return fmt.Sprintf("已将步骤 %d 移动到位置 %d。", from, to) },
		planMoveUsage:         "用法: /plan move <from> <to>",
		planCommandUsageError: "/plan 命令需要一个子命令: show, run, clear, skip, move",
		planBusyCancelFirst:   "当前任务执行中；如需调整计划，请先 /cancel 或等待本轮结束。",
		planRunPrompt:         "按计划执行",
		usageSummary: func(turnIn, turnOut, turnTotal, sessionIn, sessionOut, sessionTotal int) string {
			return fmt.Sprintf(
				"Token 用量: 本轮 输入 %d / 输出 %d / 总计 %d; 会话累计 输入 %d / 输出 %d / 总计 %d",
				turnIn,
				turnOut,
				turnTotal,
				sessionIn,
				sessionOut,
				sessionTotal,
			)
		},
	},
	"en": {
		assistantLanguageInstruction: "Respond to the user in English unless they explicitly ask for another language.",
		interactiveTitle:             "Monet Interactive Mode",
		interactiveIntro:             "Type a request and press enter. Use /help for help, /clear to reset, and /exit to quit.",
		activeSkills: func(names []string) string {
			return "Active skills: " + strings.Join(names, ", ")
		},
		sessionCleared: "Session cleared.",
		assistantLabel: "Monet",
		helpLines: []string{
			"/help  Show help",
			"/clear Clear current session history",
			"/status Show current running status",
			"/continue Continue the current plan or the most recent failed task",
			"/retry  Retry the most recent failed task as-is",
			"/pause Pause the current running task",
			"/cancel Cancel the current running task",
			"/plan show         Show the current plan",
			"/plan run          Continue the current plan",
			"/plan clear        Clear the current plan",
			"/plan skip         Skip the next plan step",
			"/plan move a b     Reorder plan steps",
			"/skill list         List available skills",
			"/skill show         Show active skills",
			"/skill use <name>   Activate a skill",
			"/skill clear        Clear active skills",
			"/exit  Exit interactive mode",
		},
		noSkillsFound:          "No skills were found.",
		noActiveSkills:         "No skills are currently active.",
		skillActivated:         func(name string) string { return "Activated skill: " + name },
		skillsCleared:          "Cleared active skills.",
		skillCommandUsageError: "skill command requires a subcommand: list, show, use, clear",
		skillUseUsage:          "usage: /skill use <name>",
		unknownSkillSubcommand: func(sub string) string { return fmt.Sprintf("unknown skill subcommand %q", sub) },
		approveTool:            func(toolName string) string { return "Approve " + toolName + "?" },
		approveOptions:         "[y]es / [n]o / [a]lways for this session: ",
		approvalRisk: func(level string) string {
			return "Risk: " + riskLabel("en", level)
		},
		approvalSummary: func(summary string) string {
			return "Summary:\n" + summary
		},
		approvalReason:     func(reason string) string { return "Reason: " + reason },
		approvalInputRetry: "Please answer with y, n, or a.",
		approvalRequiredNonInteractive: func(toolName string, level string) string {
			return fmt.Sprintf("approval required for %s (%s risk); rerun in interactive mode or pass -auto-approve", toolName, riskLabel("en", level))
		},
		approvalDenied:  func(toolName string) string { return fmt.Sprintf("approval denied for %s", toolName) },
		approvalCommand: func(command string) string { return "Command: " + command },
		approvalPatchPreview: func(preview string) string {
			return "Patch preview:\n" + preview
		},
		approvalPaths:          func(paths string) string { return "Paths: " + paths },
		approvalCommitMessage:  func(message string) string { return "Commit message: " + message },
		approvalCommitIncludes: func(paths string) string { return "This commit will include staged paths: " + paths },
		approvalCommitExcludes: func(modified, untracked int) string {
			return fmt.Sprintf("There are also %d unstaged and %d untracked changes that will not be included in this commit.", modified, untracked)
		},
		approvalCommitNoStagedChanges:  "There are no staged changes right now, so this commit will likely fail.",
		approvalNoArguments:            "No arguments.",
		approvalWarningProtectedBranch: func(branch string) string { return "Warning: this commit will land directly on branch " + branch + "." },
		approvalWarningDetachedHead:    "Warning: you are on a detached HEAD; switch to the target branch before committing if needed.",
		approvalReasonReadOnlyCommand:  "This command looks read-only or validation-only.",
		approvalReasonCommandMayChange: "This command may change the workspace or trigger side effects.",
		approvalReasonDangerousCommand: func(signal string) string { return "The command includes a high-risk pattern: " + signal },
		approvalReasonPatchEditsFiles:  func(count int) string { return fmt.Sprintf("The patch will create or modify %d files.", count) },
		approvalReasonPatchDeletesFiles: func(count int) string {
			return fmt.Sprintf("The patch deletes files and touches %d files in total.", count)
		},
		approvalReasonPatchTouchesMany: func(count int) string {
			return fmt.Sprintf("The patch touches %d files, which is a broad change.", count)
		},
		approvalReasonGitAddScoped: func(count int) string { return fmt.Sprintf("This will stage %d specific paths.", count) },
		approvalReasonGitAddBroad: func(count int) string {
			return fmt.Sprintf("This will stage the whole workspace or a broad set of %d paths.", count)
		},
		approvalReasonGitCommit:          "This will create a new Git commit from the staged changes.",
		approvalReasonMalformedRequest:   "The tool arguments are incomplete or could not be parsed, so manual confirmation is required.",
		permissionReasonProtectedPath:    "The request targets protected workspace control paths, so it is blocked by default.",
		permissionReasonSensitivePath:    "The request targets paths that may contain secrets or credentials, so it needs extra confirmation.",
		permissionReasonSensitiveContent: "The request content looks like it may contain secrets or credentials, so it needs extra confirmation.",
		permissionDenied: func(toolName, reason string) string {
			return fmt.Sprintf("blocked %s: %s", toolName, reason)
		},
		permissionRepeatedDenied: func(toolName string) string {
			return fmt.Sprintf("A similar %s request was already denied in this turn, so the repeated attempt was blocked.", toolName)
		},
		planHeader: "Execution plan",
		planStepRunning: func(index, total int, title string) string {
			return fmt.Sprintf("Plan step %d/%d in progress: %s", index, total, title)
		},
		planStepCompleted: func(index, total int, title string) string {
			return fmt.Sprintf("Plan step %d/%d completed: %s", index, total, title)
		},
		waitingForResponse: "Waiting for the model response...",
		runningTool:        func(name string) string { return "Running tool: " + name },
		runningDelegate:    func(task string) string { return "Running read-only subtask: " + task },
		delegateCompleted:  func(summary string) string { return "Read-only subtask completed: " + summary },
		delegateFailed:     func(task string) string { return "Read-only subtask failed: " + task },
		delegateCancelled:  func(task string) string { return "Read-only subtask cancelled: " + task },
		toolFailed:         func(name string) string { return "Tool failed: " + name },
		taskFailed:         "The current turn failed",
		failureReason: func(reason string) string {
			if strings.TrimSpace(reason) == "" {
				return ""
			}
			return "Reason: " + reason
		},
		failureReasonProviderRequestTimeout: func(timeout string) string {
			return "Reason: the provider did not start responding within " + timeout + ", so the request timed out."
		},
		failureReasonProviderResponseTimeout: func(timeout string) string {
			return "Reason: the provider response was not fully read within " + timeout + ", so the request timed out."
		},
		failureReasonProviderStreamTimeout: "Reason: the streaming response was not fully read before the request timeout expired.",
		failureSuggestion: func(suggestion string) string {
			if strings.TrimSpace(suggestion) == "" {
				return ""
			}
			return "Suggestion: " + suggestion
		},
		failureProgress: func(progress string) string {
			if strings.TrimSpace(progress) == "" {
				return ""
			}
			return "Completed before failure: " + progress
		},
		failureNoWorkspaceChanges:        "No workspace changes were applied.",
		suggestionMalformedToolArguments: "The model returned malformed tool arguments. Retry the task or switch to a more reliable model/provider.",
		suggestionRegeneratePatch:        "Ask the model to regenerate a patch that strictly follows the apply_patch format, then continue.",
		suggestionNarrowTaskOrContinue:   "Narrow the task scope or continue from the current result instead of doing too much in one turn.",
		suggestionRetryProvider:          "This looks like a provider or network issue. Retry later, or switch the endpoint or model if needed.",
		suggestionInspectAndRetry: func(toolName string) string {
			return fmt.Sprintf("Inspect the %s input and current workspace state before retrying.", toolName)
		},
		suggestionRetryOrRefine:          "Adjust the input based on the reason above and retry. If needed, split the task into smaller steps.",
		choiceHeader:                     "Your choice is required",
		choicePrompt:                     "Enter the number, ID, or label: ",
		choiceInputRetry:                 "Invalid choice. Enter the number, ID, or label again.",
		choiceSelected:                   func(label string) string { return "Selected: " + label },
		choiceRequiredNonInteractive:     "this action requires a user choice; rerun in interactive mode",
		userInputHeader:                  "Need your input",
		userInputPrompt:                  "Enter your answer: ",
		userInputRetry:                   "Please enter a non-empty answer.",
		userInputReceived:                "Received your input.",
		userInputRequiredNonInteractive:  "this action requires user input; rerun in interactive mode",
		taskControlHint:                  "Task is running. Enter /status for progress, /pause to stop for now, /cancel to stop it, or type follow-up constraints for the next turn.",
		taskBusyUseCommands:              "A task is still running. Use /status, /pause, /cancel, or type follow-up constraints.",
		taskCancellationRequested:        "Cancelling the current task...",
		taskCancelled:                    "The current task was cancelled.",
		taskPauseRequested:               "Pausing the current task...",
		taskPaused:                       "The current task was paused.",
		taskInputQueued:                  "Queued your follow-up input for the next turn.",
		taskContinuingQueuedInput:        "Continuing with the queued follow-up input...",
		taskQueuedInputDroppedAfterError: "The turn failed, so the queued follow-up input was not run automatically. Send it again if you still want to continue.",
		taskQueuedInputPreserved:         "Kept the queued follow-up input; it will run after you continue the current turn.",
		taskToolFailureContinuing:        "The tool failed, but the current task is still continuing.",
		noRetryAvailable:                 "There is no recent failed task to retry.",
		noContinuableTask:                "There is no task or plan to continue.",
		recoveryBoundaryPrompt:           func(preview string) string { return "Recovery boundary: latest request " + preview },
		recoveryBoundaryPlan:             func(step string) string { return "Recovery boundary: " + step },
		recoveryHint:                     "Use /continue to resume the current plan or recover the last failed/cancelled request. Use /retry to rerun the most recent failed request as-is.",
		recoveryHintContinue:             "Recommended next step: /continue from the latest recovery boundary. Use /retry if you want to rerun the last request as-is.",
		recoveryHintRetry:                "Recommended next step: /retry to rerun the most recent request as-is. Use /continue if you want to continue from the current state instead.",
		noActiveTask:                     "No task is currently running.",
		statusHeader:                     "Current status",
		statusUsageSummary: func(sessionIn, sessionOut, sessionTotal int) string {
			return fmt.Sprintf(
				"Session token usage: in %d / out %d / total %d",
				sessionIn,
				sessionOut,
				sessionTotal,
			)
		},
		statusContextWaterline: func(stage string) string { return "Context waterline: " + contextWaterlineLabel("en", stage) },
		statusContextCompaction: func(before, after, beforeRunes, afterRunes, trimmed, folded, deduped, summaryLines int) string {
			return fmt.Sprintf(
				"Latest cleanup: messages %d -> %d, estimated context %d -> %d chars, trimmed tool outputs %d, folded tool rounds %d, deduplicated failures %d, summary lines %d",
				before,
				after,
				beforeRunes,
				afterRunes,
				trimmed,
				folded,
				deduped,
				summaryLines,
			)
		},
		statusTaskObjective:     func(objective string) string { return "Task objective: " + objective },
		statusTaskConstraint:    func(constraint string) string { return "Latest constraint: " + constraint },
		statusTaskDecision:      func(decision string) string { return "Latest decision: " + decision },
		statusTaskProgress:      func(progress string) string { return "Latest progress: " + progress },
		statusTaskRisk:          func(risk string) string { return "Current blocker: " + risk },
		statusRuntimeError:      func(reason string) string { return "Current runtime error: " + reason },
		statusTaskNextStep:      func(next string) string { return "Next step: " + next },
		statusPhaseWaitingModel: "Current phase: waiting for the model response",
		statusPhasePlanning:     "Current phase: generating or revising the plan",
		statusPhaseRunning:      "Current phase: task is still running",
		statusPhaseAssistant:    "Current phase: preparing the assistant response",
		statusPhaseTool:         func(name string) string { return "Current phase: running tool " + name },
		statusPhaseDelegate:     "Current phase: running read-only subtask",
		statusPhasePlanStep:     "Current phase: running the current plan step",
		statusQueuedInput:       func(preview string) string { return "Queued follow-up input: " + preview },
		statusBranch:            func(branch string) string { return "Current branch: " + branch },
		statusDetachedHead:      "Currently on a detached HEAD.",
		statusWorkspaceClean:    "Workspace status: clean",
		statusWorkspaceDirty: func(staged, modified, untracked int) string {
			return fmt.Sprintf("Workspace status: staged %d / modified %d / untracked %d", staged, modified, untracked)
		},
		statusWorkspaceUnavailable: func(reason string) string { return "Workspace status unavailable: " + reason },
		statusCurrentTool:          func(name string) string { return "Current tool: " + name },
		statusCurrentDelegate:      func(task string) string { return "Current subtask: " + task },
		statusCurrentStep: func(index, total int, title string) string {
			return fmt.Sprintf("Current step: %d/%d %s", index, total, title)
		},
		noPendingPlan:         "There is no pending plan.",
		planCleared:           "Cleared the current plan.",
		planSkipped:           func(title string) string { return "Skipped the next step: " + title },
		planMoved:             func(from, to int) string { return fmt.Sprintf("Moved step %d to position %d.", from, to) },
		planMoveUsage:         "usage: /plan move <from> <to>",
		planCommandUsageError: "/plan command requires a subcommand: show, run, clear, skip, move",
		planBusyCancelFirst:   "A task is still running. Cancel it or wait for it to finish before changing the plan.",
		planRunPrompt:         "execute the plan",
		usageSummary: func(turnIn, turnOut, turnTotal, sessionIn, sessionOut, sessionTotal int) string {
			return fmt.Sprintf(
				"Token usage: turn in %d / out %d / total %d; session in %d / out %d / total %d",
				turnIn,
				turnOut,
				turnTotal,
				sessionIn,
				sessionOut,
				sessionTotal,
			)
		},
	},
}

func New(language string) (Messages, error) {
	language = normalize(language)
	if _, ok := catalogs[language]; !ok {
		return Messages{}, fmt.Errorf("unsupported language %q; supported values are zh and en", language)
	}
	return Messages{Language: language}, nil
}

func (m Messages) catalog() catalog {
	if current, ok := catalogs[normalize(m.Language)]; ok {
		return current
	}
	return catalogs["en"]
}

func (m Messages) AssistantLanguageInstruction() string {
	return m.catalog().assistantLanguageInstruction
}

func (m Messages) InteractiveTitle() string {
	return m.catalog().interactiveTitle
}

func (m Messages) InteractiveIntro() string {
	return m.catalog().interactiveIntro
}

func (m Messages) ActiveSkills(names []string) string {
	return m.catalog().activeSkills(names)
}

func (m Messages) SessionCleared() string {
	return m.catalog().sessionCleared
}

func (m Messages) AssistantLabel() string {
	return m.catalog().assistantLabel
}

func (m Messages) HelpLines() []string {
	return append([]string(nil), m.catalog().helpLines...)
}

func (m Messages) NoSkillsFound() string {
	return m.catalog().noSkillsFound
}

func (m Messages) NoActiveSkills() string {
	return m.catalog().noActiveSkills
}

func (m Messages) SkillActivated(name string) string {
	return m.catalog().skillActivated(name)
}

func (m Messages) SkillsCleared() string {
	return m.catalog().skillsCleared
}

func (m Messages) SkillCommandUsageError() string {
	return m.catalog().skillCommandUsageError
}

func (m Messages) SkillUseUsage() string {
	return m.catalog().skillUseUsage
}

func (m Messages) UnknownSkillSubcommand(sub string) string {
	return m.catalog().unknownSkillSubcommand(sub)
}

func (m Messages) ApproveTool(toolName string) string {
	return m.catalog().approveTool(toolName)
}

func (m Messages) ApproveOptions() string {
	return m.catalog().approveOptions
}

func (m Messages) ApprovalRisk(level string) string {
	return m.catalog().approvalRisk(normalizeRiskLevel(level))
}

func (m Messages) ApprovalSummary(summary string) string {
	return m.catalog().approvalSummary(summary)
}

func (m Messages) ApprovalReason(reason string) string {
	return m.catalog().approvalReason(reason)
}

func (m Messages) ApprovalInputRetry() string {
	return m.catalog().approvalInputRetry
}

func (m Messages) ApprovalRequiredNonInteractive(toolName string, level string) string {
	return m.catalog().approvalRequiredNonInteractive(toolName, normalizeRiskLevel(level))
}

func (m Messages) ApprovalDenied(toolName string) string {
	return m.catalog().approvalDenied(toolName)
}

func (m Messages) ApprovalCommand(command string) string {
	return m.catalog().approvalCommand(command)
}

func (m Messages) ApprovalPatchPreview(preview string) string {
	return m.catalog().approvalPatchPreview(preview)
}

func (m Messages) ApprovalPaths(paths string) string {
	return m.catalog().approvalPaths(paths)
}

func (m Messages) ApprovalCommitMessage(message string) string {
	return m.catalog().approvalCommitMessage(message)
}

func (m Messages) ApprovalCommitIncludes(paths string) string {
	return m.catalog().approvalCommitIncludes(paths)
}

func (m Messages) ApprovalCommitExcludes(modified, untracked int) string {
	return m.catalog().approvalCommitExcludes(modified, untracked)
}

func (m Messages) ApprovalCommitNoStagedChanges() string {
	return m.catalog().approvalCommitNoStagedChanges
}

func (m Messages) ApprovalNoArguments() string {
	return m.catalog().approvalNoArguments
}

func (m Messages) ApprovalWarningProtectedBranch(branch string) string {
	return m.catalog().approvalWarningProtectedBranch(branch)
}

func (m Messages) ApprovalWarningDetachedHead() string {
	return m.catalog().approvalWarningDetachedHead
}

func (m Messages) ApprovalReasonReadOnlyCommand() string {
	return m.catalog().approvalReasonReadOnlyCommand
}

func (m Messages) ApprovalReasonCommandMayChangeWorkspace() string {
	return m.catalog().approvalReasonCommandMayChange
}

func (m Messages) ApprovalReasonDangerousCommand(signal string) string {
	return m.catalog().approvalReasonDangerousCommand(signal)
}

func (m Messages) ApprovalReasonPatchEditsFiles(count int) string {
	return m.catalog().approvalReasonPatchEditsFiles(count)
}

func (m Messages) ApprovalReasonPatchDeletesFiles(count int) string {
	return m.catalog().approvalReasonPatchDeletesFiles(count)
}

func (m Messages) ApprovalReasonPatchTouchesManyFiles(count int) string {
	return m.catalog().approvalReasonPatchTouchesMany(count)
}

func (m Messages) ApprovalReasonGitAddScoped(count int) string {
	return m.catalog().approvalReasonGitAddScoped(count)
}

func (m Messages) ApprovalReasonGitAddBroad(count int) string {
	return m.catalog().approvalReasonGitAddBroad(count)
}

func (m Messages) ApprovalReasonGitCommit() string {
	return m.catalog().approvalReasonGitCommit
}

func (m Messages) ApprovalReasonMalformedRequest() string {
	return m.catalog().approvalReasonMalformedRequest
}

func (m Messages) PermissionReasonProtectedPath() string {
	return m.catalog().permissionReasonProtectedPath
}

func (m Messages) PermissionReasonSensitivePath() string {
	return m.catalog().permissionReasonSensitivePath
}

func (m Messages) PermissionReasonSensitiveContent() string {
	return m.catalog().permissionReasonSensitiveContent
}

func (m Messages) PermissionDenied(toolName, reason string) string {
	return m.catalog().permissionDenied(toolName, reason)
}

func (m Messages) PermissionRepeatedDenied(toolName string) string {
	return m.catalog().permissionRepeatedDenied(toolName)
}

func (m Messages) PlanHeader() string {
	return m.catalog().planHeader
}

func (m Messages) PlanStepRunning(index, total int, title string) string {
	return m.catalog().planStepRunning(index, total, title)
}

func (m Messages) PlanStepCompleted(index, total int, title string) string {
	return m.catalog().planStepCompleted(index, total, title)
}

func (m Messages) WaitingForResponse() string {
	return m.catalog().waitingForResponse
}

func (m Messages) RunningTool(name string) string {
	return m.catalog().runningTool(name)
}

func (m Messages) RunningDelegate(task string) string {
	return m.catalog().runningDelegate(task)
}

func (m Messages) DelegateCompleted(summary string) string {
	return m.catalog().delegateCompleted(summary)
}

func (m Messages) DelegateFailed(task string) string {
	return m.catalog().delegateFailed(task)
}

func (m Messages) DelegateCancelled(task string) string {
	return m.catalog().delegateCancelled(task)
}

func (m Messages) ToolFailed(name string) string {
	return m.catalog().toolFailed(name)
}

func (m Messages) TaskFailed() string {
	return m.catalog().taskFailed
}

func (m Messages) FailureReason(reason string) string {
	return m.catalog().failureReason(reason)
}

func (m Messages) FailureReasonProviderRequestTimeout(timeout string) string {
	return m.catalog().failureReasonProviderRequestTimeout(timeout)
}

func (m Messages) FailureReasonProviderResponseTimeout(timeout string) string {
	return m.catalog().failureReasonProviderResponseTimeout(timeout)
}

func (m Messages) FailureReasonProviderStreamTimeout() string {
	return m.catalog().failureReasonProviderStreamTimeout
}

func (m Messages) FailureSuggestion(suggestion string) string {
	return m.catalog().failureSuggestion(suggestion)
}

func (m Messages) FailureProgress(progress string) string {
	return m.catalog().failureProgress(progress)
}

func (m Messages) FailureNoWorkspaceChanges() string {
	return m.catalog().failureNoWorkspaceChanges
}

func (m Messages) SuggestionMalformedToolArguments() string {
	return m.catalog().suggestionMalformedToolArguments
}

func (m Messages) SuggestionRegeneratePatch() string {
	return m.catalog().suggestionRegeneratePatch
}

func (m Messages) SuggestionNarrowTaskOrContinue() string {
	return m.catalog().suggestionNarrowTaskOrContinue
}

func (m Messages) SuggestionRetryProvider() string {
	return m.catalog().suggestionRetryProvider
}

func (m Messages) SuggestionInspectAndRetry(toolName string) string {
	return m.catalog().suggestionInspectAndRetry(toolName)
}

func (m Messages) SuggestionRetryOrRefine() string {
	return m.catalog().suggestionRetryOrRefine
}

func (m Messages) ChoiceHeader() string {
	return m.catalog().choiceHeader
}

func (m Messages) ChoicePrompt() string {
	return m.catalog().choicePrompt
}

func (m Messages) ChoiceInputRetry() string {
	return m.catalog().choiceInputRetry
}

func (m Messages) ChoiceSelected(label string) string {
	return m.catalog().choiceSelected(label)
}

func (m Messages) ChoiceRequiredNonInteractive() string {
	return m.catalog().choiceRequiredNonInteractive
}

func (m Messages) UserInputHeader() string {
	return m.catalog().userInputHeader
}

func (m Messages) UserInputPrompt() string {
	return m.catalog().userInputPrompt
}

func (m Messages) UserInputRetry() string {
	return m.catalog().userInputRetry
}

func (m Messages) UserInputReceived() string {
	return m.catalog().userInputReceived
}

func (m Messages) UserInputRequiredNonInteractive() string {
	return m.catalog().userInputRequiredNonInteractive
}

func (m Messages) TaskControlHint() string {
	return m.catalog().taskControlHint
}

func (m Messages) TaskBusyUseCommands() string {
	return m.catalog().taskBusyUseCommands
}

func (m Messages) TaskCancellationRequested() string {
	return m.catalog().taskCancellationRequested
}

func (m Messages) TaskCancelled() string {
	return m.catalog().taskCancelled
}

func (m Messages) TaskPauseRequested() string {
	return m.catalog().taskPauseRequested
}

func (m Messages) TaskPaused() string {
	return m.catalog().taskPaused
}

func (m Messages) TaskInputQueued() string {
	return m.catalog().taskInputQueued
}

func (m Messages) TaskContinuingQueuedInput() string {
	return m.catalog().taskContinuingQueuedInput
}

func (m Messages) TaskQueuedInputDroppedAfterError() string {
	return m.catalog().taskQueuedInputDroppedAfterError
}

func (m Messages) TaskQueuedInputPreserved() string {
	return m.catalog().taskQueuedInputPreserved
}

func (m Messages) TaskToolFailureContinuing() string {
	return m.catalog().taskToolFailureContinuing
}

func (m Messages) NoRetryAvailable() string {
	return m.catalog().noRetryAvailable
}

func (m Messages) NoContinuableTask() string {
	return m.catalog().noContinuableTask
}

func (m Messages) RecoveryBoundaryPrompt(preview string) string {
	return m.catalog().recoveryBoundaryPrompt(preview)
}

func (m Messages) RecoveryBoundaryPlan(step string) string {
	return m.catalog().recoveryBoundaryPlan(step)
}

func (m Messages) RecoveryHint() string {
	return m.catalog().recoveryHint
}

func (m Messages) RecoveryHintContinue() string {
	return m.catalog().recoveryHintContinue
}

func (m Messages) RecoveryHintRetry() string {
	return m.catalog().recoveryHintRetry
}

func (m Messages) NoActiveTask() string {
	return m.catalog().noActiveTask
}

func (m Messages) StatusHeader() string {
	return m.catalog().statusHeader
}

func (m Messages) StatusUsageSummary(sessionIn, sessionOut, sessionTotal int) string {
	return m.catalog().statusUsageSummary(sessionIn, sessionOut, sessionTotal)
}

func (m Messages) StatusContextWaterline(stage string) string {
	return m.catalog().statusContextWaterline(normalize(stage))
}

func (m Messages) StatusContextCompaction(before, after, beforeRunes, afterRunes, trimmed, folded, deduped, summaryLines int) string {
	return m.catalog().statusContextCompaction(before, after, beforeRunes, afterRunes, trimmed, folded, deduped, summaryLines)
}

func (m Messages) StatusTaskObjective(objective string) string {
	return m.catalog().statusTaskObjective(objective)
}

func (m Messages) StatusTaskConstraint(constraint string) string {
	return m.catalog().statusTaskConstraint(constraint)
}

func (m Messages) StatusTaskDecision(decision string) string {
	return m.catalog().statusTaskDecision(decision)
}

func (m Messages) StatusTaskProgress(progress string) string {
	return m.catalog().statusTaskProgress(progress)
}

func (m Messages) StatusTaskRisk(risk string) string {
	return m.catalog().statusTaskRisk(risk)
}

func (m Messages) StatusRuntimeError(reason string) string {
	return m.catalog().statusRuntimeError(reason)
}

func (m Messages) StatusTaskNextStep(next string) string {
	return m.catalog().statusTaskNextStep(next)
}

func (m Messages) StatusPhaseWaitingModel() string {
	return m.catalog().statusPhaseWaitingModel
}

func (m Messages) StatusPhasePlanning() string {
	return m.catalog().statusPhasePlanning
}

func (m Messages) StatusPhaseRunning() string {
	return m.catalog().statusPhaseRunning
}

func (m Messages) StatusPhaseAssistant() string {
	return m.catalog().statusPhaseAssistant
}

func (m Messages) StatusPhaseTool(name string) string {
	return m.catalog().statusPhaseTool(name)
}

func (m Messages) StatusPhaseDelegate() string {
	return m.catalog().statusPhaseDelegate
}

func (m Messages) StatusPhasePlanStep() string {
	return m.catalog().statusPhasePlanStep
}

func (m Messages) StatusQueuedInput(preview string) string {
	return m.catalog().statusQueuedInput(preview)
}

func (m Messages) StatusBranch(branch string) string {
	return m.catalog().statusBranch(branch)
}

func (m Messages) StatusDetachedHead() string {
	return m.catalog().statusDetachedHead
}

func (m Messages) StatusWorkspaceClean() string {
	return m.catalog().statusWorkspaceClean
}

func (m Messages) StatusWorkspaceDirty(staged, modified, untracked int) string {
	return m.catalog().statusWorkspaceDirty(staged, modified, untracked)
}

func (m Messages) StatusWorkspaceUnavailable(reason string) string {
	return m.catalog().statusWorkspaceUnavailable(reason)
}

func (m Messages) StatusCurrentTool(name string) string {
	return m.catalog().statusCurrentTool(name)
}

func (m Messages) StatusCurrentDelegate(task string) string {
	return m.catalog().statusCurrentDelegate(task)
}

func (m Messages) StatusCurrentStep(index, total int, title string) string {
	return m.catalog().statusCurrentStep(index, total, title)
}

func (m Messages) NoPendingPlan() string {
	return m.catalog().noPendingPlan
}

func (m Messages) PlanCleared() string {
	return m.catalog().planCleared
}

func (m Messages) PlanSkipped(title string) string {
	return m.catalog().planSkipped(title)
}

func (m Messages) PlanMoved(from, to int) string {
	return m.catalog().planMoved(from, to)
}

func (m Messages) PlanMoveUsage() string {
	return m.catalog().planMoveUsage
}

func (m Messages) PlanCommandUsageError() string {
	return m.catalog().planCommandUsageError
}

func (m Messages) PlanBusyCancelFirst() string {
	return m.catalog().planBusyCancelFirst
}

func (m Messages) PlanRunPrompt() string {
	return m.catalog().planRunPrompt
}

func (m Messages) UsageSummary(turnIn, turnOut, turnTotal, sessionIn, sessionOut, sessionTotal int) string {
	return m.catalog().usageSummary(turnIn, turnOut, turnTotal, sessionIn, sessionOut, sessionTotal)
}

func contextWaterlineLabel(language, stage string) string {
	stage = normalize(stage)
	switch language {
	case "zh":
		switch stage {
		case "warning":
			return "预警"
		case "compacting":
			return "已压缩"
		case "saturated":
			return "饱和"
		default:
			return "正常"
		}
	default:
		switch stage {
		case "warning":
			return "warning"
		case "compacting":
			return "compacted"
		case "saturated":
			return "saturated"
		default:
			return "normal"
		}
	}
}

func normalize(language string) string {
	language = strings.TrimSpace(strings.ToLower(language))
	switch {
	case language == "", language == "en", strings.HasPrefix(language, "en-"):
		return "en"
	case language == "zh", strings.HasPrefix(language, "zh-"):
		return "zh"
	default:
		return language
	}
}

func normalizeRiskLevel(level string) string {
	switch strings.TrimSpace(strings.ToLower(level)) {
	case "low":
		return "low"
	case "medium":
		return "medium"
	case "high":
		return "high"
	default:
		return "high"
	}
}

func riskLabel(language, level string) string {
	switch normalize(language) {
	case "zh":
		switch normalizeRiskLevel(level) {
		case "low":
			return "低"
		case "medium":
			return "中"
		default:
			return "高"
		}
	default:
		switch normalizeRiskLevel(level) {
		case "low":
			return "low"
		case "medium":
			return "medium"
		default:
			return "high"
		}
	}
}
