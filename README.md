# GMeter

HTTP 压测工具，同一个二进制提供两种入口：

- `gmeter run`：CLI，面向自动化脚本、无 GUI 的平台（如 Linux 服务器）和 AI Agent，报告为 JSON。
- `gmeter` 或 `gmeter desktop`：原生桌面端，面向人工操作，提供工作区编辑、实时运行、结果筛选与诊断。界面由 mygo 原生绘制，不依赖 webview、Node 或 Bun。

桌面端不生成 HTML 报告；需要机器可读的完整报告时，从 GUI 导出 JSON，或在 CLI 使用 `-o`。

## 安装

需要 Go 1.27.3 或更高版本。

```bash
git clone https://github.com/themarchrain/gmeter
cd gmeter
go install
```

桌面端目前只在 Windows 上验证；Linux/macOS 的 GUI 打包与安装器尚未提供。CLI 在 Linux 上可正常构建和运行。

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
gmeter            # 无参数启动 GUI
gmeter desktop    # 等价的显式子命令
```

桌面端启动后默认带一个工作区，可以：

- 新建分组、子分组和请求，编辑方法、URL、请求头、请求体与多用户请求头；
- 编辑工作区默认、分组、条目三层执行参数覆盖，并查看继承值与生效值；
- 打开、保存工作区 JSON（兼容旧 `req.json` 导入），导出单条目或分组报告；
- 单条目运行或按分组串行运行直属请求，分组启动前预校验全部条目，停止时结束当前条目；
- 查看实时摘要、结果表格（带分组/条目标记）、筛选、详情与诊断；分组报告包含每个条目的完整报告，并按全部条目记录重新聚合总摘要。

## 命令行参数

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
| `--request-timeout` | - | 单次请求超时（毫秒） | 5000 |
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

- `request`：所有线程共享的请求配置
- `users`：用户隔离配置（可选）。线程 i 使用 `users[i % len(users)]`，一般用于让不同线程携带不同用户 token
- users 数组长度需要 >= 线程数

## 桌面工作区格式

桌面端保存 version 2 的 `workspace.json`：

```json
{
  "version": 2,
  "name": "GMeter Workspace",
  "defaultExecution": {
    "threads": 10,
    "rampUpSeconds": 0,
    "loops": 1,
    "requestTimeoutMs": 5000,
    "dryRun": false
  },
  "groups": [
    {
      "id": "group-1",
      "name": "Default Group",
      "execution": {},
      "items": [
        {
          "id": "item-1",
          "name": "Desktop Run",
          "execution": {},
          "request": {
            "url": "https://example.com/api",
            "method": "POST",
            "headers": {"Content-Type": "application/json"},
            "body": "{}"
          },
          "users": []
        }
      ]
    }
  ]
}
```

- 执行参数按“工作区默认 → 直属分组 → 条目”解析；嵌套的祖先分组不参与继承，与旧桌面端行为一致。
- 分组可以递归嵌套。
- 打开旧版 `req.json` 时会自动导入为单组单条目。
- 未知字段会被忽略，缺失字段补默认值。

## 开发

```bash
go test ./...
GOOS=linux go build ./...   # 验证 CLI 在无 GUI 平台可构建
go build .                  # 构建当前平台的二进制（含桌面端）
go run .                    # 启动桌面端
```

## 延期事项

V1 不包含以下内容：

- 自定义标题栏、主题切换、中英切换、事件控制台；
- 工作区自动持久化（仅显式打开/保存）；
- 桌面安装包与自动更新（当前发布流程仍只产出 CLI 产物）；
- Linux/macOS 的 GUI 打包与安装器；
- HTML 报告（不做，CLI 与导出报告均为 JSON）。
