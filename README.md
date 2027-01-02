# xmcpp

**xmcpp** 是一门现代、无头文件、无通用宏的 C++ 方言。

设计目标：
- 无头文件，使用参考 Node.js 的 `import` / `export`；每个源文件就是一个模块，不需要 `module` 声明
- 无通用预处理器宏；仅保留编译开关（`#define`/`#const`/`#import`/`#if*`）与编译选项
- `string`、`buffer` 与 `i32` 等一样是内建基础类型；`string` 对齐 Node.js / V8，`buffer` 对齐 Node.js `Buffer`
- 基础数据结构内建（`vector`、`map`、`set`、`decimal`、`optional`、`unknown` 等）
- 全堆分配 + 引用计数 + Go 风格显式指针（无指针运算）
- 类型别名是 C++ 风格真别名，不是新类型
- `struct` 全 public，可有成员方法/构造/模板，方法非虚，不支持派生；`class` 支持方法/构造/析构/单继承，用 `impl:` 实现接口；接口只做编译期实现检查，支持接口类型变量、参数、返回值和字段；`error` 也须 `impl: error`；`class`/`struct` 支持 `init` 初始化块
- 简化泛型 + 约束；反射、装饰器、字段 tag
- goroutine 并发，对齐 Go：关键字 `go` / `chan` / `select`；调度、`GOMAXPROCS` 与初始线程也按 Go；I/O 使用普通同步写法
- 直接生成 LLVM IR
- 构建产物为单一独立可执行文件（类似 Go 的 `go build`），内嵌运行时与标准库，无需额外运行时或动态库
- 支持直接执行和 REPL（类似 Node.js）
- 第一版编译器用 **Go** 实现，后续自举

---

## 快速开始

### 1. 环境准备

- **Go**：1.22 及以上（当前使用 `go1.27.3 darwin/arm64`）
- **Clang / LLVM**：用于把生成的 LLVM IR 编译为原生可执行文件  
  推荐安装 Homebrew LLVM：
  ```bash
  brew install llvm
  # clang 路径：/opt/homebrew/opt/llvm/bin/clang
  ```
  编译器会按以下顺序自动查找 clang：`/opt/homebrew/opt/llvm/bin/clang`、`/usr/local/opt/llvm/bin/clang`、`/usr/bin/clang`、以及 `PATH` 中的 `clang`。
- **Go 依赖**：编译器使用 `github.com/zdhsoft/xmutilsgo/xm` 工具函数库，已在 `go.mod` 中声明，首次构建时自动下载（或执行 `go mod download`）。

### 2. 生成编译器

在仓库根目录执行：

```bash
# 1) 编译并静态检查全部编译器包
go build ./compiler/...
go vet ./compiler/...

# 2) 生成编译器可执行文件 dist/xmcpp
go build -o dist/xmcpp ./compiler/cmd/xmcpp
```

生成后可验证版本：

```bash
./dist/xmcpp --version
# xmcpp 0.1.0
```

### 3. 新编译器使用方法

```bash
# 直接编译并运行（类似 node）
./dist/xmcpp examples/hello.xmcpp
./dist/xmcpp run examples/hello.xmcpp [程序参数...]

# 编译为独立可执行文件（默认输出到 dist/<文件名>）
./dist/xmcpp build examples/hello.xmcpp
./dist/xmcpp build examples/hello.xmcpp -o /tmp/hello_bin

# 仅做类型检查
./dist/xmcpp check examples/hello.xmcpp

# 输出生成的 LLVM IR
./dist/xmcpp --emit-llvm examples/hello.xmcpp

# 查看帮助
./dist/xmcpp --help
```

常用选项：

| 选项 | 说明 |
|------|------|
| `-o <path>` | 指定输出可执行文件路径（`build` / `run`） |
| `-O0` / `-O2` 等 | 指定 clang 优化级别，默认 `-O2` |
| `-D NAME[=value]` | 定义编译期开关 |
| `--feature=name` | 启用语言特性开关 |
| `--emit-llvm` | 只输出 LLVM IR，不链接可执行文件 |
| `--keep-temp` | 保留编译过程中的临时文件（IR 等） |
| `--warnings-as-errors` | 将警告视为错误 |
| `--help` / `-h` | 显示用法说明 |
| `--version` / `-v` | 显示版本号 |

### 4. 编译流程与运行要求

编译流程为：`loader -> desugar -> checker -> monomorph -> codegen -> clang`。

- 编译器会自动向上查找包含 `langlib/` 与 `compiler/runtime/runtime.c` 的仓库根目录，作为标准库与运行时源文件根路径。
- 生成的可执行文件会链接运行时 `compiler/runtime/runtime.c` 与 Darwin 平台层 `compiler/runtime/syscall_darwin.c`（`-DXMCPP_RUNTIME_HAS_SYSCALL -lpthread -lm`），产物为独立 Mach-O 可执行文件。
- 使用 `-o` 时输出到指定路径；未指定时 `build` 默认输出到 `dist/<入口文件名>`（无 `.xmcpp` 后缀），`run` 默认输出到系统临时目录。

### 5. 运行示例

```bash
./dist/xmcpp run examples/hello.xmcpp
# hello xmcpp

./dist/xmcpp run examples/fibonacci.xmcpp
# 55

./dist/xmcpp run examples/console.xmcpp
# hello xmcpp
# sum=3
# stdout tty=false
# this goes to stdout
# this goes to stderr

./dist/xmcpp run examples/sugar/2_1_auto.xmcpp
./dist/xmcpp run examples/import_demo/main.xmcpp
```

全部语法糖示例见 [examples/README.md](examples/README.md)。

### 6. 交互模式

```bash
./dist/xmcpp repl
# 或直接运行 ./dist/xmcpp（在 TTY 终端下自动进入 REPL）
```

REPL 会持久化变量、函数与类型定义，支持直接输入表达式（自动打印结果）、语句、顶层声明与模块导入：

```text
xmcpp> i32 x = 1
xmcpp> x + 2
3
xmcpp> void greet()
... { println("hi"); }
xmcpp> greet()
hi
```

- 未带分号的输入会自动补全分号；括号、字符串、块或 `do`/`if` 等未闭合时自动继续到下一行（续行提示符 `...`）。
- 重新提交同名同签名的函数/类外成员实现/运算符重载会替换旧定义；同一行多次声明会拆分保存，替换其中一个不会丢失其他声明。
- 已提交的语句与全局初始化副作用在后续轮次重放时会被静音，不会重复输出；单轮执行默认 5 秒超时保护。
- 内置元命令：

| 命令 | 说明 |
|------|------|
| `.help` | 显示帮助 |
| `.exit` / `.quit` | 退出 REPL |
| `.clear` | 清空会话状态 |
| `.vars` | 列出当前全局变量及其类型 |
| `.funcs` | 列出当前用户函数签名 |
| `.src` | 查看累积的会话源码 |

---

## 文档

| 文档 | 说明 |
|------|------|
| [langlib/README.md](langlib/README.md) | 默认库源码与控制台说明 |
| [docs/language-spec.md](docs/language-spec.md) | 语言规范（v0.3） |
| [docs/requirements.md](docs/requirements.md) | 完整需求文档 |
| [docs/language-overview.md](docs/language-overview.md) | 语言特性概览 |
| [docs/syntactic-sugar.md](docs/syntactic-sugar.md) | 语法糖说明文档（含示例） |
| [docs/architecture.md](docs/architecture.md) | 编译器架构设计 |
| [docs/project-structure.md](docs/project-structure.md) | 工程目录结构 |
| [docs/implementation-plan.md](docs/implementation-plan.md) | 分阶段实现计划 |
| [examples/README.md](examples/README.md) | 入门示例与全部语法糖示例 |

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

语言设计已基本完成（规范、需求、语法糖文档已对齐）。并发模型对齐 Go goroutine，关键字为 `go` / `chan` / `select`；调度与初始线程也按 Go（G-M-P、`GOMAXPROCS`、启动时只有主线程）。`string`、`buffer` 都是与 `i32` 同类的内建基础类型：`string` 的内存布局和 API 对齐 Node.js / V8，`buffer` 对齐 Node.js `Buffer`。默认库源码位于 `langlib/`，全部用 xmcpp 实现。控制台按 Go 的分层对接系统：当前先完成 macOS（libSystem），Linux 与 Windows 保留同一接口。编译器与运行时已实现 `go` / `chan` / `select`、Node.js / V8 风格 `string`，以及 Node.js `Buffer` 风格 `buffer`。

第一版目标：用 Go 实现能编译并运行最简单程序的编译器。

---

## 许可证

待定
