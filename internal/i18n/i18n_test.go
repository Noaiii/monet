package i18n

import "testing"

func TestNewSupportsZhAndEn(t *testing.T) {
	for _, input := range []string{"zh", "zh-CN", "en", "en-US"} {
		msgs, err := New(input)
		if err != nil {
			t.Fatalf("new messages for %q: %v", input, err)
		}
		if msgs.Language != "zh" && msgs.Language != "en" {
			t.Fatalf("unexpected normalized language: %q", msgs.Language)
		}
	}
}

func TestNewRejectsUnsupportedLanguage(t *testing.T) {
	if _, err := New("fr"); err == nil {
		t.Fatal("expected unsupported language error")
	}
}

func TestMessagesUseCatalogForParameterizedText(t *testing.T) {
	msgs, err := New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	if got := msgs.ToolFailed("apply_patch"); got != "工具执行失败: apply_patch" {
		t.Fatalf("unexpected tool failed text: %q", got)
	}
	if got := msgs.FailureReason("decode args"); got != "原因: decode args" {
		t.Fatalf("unexpected failure reason: %q", got)
	}
	if got := msgs.FailureReasonProviderStreamTimeout(); got != "原因: 在请求超时时间内未读完整个流式响应，当前轮已超时。" {
		t.Fatalf("unexpected provider stream timeout text: %q", got)
	}
	if got := msgs.ApprovalRisk("high"); got != "风险等级: 高" {
		t.Fatalf("unexpected approval risk text: %q", got)
	}
	if got := msgs.ApprovalRequiredNonInteractive("apply_patch", "medium"); got != "apply_patch 需要审批（中风险）；请在交互模式下运行或传入 -auto-approve" {
		t.Fatalf("unexpected approval required text: %q", got)
	}
	if got := msgs.ApprovalWarningProtectedBranch("main"); got != "警告: 当前提交将直接落在分支 main。" {
		t.Fatalf("unexpected protected branch warning: %q", got)
	}
	if got := msgs.ApprovalCommitIncludes("a.go, b.go"); got != "本次提交将包含已暂存路径: a.go, b.go" {
		t.Fatalf("unexpected commit includes text: %q", got)
	}
	if got := msgs.ApprovalCommitExcludes(2, 1); got != "工作区另有未暂存 2 / 未跟踪 1，本次提交不会包含它们。" {
		t.Fatalf("unexpected commit excludes text: %q", got)
	}
	if got := msgs.ApprovalWarningDetachedHead(); got != "警告: 当前处于 detached HEAD，建议先切到目标分支再提交。" {
		t.Fatalf("unexpected detached head warning: %q", got)
	}
	if got := msgs.PermissionReasonProtectedPath(); got != "请求涉及受保护的工作区控制路径，默认不允许继续执行。" {
		t.Fatalf("unexpected protected path reason: %q", got)
	}
	if got := msgs.PermissionReasonSensitivePath(); got != "请求涉及可能包含密钥或凭据的敏感路径，需要你额外确认。" {
		t.Fatalf("unexpected sensitive path reason: %q", got)
	}
	if got := msgs.PermissionDenied("read_file", "请求涉及受保护的工作区控制路径，默认不允许继续执行。"); got != "已阻止 read_file: 请求涉及受保护的工作区控制路径，默认不允许继续执行。" {
		t.Fatalf("unexpected permission denied text: %q", got)
	}
	if got := msgs.PermissionRepeatedDenied("apply_patch"); got != "本轮中类似的 apply_patch 请求已被拒绝，已直接阻止重复执行。" {
		t.Fatalf("unexpected repeated denied text: %q", got)
	}
	if got := msgs.PlanHeader(); got != "执行计划" {
		t.Fatalf("unexpected plan header text: %q", got)
	}
	if got := msgs.PlanStepRunning(1, 3, "检查仓库"); got != "计划步骤 1/3 进行中: 检查仓库" {
		t.Fatalf("unexpected running plan text: %q", got)
	}
	if got := msgs.TaskInputQueued(); got != "已记录补充输入，本轮结束后继续处理。" {
		t.Fatalf("unexpected queued task input text: %q", got)
	}
	if got := msgs.TaskPauseRequested(); got != "正在暂停当前任务..." {
		t.Fatalf("unexpected pause requested text: %q", got)
	}
	if got := msgs.TaskPaused(); got != "当前任务已暂停。" {
		t.Fatalf("unexpected paused text: %q", got)
	}
	if got := msgs.TaskContinuingQueuedInput(); got != "继续处理刚才记录的补充输入..." {
		t.Fatalf("unexpected continue queued input text: %q", got)
	}
	if got := msgs.TaskQueuedInputDroppedAfterError(); got != "本轮失败，未自动继续刚才排队的补充输入；如需继续，请重新发送。" {
		t.Fatalf("unexpected dropped queued input text: %q", got)
	}
	if got := msgs.TaskQueuedInputPreserved(); got != "已保留排队中的补充输入，继续时会在当前轮后处理。" {
		t.Fatalf("unexpected preserved queued input text: %q", got)
	}
	if got := msgs.NoRetryAvailable(); got != "当前没有可重试的请求。" {
		t.Fatalf("unexpected no retry text: %q", got)
	}
	if got := msgs.NoContinuableTask(); got != "当前没有可继续的任务或计划。" {
		t.Fatalf("unexpected no continuable task text: %q", got)
	}
	if got := msgs.RecoveryBoundaryPrompt("修复这个错误"); got != "恢复边界: 最近请求 修复这个错误" {
		t.Fatalf("unexpected recovery boundary prompt text: %q", got)
	}
	if got := msgs.RecoveryBoundaryPlan("2/3 修复代码"); got != "恢复边界: 2/3 修复代码" {
		t.Fatalf("unexpected recovery boundary plan text: %q", got)
	}
	if got := msgs.RecoveryHint(); got != "可输入 /continue 继续当前计划或恢复刚才失败/取消的请求；如需原样重试最近一次请求，可输入 /retry。" {
		t.Fatalf("unexpected recovery hint text: %q", got)
	}
	if got := msgs.RecoveryHintContinue(); got != "推荐下一步: /continue 从最近恢复边界继续；如需原样重试最近一次请求，可输入 /retry。" {
		t.Fatalf("unexpected continue recovery hint text: %q", got)
	}
	if got := msgs.RecoveryHintRetry(); got != "推荐下一步: /retry 原样重试最近一次请求；如需基于当前状态继续，也可输入 /continue。" {
		t.Fatalf("unexpected retry recovery hint text: %q", got)
	}
	if got := msgs.StatusUsageSummary(12, 3, 15); got != "会话累计 Token: 输入 12 / 输出 3 / 总计 15" {
		t.Fatalf("unexpected status usage text: %q", got)
	}
	if got := msgs.StatusTaskConstraint("保留中英文输出"); got != "最近约束: 保留中英文输出" {
		t.Fatalf("unexpected status task constraint text: %q", got)
	}
	if got := msgs.StatusTaskDecision("日志格式选哪个？ => JSONL"); got != "最近决策: 日志格式选哪个？ => JSONL" {
		t.Fatalf("unexpected status task decision text: %q", got)
	}
	if got := msgs.StatusTaskProgress("1. 保存 runtime checkpoint"); got != "最近进展: 1. 保存 runtime checkpoint" {
		t.Fatalf("unexpected status task progress text: %q", got)
	}
	if got := msgs.StatusBranch("main"); got != "当前分支: main" {
		t.Fatalf("unexpected status branch text: %q", got)
	}
	if got := msgs.StatusWorkspaceDirty(1, 2, 3); got != "工作区状态: 已暂存 1 / 已修改 2 / 未跟踪 3" {
		t.Fatalf("unexpected status workspace text: %q", got)
	}
	if got := msgs.FailureNoWorkspaceChanges(); got != "未对工作区应用任何修改。" {
		t.Fatalf("unexpected no workspace changes text: %q", got)
	}
	if got := msgs.StatusPhaseWaitingModel(); got != "当前阶段: 正在等待模型响应" {
		t.Fatalf("unexpected waiting model phase text: %q", got)
	}
	if got := msgs.TaskToolFailureContinuing(); got != "工具执行失败，但当前任务仍在继续。" {
		t.Fatalf("unexpected tool failure continuing text: %q", got)
	}
	if got := msgs.StatusPhaseTool("apply_patch"); got != "当前阶段: 正在执行工具 apply_patch" {
		t.Fatalf("unexpected tool phase text: %q", got)
	}
	if got := msgs.RunningDelegate("检查仓库结构"); got != "正在执行只读子任务: 检查仓库结构" {
		t.Fatalf("unexpected delegate running text: %q", got)
	}
	if got := msgs.DelegateCompleted("仓库主要有 cmd/ 和 internal/"); got != "只读子任务已完成: 仓库主要有 cmd/ 和 internal/" {
		t.Fatalf("unexpected delegate completed text: %q", got)
	}
	if got := msgs.DelegateFailed("检查仓库结构"); got != "只读子任务失败: 检查仓库结构" {
		t.Fatalf("unexpected delegate failed text: %q", got)
	}
	if got := msgs.DelegateCancelled("检查仓库结构"); got != "只读子任务已取消: 检查仓库结构" {
		t.Fatalf("unexpected delegate cancelled text: %q", got)
	}
	if got := msgs.StatusPhaseDelegate(); got != "当前阶段: 正在执行只读子任务" {
		t.Fatalf("unexpected delegate phase text: %q", got)
	}
	if got := msgs.StatusCurrentDelegate("检查仓库结构"); got != "当前子任务: 检查仓库结构" {
		t.Fatalf("unexpected current delegate text: %q", got)
	}
	if got := msgs.StatusRuntimeError("permission denied"); got != "当前运行错误: permission denied" {
		t.Fatalf("unexpected runtime error text: %q", got)
	}
	if got := msgs.StatusPhasePlanStep(); got != "当前阶段: 正在执行计划步骤" {
		t.Fatalf("unexpected plan step phase text: %q", got)
	}
	if got := msgs.StatusQueuedInput("补充第二轮约束"); got != "排队中的补充输入: 补充第二轮约束" {
		t.Fatalf("unexpected queued input status text: %q", got)
	}
	if got := msgs.UserInputHeader(); got != "需要你的补充说明" {
		t.Fatalf("unexpected user input header text: %q", got)
	}
	if got := msgs.UserInputRetry(); got != "输入不能为空，请补充后重试。" {
		t.Fatalf("unexpected user input retry text: %q", got)
	}
}
