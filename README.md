# GMeter

HTTP 调试与独立压测工具。同一个二进制提供两种入口：

- `gmeter run`：CLI，面向脚本、无 GUI 的平台和自动化流程，输出 JSON 报告。
- `gmeter` 或 `gmeter desktop`：原生桌面工作台，提供 API 调试和压测两个模式。界面由 mygo 原生绘制，不依赖 webview、Node 或 Bun。

桌面端当前只在 Windows 上验收和提供。CLI 在 Linux 上可正常构建和运行。

## 首版边界

已包含：

- API 调试：单次 HTTP 请求、环境变量、cURL 导入、响应查看、本机历史。
- 压测工作台：压测方案、压测组、运行预览、实时摘要、全量统计、失败样本、导出。
- version 3 工作区：稳定 ID、严格 JSON、原子写入、旧格式迁移。
- 本机历史：调试与压测两类记录、报文留存与清理、脱敏导出。
- Windows 凭据管理器：敏感请求头通过本机凭据名引用，工作区不保存凭据值。

首版不包含：

- 桌面安装包、自动更新、Linux/macOS 的 GUI 打包。
- 工作区自动持久化；只有显式保存才会写文件。
- HTML 报告；CLI 报告和桌面导出都是 JSON。
- 主题切换、中英切换、事件控制台。
- 压测方案页的完整请求头、查询参数和按线程用户头编辑。压测方案页编辑目标、请求体、环境、压测组和执行参数；完整请求编辑在 API 调试页完成。
- 对任意自由文本的通用秘密识别。脱敏只针对已知凭据值和敏感字段。

旧 `desktop/` 源码保留但已冻结，不再是正式入口。

## 安装

需要 Go 1.27.3 或更高版本。

```bash
git clone https://github.com/themarchrain/gmeter
cd gmeter
go install
```

或者直接构建：

```bash
go build -o gmeter.exe .
```

Windows 桌面端的凭据功能依赖 Windows Credential Manager。其他平台没有可用的系统凭据后端，桌面端会显示“凭据后端不可用”，不会退回明文保存。

## 快速开始

CLI：

```bash
# 1. 创建 req.json，格式见下方“CLI 配置文件”
# 2. 运行压测
gmeter run -n 10 -t 5 -l 3 -c ./req.json -o ./report.json
# 3. 读取 report.json，交给脚本或 Agent 处理
```

桌面端：

```bash
gmeter            # 无参数启动工作台
gmeter desktop    # 等价的显式子命令
```

桌面端的基本流程：

1. 打开已有工作区，或从空工作区开始。
2. 在“API 调试”中新建请求，填写方法、URL、查询参数、请求头和请求体；可以导入 Bash 或 PowerShell 7 的 cURL 命令。
3. 选择环境，用环境基础地址和 `{{变量名}}` 解析目标，点击“发送”查看响应。
4. 在“压测工作台”新建方案，选择请求、环境和压测组，调整线程、Ramp-up、循环和超时，预览实际目标后开始运行。
5. 运行结束后查看全量统计、失败分类和失败样本；必要时导出 JSON，或从失败样本回到调试页继续排查。

## 命令行

CLI 的命令、参数、配置、输出、退出状态和 dry-run 语义保持不变。CLI 不读取桌面设置，也不读取 version 3 工作区。

```bash
gmeter run <options>
```

| 参数 | 短参数 | 说明 | 默认值 |
|------|--------|------|--------|
| `--threads` | `-n` | 线程数（必填） | - |
| `--ramp-up` | `-t` | 预热时间（秒），线程渐进启动 | 0（立即启动） |
| `--loop` | `-l` | 每个线程循环次数 | 1 |
| `--config` | `-c` | 配置文件路径 | `./req.json` |
| `--output` | `-o` | JSON 报告输出路径（默认打印到终端） | stdout |
| `--request-timeout` | - | 单次请求超时（毫秒）；0 表示不设请求期限 | 5000 |
| `--max-duration` | - | 最大持续时间（秒），到达后停止启动新线程，在途请求正常完成；0 表示不限 | 0 |
| `--dry-run` | - | 验证配置格式，不实际发请求 | false |

## CLI 配置文件

`req.json` 示例：

```json
{
  "request": {
    "url": "http://example.com/api",
    "method": "POST",
    "headers": {
      "Content-Type": "application/json"
    },
    "body": "{}"
  },
  "users": [
    {
      "headers": {
        "token": "user-token-1",
        "x-user-id": "1001"
      }
    }
  ]
}
```

- `request`：所有线程共享的请求配置。
- `users`：用户隔离配置（可选）。线程 i 使用 `users[i % len(users)]`，一般用于让不同线程携带不同用户 token。
- 如果提供 `users`，数组长度需要不小于线程数。

## 桌面工作区 version 3

桌面端保存 version 3 的 `workspace.json`：

```json
{
  "version": 3,
  "id": "workspace-1",
  "name": "Example",
  "requests": [
    {
      "id": "req-1",
      "name": "Items",
      "method": "GET",
      "url": "items",
      "query": [{"name": "page", "value": "1"}],
      "headers": [{"name": "Authorization", "credential": "api-token"}],
      "body": ""
    }
  ],
  "requestGroups": [],
  "environments": [
    {
      "id": "env-dev",
      "name": "开发",
      "baseUrl": "http://127.0.0.1:8080/api/",
      "variables": {"tenant": "demo"}
    }
  ],
  "loadDefaults": {
    "threads": 10,
    "rampUpSeconds": 0,
    "loops": 1,
    "requestTimeoutMs": 5000,
    "dryRun": false
  },
  "loadGroups": [
    {
      "id": "lg-1",
      "name": "默认组",
      "defaults": {"threads": 20},
      "planIds": ["plan-1"]
    }
  ],
  "loadPlans": [
    {
      "id": "plan-1",
      "name": "Items 压测",
      "requestId": "req-1",
      "environmentId": "env-dev",
      "overrides": {"loops": 3},
      "details": {"recordAllFailures": false}
    }
  ]
}
```

要点：

- 请求、请求组、环境、压测组、压测方案都使用稳定 ID；新建工作区和旧格式迁移会分配新 ID，重新打开 v3 保留已有 ID。
- 压测负载按“工作区 `loadDefaults` → 直属压测组 `defaults` → 方案 `overrides`”三层解析。祖先压测组的默认值不会向下继承。
- 请求 URL 可以是相对地址，由环境基础地址解析；基础地址作为目录使用时以 `/` 结尾。
- 环境变量使用 `{{name}}` 插值，只做一遍替换，不递归展开。
- v3 是严格格式：未知字段、尾随文档、结构错误都会导致打开失败；失败时保留当前会话，不替换为空工作区。
- 保存使用临时文件后替换，写入成功才更新当前路径和脏状态。
- 打开 version 2 工作区或旧 CLI `req.json` 时进入迁移会话，必须另存为新文件。源文件不会被覆盖，路径别名和同文件硬链接也会被拒绝。
- 无法迁移或需要重新解释的字段会以迁移提示显示字段路径。
- 保存时会拒绝 URL 中的用户信息、敏感查询参数，以及带字面值的敏感请求头。敏感请求头应填写凭据名。

## API 调试

“调试”在这里指单次请求诊断，不是开发期日志。只有点击“发送”才会发出 HTTP 请求。

- 方法、URL、查询参数（允许重名）、请求头、请求体。
- 请求头可以写字面值，也可以填写本机凭据名；凭据值不会写入工作区。
- 环境选择、环境基础地址、环境变量 `{{name}}` 插值。
- cURL 导入支持 Bash 和 PowerShell 7 两种方言。导入只生成草稿，不发送请求。
- 响应展示状态、响应头、耗时和正文；JSON 自动格式化，非 UTF-8 正文按二进制处理。
- 响应正文最多展示 1 MiB；超过后标记截断。
- 只自动跟随同源重定向，跨源重定向不跟随并显示提示。
- 传输错误文本不包含 bearer、Cookie 或含密 URL。
- 每次发送后写入本机调试历史；写入失败只提示“历史未保存”，不影响已完成的请求。

## 压测工作台

- 压测方案引用已保存的请求和环境，可以设置线程、Ramp-up、循环、超时和是否 dry-run。
- 压测组提供组默认值，并维护直属方案的有序列表；格式支持组嵌套，但只有直属组默认值参与方案解析。
- 方案可以配置业务条件和失败明细策略。工作区格式还支持方案级按线程请求头覆盖，首版界面暂不提供该编辑入口。
- 业务条件比较响应 JSON 的一个顶层字段和一个 JSON 标量。
- 开始前显示实际目标、生效负载和运行范围；请求缺失或方案未保存时不会开始。
- 运行中提供实时摘要，摘要刷新频率不高于 4 Hz；停止只取消当前运行，不影响已保存的工作区。
- 运行使用不可变快照，开始后修改工作区不会改变本次运行的目标。
- 全量统计独立于明细采集上限；明细先到先停，不停止统计。
- 失败样本默认最多 20 条；开启“逐条记录失败”后最多 500 条；单次运行明细总量最多 16 MiB；请求和响应每侧最多保存 64 KiB 报文。组会话共用明细上限。
- 失败样本可以查看报文，或在调试页打开为可编辑草稿；打开草稿不会自动发送。
- 导出 JSON 包含运行条件、全量统计、结果状态和明细范围；只有用户选择时才包含报文，导出仍经过脱敏。

## 本机历史与隐私

历史文件位于 `%AppData%\gmeter\history.json`，桌面设置位于 `%AppData%\gmeter\desktop-settings.json`。

- 默认保留最近 200 条调试记录和 100 条压测记录。
- 报文总预算 32 MiB；超出后优先保留摘要，旧报文可能变为不可恢复。
- 可以只清理报文而保留摘要，也可以清理全部记录；清理后界面会说明报文不可恢复。
- 调试和压测历史分开浏览，均可导出 JSON。
- 历史、工作区和导出会脱敏已知凭据值、敏感请求头、URL 用户信息和敏感查询参数。
- 凭据值只保存到 Windows Credential Manager；工作区和历史只保存凭据名。
- 关闭报文留存后仍保留统计摘要，但新记录不会保存报文。

## 构建与验证

```bash
go test ./... -count=1
go vet ./...
go build ./...
GOOS=linux GOARCH=amd64 go build ./...
```

`GOOS=linux` 只验证 CLI 可构建；桌面端需要 Windows 图形环境。

## 延期事项

- 桌面安装包、代码签名和自动更新。
- Linux/macOS 的桌面打包与安装器。
- 工作区自动保存、崩溃恢复和多窗口。
- 分布式压测、定时任务和云端结果存储。
- HTML 报告和图表导出。
- 主题、国际化、事件控制台和插件系统。
