package i18n

import (
	"fmt"
	"strings"
)

type Messages struct {
	Language string
}

func New(language string) (Messages, error) {
	switch normalize(language) {
	case "zh":
		return Messages{Language: "zh"}, nil
	case "en":
		return Messages{Language: "en"}, nil
	default:
		return Messages{}, fmt.Errorf("unsupported language %q; supported values are zh and en", language)
	}
}

func (m Messages) AssistantLanguageInstruction() string {
	switch m.Language {
	case "zh":
		return "Respond to the user in Simplified Chinese unless they explicitly ask for another language."
	default:
		return "Respond to the user in English unless they explicitly ask for another language."
	}
}

func (m Messages) InteractiveTitle() string {
	if m.Language == "zh" {
		return "Monet 交互模式"
	}
	return "Monet Interactive Mode"
}

func (m Messages) InteractiveIntro() string {
	if m.Language == "zh" {
		return "输入问题后回车发送，/help 查看帮助，/clear 清空会话，/exit 退出。"
	}
	return "Type a request and press enter. Use /help for help, /clear to reset, and /exit to quit."
}

func (m Messages) ActiveSkills(names []string) string {
	if m.Language == "zh" {
		return "当前已启用 skill: " + strings.Join(names, ", ")
	}
	return "Active skills: " + strings.Join(names, ", ")
}

func (m Messages) SessionCleared() string {
	if m.Language == "zh" {
		return "会话已清空。"
	}
	return "Session cleared."
}

func (m Messages) AssistantLabel() string {
	if m.Language == "zh" {
		return "Monet"
	}
	return "Monet"
}

func (m Messages) HelpLines() []string {
	if m.Language == "zh" {
		return []string{
			"/help  查看帮助",
			"/clear 清空当前会话历史",
			"/skill list         列出可用 skills",
			"/skill show         查看当前启用的 skills",
			"/skill use <name>   启用一个 skill",
			"/skill clear        清空当前启用的 skills",
			"/exit  退出交互模式",
		}
	}
	return []string{
		"/help  Show help",
		"/clear Clear current session history",
		"/skill list         List available skills",
		"/skill show         Show active skills",
		"/skill use <name>   Activate a skill",
		"/skill clear        Clear active skills",
		"/exit  Exit interactive mode",
	}
}

func (m Messages) NoSkillsFound() string {
	if m.Language == "zh" {
		return "没有发现可用的 skill。"
	}
	return "No skills were found."
}

func (m Messages) NoActiveSkills() string {
	if m.Language == "zh" {
		return "当前没有启用任何 skill。"
	}
	return "No skills are currently active."
}

func (m Messages) SkillActivated(name string) string {
	if m.Language == "zh" {
		return "已启用 skill: " + name
	}
	return "Activated skill: " + name
}

func (m Messages) SkillsCleared() string {
	if m.Language == "zh" {
		return "已清空当前启用的 skills。"
	}
	return "Cleared active skills."
}

func (m Messages) SkillCommandUsageError() string {
	if m.Language == "zh" {
		return "skill 命令需要一个子命令: list, show, use, clear"
	}
	return "skill command requires a subcommand: list, show, use, clear"
}

func (m Messages) SkillUseUsage() string {
	if m.Language == "zh" {
		return "用法: /skill use <name>"
	}
	return "usage: /skill use <name>"
}

func (m Messages) UnknownSkillSubcommand(sub string) string {
	if m.Language == "zh" {
		return fmt.Sprintf("未知的 skill 子命令 %q", sub)
	}
	return fmt.Sprintf("unknown skill subcommand %q", sub)
}

func (m Messages) ApproveTool(toolName string) string {
	if m.Language == "zh" {
		return "是否批准执行 " + toolName + "？"
	}
	return "Approve " + toolName + "?"
}

func (m Messages) ApproveOptions() string {
	if m.Language == "zh" {
		return "[y]是 / [n]否 / [a]本会话始终允许: "
	}
	return "[y]es / [n]o / [a]lways for this session: "
}

func (m Messages) ApprovalInputRetry() string {
	if m.Language == "zh" {
		return "请输入 y、n 或 a。"
	}
	return "Please answer with y, n, or a."
}

func (m Messages) ApprovalRequiredNonInteractive(toolName string) string {
	if m.Language == "zh" {
		return fmt.Sprintf("%s 需要审批；请在交互模式下运行或传入 -auto-approve", toolName)
	}
	return fmt.Sprintf("approval required for %s; rerun in interactive mode or pass -auto-approve", toolName)
}

func (m Messages) ApprovalDenied(toolName string) string {
	if m.Language == "zh" {
		return fmt.Sprintf("已拒绝 %s", toolName)
	}
	return fmt.Sprintf("approval denied for %s", toolName)
}

func (m Messages) WaitingForResponse() string {
	if m.Language == "zh" {
		return "正在等待模型响应..."
	}
	return "Waiting for the model response..."
}

func (m Messages) RunningTool(name string) string {
	if m.Language == "zh" {
		return "正在执行工具: " + name
	}
	return "Running tool: " + name
}

func (m Messages) ToolFailed(name string) string {
	if m.Language == "zh" {
		return "工具执行失败: " + name
	}
	return "Tool failed: " + name
}

func (m Messages) ChoiceHeader() string {
	if m.Language == "zh" {
		return "需要你的选择"
	}
	return "Your choice is required"
}

func (m Messages) ChoicePrompt() string {
	if m.Language == "zh" {
		return "请输入编号、ID 或标签: "
	}
	return "Enter the number, ID, or label: "
}

func (m Messages) ChoiceInputRetry() string {
	if m.Language == "zh" {
		return "无效选择，请重新输入编号、ID 或标签。"
	}
	return "Invalid choice. Enter the number, ID, or label again."
}

func (m Messages) ChoiceSelected(label string) string {
	if m.Language == "zh" {
		return "已选择: " + label
	}
	return "Selected: " + label
}

func (m Messages) ChoiceRequiredNonInteractive() string {
	if m.Language == "zh" {
		return "当前操作需要用户选择；请在交互模式下运行"
	}
	return "this action requires a user choice; rerun in interactive mode"
}

func (m Messages) UsageSummary(turnIn, turnOut, turnTotal, sessionIn, sessionOut, sessionTotal int) string {
	if m.Language == "zh" {
		return fmt.Sprintf(
			"Token 用量: 本轮 输入 %d / 输出 %d / 总计 %d; 会话累计 输入 %d / 输出 %d / 总计 %d",
			turnIn,
			turnOut,
			turnTotal,
			sessionIn,
			sessionOut,
			sessionTotal,
		)
	}
	return fmt.Sprintf(
		"Token usage: turn in %d / out %d / total %d; session in %d / out %d / total %d",
		turnIn,
		turnOut,
		turnTotal,
		sessionIn,
		sessionOut,
		sessionTotal,
	)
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
