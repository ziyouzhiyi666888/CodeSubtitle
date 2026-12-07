# CodeSubtitle · 双语代码阅读器

![Go](https://img.shields.io/badge/Go-1.20%2B-00ADD8?logo=go&logoColor=white)
![License](https://img.shields.io/badge/License-MIT-green)
![Platform](https://img.shields.io/badge/Platform-Windows-0078D6?logo=windows&logoColor=white)
![Release](https://img.shields.io/github/v/release/ziyouzhiyi666888/CodeSubtitle?color=4f46e5)
![Dependencies](https://img.shields.io/badge/dependencies-0-brightgreen)

![字幕界面](docs/screenshot.png)

免费开源。把代码变成「英文原文 + 中文大白话字幕」的双行对照阅读器，像看电影字幕一样读代码，
同时把删库、删文件、扣款这类高危行标红，方便老板和甲方抽查。

- 纯 Go 标准库，零第三方依赖
- 单文件绿色 exe，双击即用，不弹黑框
- 自带 API Key（BYOK），翻译费用直接付给模型厂商，本工具不经手任何算力
- 本地哈希缓存，同一份代码只翻一次（例外：全空结果或行号未对齐时整份不写缓存，会重新翻）
- **字幕分两档**：默认「大白话」，禁用函数/句柄/回调/闭包这类术语，给不懂代码的人看；另一档「专业」保留术语
- **项目结构图**：拖入整个文件夹后自动画目录关系，可切「分层 / 树状」两种视图，点方框看该模块的文件
- **阅读顺序导读**：静态给出「从哪个文件开始看」，也可让 AI 补一句大白话职责和推荐顺序（结果缓存到本地）

## 下载

到 [Releases](https://github.com/ziyouzhiyi666888/CodeSubtitle/releases) 下载最新的 `CodeSubtitle.exe`，无需安装 Go，也不需要任何运行库。

> 未签名的 exe 第一次运行可能被 Windows Defender 拦一下，选择「仍要运行」即可。

## 快速开始

1. 双击 `CodeSubtitle.exe`
2. 浏览器自动打开本地控制台（`http://127.0.0.1:<随机端口>`）
3. 点右上角 `🔑 API 密钥设置`，选服务商、填 Key，点「测试连接」确认通畅，再「保存」
4. 把代码文件或整个项目文件夹拖进页面
5. 点左侧文件树里的任意文件，等字幕一行行刷出来
6. 想看整体结构，点工具栏的 `🗺 结构图`；想换字幕口味，在同一设置里改「字幕风格」

## 支持的接口

| 服务商 | 接口地址 | 推荐模型 |
|---|---|---|
| DeepSeek | `https://api.deepseek.com` | `deepseek-chat` |
| Qwen 国内站 | `https://dashscope.aliyuncs.com/compatible-mode/v1` | `qwen-plus` |
| Qwen 国际站 | `https://dashscope-intl.aliyuncs.com/compatible-mode/v1` | `qwen-plus` |
| 本地 Ollama | `http://localhost:11434/v1` | `qwen2.5-coder` |
| 任意 OpenAI 兼容接口 | 手填 | 手填 |

Qwen 必须用 `compatible-mode` 兼容地址，不要填 DashScope 原生接口。

## 工作方式

- **只读**：文件由浏览器上传后在内存中处理，程序没有任何写回原文件的代码路径。
- **分批并发**：超过 60 行的文件按每 60 行切批，3 个协程并发请求，每完成一批即时推送渲染（单批过大会顶到输出上限，触发截断重试）。
- **行号对齐**：模型必须按 `[{"line":N,"zh":"...","risk":"none|warn|danger","risk_reason":"..."}]`
  返回；后端做越界丢弃、缺行补空、截断修复。整批行号全越界/0 起编号/相对编号会被判失败并重试，
  部分行没对上时不写缓存，并在界面上直说「有 N 行没对齐」。
- **缓存键**：`SHA256(文件内容 + 模型名 + 接口地址 + 语言 + 字幕风格 + 提示词版本)`，
  换模型、换中转站、改提示词、换字幕风格都会自动重译，不会串用旧结果。
- **本机安全**：只监听 `127.0.0.1`；校验 `Host` 与 `Origin`；`/api/*` 需要首页下发的随机令牌
  （存在 Cookie 里），挡住恶意网页跨站改配置、偷 Key 和 DNS rebinding 读取。

## 文件位置

| 内容 | 位置 |
|---|---|
| 配置（含 API Key） | `%LOCALAPPDATA%\CodeSubtitle\config.json`，不可写时回退到 exe 同级，再不行回退到 `%TEMP%` |
| 翻译缓存 | exe 同级 `.codesubtitle_cache\`，不可写时回退到 `%LOCALAPPDATA%\CodeSubtitle\cache\`，再不行回退到 `%TEMP%\CodeSubtitleCache` |

界面的 `/api/state` 会返回实际生效的缓存目录。

## 自行编译

需要 Go 1.20+：

```bat
build.bat
```

等价于：

```bat
set CGO_ENABLED=0
go build -trimpath -ldflags "-s -w -H windowsgui" -o CodeSubtitle.exe .
```

`-H windowsgui` 是「不弹黑框」的关键；去掉它会带一个控制台窗口。

## 开发与自测

```bat
go vet ./...
go test ./...
go run . -no-browser -port 8791
```

`-no-browser` 用于调试时不自动拉起浏览器。

## 路由

| 方法 | 路径 | 作用 |
|---|---|---|
| GET | `/` | 控制台页面 |
| GET | `/api/state` | 是否已配置、实际缓存目录、服务商预设 |
| POST | `/api/config` | 保存密钥与模型 |
| POST | `/api/test` | 测试连接（发一个 1 token 的最小请求） |
| POST | `/api/models` | 拉取该端点可用模型列表 |
| POST | `/api/upload` | 导入文件（multipart） |
| GET | `/api/file` | 读取某个文件内容（命中缓存时直接带字幕） |
| GET | `/api/translate` | SSE 流式翻译，逐批推送 |
| GET | `/api/arch` | 目录级结构图（节点=目录，边=import 依赖），附带已缓存的 AI 导读 |
| POST | `/api/arch/labels` | 让 AI 生成结构图导读与阅读顺序（结果缓存到磁盘） |
| POST | `/api/shutdown` | 关闭服务 |

## 已知边界

- 单个文件上限 512KB，单次导入上限 2000 个文件 / 60MB。
- 二进制、图片、压缩包、`.git`、`node_modules` 等会自动跳过。
- 风险标注是**提示性审计**，不是安全扫描结论；同一行代码不同次调用可能给出不同等级。
- 未签名的 exe 在部分机器上会被 Windows Defender 拦一次，需手动放行。
- 极少数情况下模型用 0 起编号且多回一条上边界行，整批可能整体错位一格；概率很低，不做额外规则以免误杀正常批次。
- 内存里最多常驻 8 份导入快照（每份上限 60MB），旧快照按最后访问时间淘汰；超过 1 小时没访问的会话会被回收。
