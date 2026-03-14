package i18n

import (
	"fmt"
	"strings"
)

type Messages struct {
	Language string
}

type catalog struct {
	assistantLanguageInstruction     string
	interactiveTitle                 string
	interactiveIntro                 string
	activeSkills                     func([]string) string
	sessionCleared                   string
	assistantLabel                   string
	helpLines                        []string
	noSkillsFound                    string
	noActiveSkills                   string
	skillActivated                   func(string) string
	skillsCleared                    string
	skillCommandUsageError           string
	skillUseUsage                    string
	unknownSkillSubcommand           func(string) string
	approveTool                      func(string) string
	approveOptions                   string
	approvalInputRetry               string
	approvalRequiredNonInteractive   func(string) string
	approvalDenied                   func(string) string
	waitingForResponse               string
	runningTool                      func(string) string
	toolFailed                       func(string) string
	taskFailed                       string
	failureReason                    func(string) string
	failureSuggestion                func(string) string
	failureProgress                  func(string) string
	suggestionMalformedToolArguments string
	suggestionRegeneratePatch        string
	suggestionNarrowTaskOrContinue   string
	suggestionRetryProvider          string
	suggestionInspectAndRetry        func(string) string
	suggestionRetryOrRefine          string
	choiceHeader                     string
	choicePrompt                     string
	choiceInputRetry                 string
	choiceSelected                   func(string) string
	choiceRequiredNonInteractive     string
	usageSummary                     func(int, int, int, int, int, int) string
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
		approveTool:        func(toolName string) string { return "是否批准执行 " + toolName + "？" },
		approveOptions:     "[y]是 / [n]否 / [a]本会话始终允许: ",
		approvalInputRetry: "请输入 y、n 或 a。",
		approvalRequiredNonInteractive: func(toolName string) string {
			return fmt.Sprintf("%s 需要审批；请在交互模式下运行或传入 -auto-approve", toolName)
		},
		approvalDenied:     func(toolName string) string { return fmt.Sprintf("已拒绝 %s", toolName) },
		waitingForResponse: "正在等待模型响应...",
		runningTool:        func(name string) string { return "正在执行工具: " + name },
		toolFailed:         func(name string) string { return "工具执行失败: " + name },
		taskFailed:         "本轮执行失败",
		failureReason: func(reason string) string {
			if strings.TrimSpace(reason) == "" {
				return ""
			}
			return "原因: " + reason
		},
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
		suggestionMalformedToolArguments: "模型返回了格式不合法的工具参数；建议重试，或更换更稳定的模型/Provider。",
		suggestionRegeneratePatch:        "让模型重新生成严格符合 apply_patch 格式的补丁，再继续执行。",
		suggestionNarrowTaskOrContinue:   "缩小任务范围，或基于当前结果继续下一轮，而不是一次做太多事。",
		suggestionRetryProvider:          "这更像是 Provider 或网络问题；建议稍后重试，必要时切换接口地址或模型。",
		suggestionInspectAndRetry: func(toolName string) string {
			return fmt.Sprintf("先检查 %s 的输入和当前工作区状态，再决定是否重试。", toolName)
		},
		suggestionRetryOrRefine:      "请根据上面的原因调整输入后重试，必要时把任务拆小。",
		choiceHeader:                 "需要你的选择",
		choicePrompt:                 "请输入编号、ID 或标签: ",
		choiceInputRetry:             "无效选择，请重新输入编号、ID 或标签。",
		choiceSelected:               func(label string) string { return "已选择: " + label },
		choiceRequiredNonInteractive: "当前操作需要用户选择；请在交互模式下运行",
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
		approvalInputRetry:     "Please answer with y, n, or a.",
		approvalRequiredNonInteractive: func(toolName string) string {
			return fmt.Sprintf("approval required for %s; rerun in interactive mode or pass -auto-approve", toolName)
		},
		approvalDenied:     func(toolName string) string { return fmt.Sprintf("approval denied for %s", toolName) },
		waitingForResponse: "Waiting for the model response...",
		runningTool:        func(name string) string { return "Running tool: " + name },
		toolFailed:         func(name string) string { return "Tool failed: " + name },
		taskFailed:         "The current turn failed",
		failureReason: func(reason string) string {
			if strings.TrimSpace(reason) == "" {
				return ""
			}
			return "Reason: " + reason
		},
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
		suggestionMalformedToolArguments: "The model returned malformed tool arguments. Retry the task or switch to a more reliable model/provider.",
		suggestionRegeneratePatch:        "Ask the model to regenerate a patch that strictly follows the apply_patch format, then continue.",
		suggestionNarrowTaskOrContinue:   "Narrow the task scope or continue from the current result instead of doing too much in one turn.",
		suggestionRetryProvider:          "This looks like a provider or network issue. Retry later, or switch the endpoint or model if needed.",
		suggestionInspectAndRetry: func(toolName string) string {
			return fmt.Sprintf("Inspect the %s input and current workspace state before retrying.", toolName)
		},
		suggestionRetryOrRefine:      "Adjust the input based on the reason above and retry. If needed, split the task into smaller steps.",
		choiceHeader:                 "Your choice is required",
		choicePrompt:                 "Enter the number, ID, or label: ",
		choiceInputRetry:             "Invalid choice. Enter the number, ID, or label again.",
		choiceSelected:               func(label string) string { return "Selected: " + label },
		choiceRequiredNonInteractive: "this action requires a user choice; rerun in interactive mode",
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

func (m Messages) ApprovalInputRetry() string {
	return m.catalog().approvalInputRetry
}

func (m Messages) ApprovalRequiredNonInteractive(toolName string) string {
	return m.catalog().approvalRequiredNonInteractive(toolName)
}

func (m Messages) ApprovalDenied(toolName string) string {
	return m.catalog().approvalDenied(toolName)
}

func (m Messages) WaitingForResponse() string {
	return m.catalog().waitingForResponse
}

func (m Messages) RunningTool(name string) string {
	return m.catalog().runningTool(name)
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

func (m Messages) FailureSuggestion(suggestion string) string {
	return m.catalog().failureSuggestion(suggestion)
}

func (m Messages) FailureProgress(progress string) string {
	return m.catalog().failureProgress(progress)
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

func (m Messages) UsageSummary(turnIn, turnOut, turnTotal, sessionIn, sessionOut, sessionTotal int) string {
	return m.catalog().usageSummary(turnIn, turnOut, turnTotal, sessionIn, sessionOut, sessionTotal)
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
