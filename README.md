# xmcpp

**xmcpp** 是一门现代、无头文件、无宏的 C++ 方言。

设计目标：
- 无头文件，使用 `import` / `export`（类似 Node.js）
- 基础数据结构内建（`string`、`vector`、`map`、`decimal` 等）
- 全堆分配 + 引用计数
- 纤程并发（Go 调度理念 + Node.js Promise 风格）
- 直接生成 LLVM IR
- 支持直接执行和 REPL（类似 Node.js）
- 第一版编译器用 **Go** 实现，后续自举

---

## 快速开始（计划中）

```bash
# 直接运行（类似 node）
xmcpp src/app.xmcpp

# 编译
xmcpp build src/app.xmcpp

# 交互模式
xmcpp repl
```

---

## 文档

| 文档 | 说明 |
|------|------|
| [docs/requirements.md](docs/requirements.md) | 完整需求文档 |
| [docs/language-overview.md](docs/language-overview.md) | 语言特性概览 |
| [docs/architecture.md](docs/architecture.md) | 编译器架构设计 |
| [docs/project-structure.md](docs/project-structure.md) | 工程目录结构 |
| [docs/implementation-plan.md](docs/implementation-plan.md) | 分阶段实现计划 |

---

## 项目结构（目标）

```
xmcpp/
├── src/                  # xmcpp 源码（未来自举用）
├── lib/                  # 第三方包
├── dist/                 # 编译输出
├── compiler/             # Go 实现的编译器（第一版）
│   ├── cmd/
│   ├── lexer/
│   ├── parser/
│   ├── ast/
│   ├── checker/
│   ├── codegen/
│   └── runtime/
├── docs/                 # 文档
├── examples/             # 示例程序
└── README.md
```

---

## 当前状态

语言设计已基本完成（完备度约 88%），可以开始实现第一版编译器。

第一版目标：用 Go 实现能编译并运行最简单程序的编译器。

---

## 许可证

待定
