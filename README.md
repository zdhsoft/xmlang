# xmcpp

**xmcpp** 是一门现代、无头文件、无通用宏的 C++ 方言。

设计目标：
- 无头文件，使用参考 Node.js 的 `import` / `export`；每个源文件就是一个模块，不需要 `module` 声明
- 无通用预处理器宏；仅保留编译开关（`#define`/`#const`/`#import`/`#if*`）与编译选项
- 基础数据结构内建（`string`、`vector`、`map`、`set`、`decimal`、`optional`、`unknown` 等）
- 全堆分配 + 引用计数 + Go 风格显式指针（无指针运算）
- `struct` 纯数据；`class` 支持方法/构造/析构/单继承；`interface` 多实现
- 简化泛型 + 约束；反射、装饰器、字段 tag
- 纤程并发（Go 调度理念 + Node.js Promise 风格）
- 直接生成 LLVM IR
- 构建产物为单一独立可执行文件（类似 Go 的 `go build`），内嵌运行时与标准库，无需额外运行时或动态库
- 支持直接执行和 REPL（类似 Node.js）
- 第一版编译器用 **Go** 实现，后续自举

---

## 快速开始（计划中）

```bash
# 直接运行（类似 node）
xmcpp src/app.xmcpp

# 编译（生成单一独立可执行文件，类似 go build）
xmcpp build src/app.xmcpp

# 交互模式
xmcpp repl
```

---

## 文档

| 文档 | 说明 |
|------|------|
| [langlib/README.md](langlib/README.md) | 默认库源码与控制台说明 |
| [docs/language-spec.md](docs/language-spec.md) | 语言规范（v0.2） |
| [docs/requirements.md](docs/requirements.md) | 完整需求文档 |
| [docs/language-overview.md](docs/language-overview.md) | 语言特性概览 |
| [docs/syntactic-sugar.md](docs/syntactic-sugar.md) | 语法糖说明文档（含示例） |
| [docs/architecture.md](docs/architecture.md) | 编译器架构设计 |
| [docs/project-structure.md](docs/project-structure.md) | 工程目录结构 |
| [docs/implementation-plan.md](docs/implementation-plan.md) | 分阶段实现计划 |

---

## 项目结构（目标）

```
xmcpp/
├── src/                  # xmcpp 源码（未来自举用）
├── langlib/              # 默认库源码（std.*）
├── lib/                  # 第三方包
├── dist/                 # 编译输出
├── compiler/             # Go 实现的编译器（第一版）
│   ├── cmd/
│   ├── preprocess/       # 编译开关处理
│   ├── lexer/
│   ├── parser/
│   ├── ast/
│   ├── desugar/          # 语法糖脱糖
│   ├── checker/
│   ├── monomorph/        # 泛型单态化
│   ├── codegen/
│   └── runtime/
├── docs/                 # 文档
├── examples/             # 示例程序
└── README.md
```

---

## 当前状态

语言设计已基本完成（规范、需求、语法糖文档已对齐）。默认库源码位于 `langlib/`，全部用 xmcpp 实现。控制台按 Go 的分层对接系统：当前先完成 macOS（libSystem），Linux 与 Windows 保留同一接口。

第一版目标：用 Go 实现能编译并运行最简单程序的编译器。

---

## 许可证

待定
