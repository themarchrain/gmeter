# GMeter

HTTP 压测工具。CLI 面向自动化场景、无 GUI 的平台（如 Linux 服务器）和 AI Agent，报告为 JSON；桌面 GUI 面向人工操作，后续开发。

## 安装

```bash
git clone https://github.com/themarchrain/gmeter
cd gmeter
go install
```

或直接运行：

```bash
go run .
```

## 快速开始

```bash
# 1. 创建 req.json，格式见下方“配置文件”
# 2. 运行压测
gmeter run -n 10 -t 5 -l 3 -c ./req.json -o ./report.json
# 3. 读取 report.json，交给脚本或 Agent 处理
```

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
| `--max-duration` | - | 最大持续时间（秒），0 表示不限 | 0 |
| `--dry-run` | - | 验证配置格式，不实际发请求 | false |

## 配置文件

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

- `users`：用户隔离配置（可选）。线程 i 使用 `users[i % len(users)]`

  > 一般用于配置不同线程对应不同的用户（通过请求头的 token 区分）

- users 数组长度需要 >= 线程数
