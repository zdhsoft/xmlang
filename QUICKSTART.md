# 快速开始（给 Cursor 用）

## 1. 创建项目

```bash
mkdir xmcpp && cd xmcpp
```

把本目录下所有文件复制进去。

## 2. 初始化 Go 模块

```bash
go mod init github.com/yourname/xmcpp
```

## 3. 创建编译器骨架

```bash
mkdir -p compiler/cmd/xmcpp
mkdir -p compiler/{lexer,parser,ast,checker,codegen,runtime,driver}
```

## 4. 最小 main.go

创建 `compiler/cmd/xmcpp/main.go`：

```go
package main

import (
    "fmt"
    "os"
)

func main() {
    if len(os.Args) < 2 {
        fmt.Println("xmcpp - xmcpp compiler")
        fmt.Println("Usage: xmcpp <file.xmcpp>")
        os.Exit(1)
    }
    fmt.Println("TODO: compile", os.Args[1])
}
```

## 5. 构建

```bash
cd compiler && go build -o ../dist/xmcpp ./cmd/xmcpp
```

## 6. 下一步

按照 `docs/implementation-plan.md` 从 Phase 1（Lexer）开始实现。

参考文档：
- `docs/architecture.md` - 架构
- `docs/requirements.md` - 完整需求
- `docs/language-overview.md` - 语言概览
- `examples/hello.xmcpp` - 目标示例
