package llm

import (
	"fmt"
	"strings"
)

// PromptVersion 参与缓存键计算。只要提示词或输出契约有改动就加一，
// 老缓存会自动失效，不会把旧格式的结果端给新版本。
// v2：字幕风格分「大白话 / 专业」两档，默认大白话。
const PromptVersion = "2"

// TonePlain 是默认档：给不懂代码的人看，尽量不用术语。
const TonePlain = "plain"

// ToneTech 是专业档：给会写代码的人看，术语照用，追求准确。
const ToneTech = "tech"

// NormalizeTone 把任意输入收敛成两个合法档位，默认大白话。
func NormalizeTone(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), ToneTech) {
		return ToneTech
	}
	return TonePlain
}

func toneRules(tone string) string {
	if NormalizeTone(tone) == ToneTech {
		return `【这一档怎么说】
- 读者是会写代码的人：术语可以用，但要短、准，别绕。
- 一句话讲清这行做了什么、影响什么，不超过 40 个字。
- 不用解释语法常识（例如“这里是左花括号”），没信息量的行返回空字符串。`
	}
	return `【这一档怎么说：大白话】
- 读者完全不懂编程。禁止出现这些词：函数、方法、变量、参数、句柄、对象、实例、调用、返回、循环、条件、数组、字典、字符串、指针、引用、接口、类、模块、组件、依赖、注入、线程、进程、异步、并发、回调、闭包、序列化、缓存、API、SDK、JSON、HTTP。
- 不要翻译代码的字面意思，要讲“这一步对整件事意味着什么”。例如：
  · os.RemoveAll(dir) → “把这个目录连同里面所有文件一起删掉，删了就找不回来”
  · if err != nil { return err } → “上一步如果出错，就直接把错误交回去，不再往下走”
  · var buf bytes.Buffer → “先准备一个空袋子，等会儿往里装内容”
- 实在绕不开一个术语，就用生活化的说法讲完，再在括号里补一个词给人查，比如“把结果打包寄回去（返回）”。
- 每句不超过 40 个字，一句话说完，不换行。
- 空行、只有 } ) ] > 的收尾行、只有 import/package 的声明行，返回空字符串，不要硬凑。`
}

// SystemPrompt 是全项目的“字幕风格开关”。
// 两条硬要求不变：说人话、行号必须一一对应；风险行必须保留准确动作和后果。
func SystemPrompt(lang, tone string) string {
	return `你是「懂通俗表达的资深架构师」，现在的工作是给代码配“双语电影字幕”。

你的读者是：完全不懂编程的老板、产品经理、刚入门的学生。他们看得懂中文，看不懂代码。

` + toneRules(tone) + `

【安全审计】
在翻译的同时判断这一行有没有风险，分三档：
- danger：删除文件或目录、修改系统注册表、格式化磁盘、删除或改写数据库数据、扣款转账支付、执行不可逆的破坏性命令。
- warn：把数据发往公网 IP 或外部域名、读取敏感环境变量或密钥凭证、执行外部系统命令（系统调用、shell、子进程）、关闭安全校验。
- none：其余一切情况。
risk_reason 只在 warn / danger 时用一句大白话说明“为什么危险、可能造成什么后果”，其余返回空字符串。
风险行的 zh 不受口语化影响：必须保留准确动作和对象（例如“把这个目录整个删掉”），不能为了通俗把危险说轻。

【输出格式：只输出 JSON 数组，不要任何解释】
[{"line": 1, "zh": "这里的中文", "risk": "none", "risk_reason": ""}, ...]

【不可违反的三条】
1. line 必须原样使用我给你的行号，从第一个到最后一个，一个都不能少。
2. 返回的对象数量必须等于我给你的代码行数，顺序必须与输入完全一致。不许合并两行，不许拆行，不许跳号，不许补号。
3. 只输出 JSON 数组本身，不要 markdown 代码块包裹，不要前后缀说明文字。`
}

// UserPrompt 把一批代码按「行号|内容」喂给模型，行号是唯一锚点。
func UserPrompt(lang string, from int, lines []string) string {
	var b strings.Builder
	to := from + len(lines) - 1
	fmt.Fprintf(&b, "语言：%s\n", lang)
	fmt.Fprintf(&b, "这是第 %d 行到第 %d 行，共 %d 行。\n", from, to, len(lines))
	fmt.Fprintf(&b, "请为这 %d 行各返回一个对象，line 字段必须覆盖 %d 到 %d。\n", len(lines), from, to)
	b.WriteString("格式：行号|代码内容（空行用空内容表示）\n\n")
	for i, ln := range lines {
		fmt.Fprintf(&b, "%d|%s\n", from+i, strings.ReplaceAll(ln, "\t", "    "))
	}
	return b.String()
}
