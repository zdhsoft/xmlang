# xmcpp 编译器架构

第一版使用 **Go** 实现，直接生成 LLVM IR。语言规则见 `language-spec.md`，需求见 `requirements.md`，语法糖脱糖规则见 `syntactic-sugar.md`。

## 整体流程

```
源文件 (.xmcpp) + .def 文件
    ↓
Compile-time Switch Processor（#define / #const / #import / #if*，源文件级）
    ↓
Lexer（词法分析）
    ↓
Parser（语法分析）→ AST（含语法糖节点）
    ↓
Desugar / AST Lowering（语法糖降级为普通语义节点）
    ↓
Type Checker（类型检查 + 名称解析 + 约束检查 + 访问控制）
    ↓
Monomorphization（泛型实例化收集与单态化）
    ↓
Code Generator（生成 LLVM IR + 反射元数据）
    ↓
LLVM 工具链（llc / clang）→ 链接（静态并入运行时、标准库与元数据）→ 单一独立可执行文件
```

> 编译产物与 Go 的 `go build` 一致：每个入口生成一个独立的单文件可执行程序，不依赖外部 xmcpp 运行时或动态库（操作系统基础系统库除外），可直接拷贝到同平台机器运行。

直接执行模式：

```
源文件 → 前端 → Codegen → 内存中 JIT 或临时文件执行
```

> 编译开关处理必须在词法/语法分析前完成，因为条件为假的分支可能包含不完整或当前平台不可用的代码；`.def` 文件只包含 `#define`、`#const`、`#import`、注释及条件指令，不进入普通 AST。

## 主要模块

### 1. Compile-time Switch Processor
- 处理 `#define`、`#const`、`#import`、`#ifdef`、`#ifndef`、`#if`、`#elif`、`#else`、`#endif`
- 实现定义优先级：系统定义 > `#const` > 命令行 `-D` > `.def` 导入 > 源文件 `#define`
- 维护 `.def` 文件搜索路径与重复导入处理
- 处理 `feature("name")`、系统定义（`__XMCPP__` 等）与编译期特殊值（`__LINE__`、`__FUNC__`、`__CLASS__`、`__FILE__`）的占位/展开
- 拒绝带参数宏、文本替换、字符串化、token 拼接

### 2. Lexer
- 负责把预处理后的源码切成 Token
- 处理关键字、标识符、字面量（含数字后缀、`char`/`string` 转义）、运算符；内建类型关键字包括 `string` 与 `buffer`
- 支持模板字符串 `` `...${expr}...` ``（可跨行；输出普通 `string` 拼接/格式化语义）
- 识别 `import`、`export`、`impl`、`init`、字段 tag 反引号字面量、装饰器 `@name`

### 3. Parser
- 递归下降或 Pratt Parser；生成 AST
- 支持：
  - 函数、类、结构体、接口、枚举、类型别名
  - `class` 的 `:` 单继承与 `impl:` 接口列表；`class`/`struct` 的 `init` 块
  - `import` / `export`
  - 泛型与 `where` 约束
  - lambda、函数引用、成员函数引用
  - `try`/`catch`/`finally`/`throw`、`defer`
  - `go` / `chan` / `select` / `make` / `close`
  - `switch`、范围 `for`、传统 `for`、`break`/`continue`/`out`
  - 解构 `auto [a, b]` / `auto {x, y}`、多返回值 `[T, error]`、初始化列表、展开 `...`
  - 字段 tag 与装饰器
  - 语法糖：`?.`、`??`、`a..b` / `a..=b`、块级 `break`、`out`
  - 类外成员函数实现（同文件）：`ReturnType Class::method(...) {}`、`Class::Class(...)`、`Class::~Class()`、`ReturnType Class::operator+(...)`（`:=` 不支持）

### 4. AST
建议节点类型：
- `File` / `Module` / `ImportDecl` / `ExportDecl`
- `FuncDecl` / `ClassDecl` / `StructDecl` / `InterfaceDecl` / `EnumDecl` / `TypeAliasDecl`
- `VarDecl` / `ConstDecl` / `FieldDecl`（含 tags）
- `Decorator`
- `CallExpr` / `BinaryExpr` / `UnaryExpr` / `MemberExpr` / `OptionalChainExpr` / `CoalesceExpr`
- `IfStmt` / `WhileStmt` / `DoWhileStmt` / `ForStmt` / `RangeForStmt` / `SwitchStmt` / `BlockStmt` / `LabeledBlock`
- `BreakStmt` / `ContinueStmt` / `OutStmt` / `ReturnStmt` / `DeferStmt`
- `TryStmt` / `CatchClause` / `FinallyClause` / `ThrowStmt`
- `GoStmt` / `SendStmt` / `ReceiveExpr` / `SelectStmt` / `ChanType`
- `DestructureDecl` / `MultiReturnType` / `MultiReturnExpr`
- `RangeExpr` / `SpreadExpr` / `TemplateStringExpr`
- `Tag` / `ReflectExpr`

### 5. Desugar / AST Lowering
- 将语法糖降级为普通语义节点（详见 `syntactic-sugar.md`）：
  - `?.` → 临时变量 + `nil` 检查
  - `??` → 临时变量 + `nil`/`optional` 检查
  - 块级 `break` / `out` / `out label` → 块退出控制流（保证 `defer` 在退出路径执行）
  - 解构 → 临时变量 + 逐项/逐字段取值
  - 多返回值 → 元组/结构返回 + 解构
  - 范围 `for` → 迭代器/索引循环
  - 模板字符串 → `string` 拼接/格式化调用
  - `...` 展开 → 容器元素展开 / 调用参数展开
- 脱糖后保持 `defer`、`try`/`finally` 与块退出的语义一致

### 6. Type Checker
- 名称解析、模块导入解析（含相对路径、`lib/`、`std.*`）
- `std.*` 解析到仓库 `langlib/` 默认库源码；`print`/`println`/`eprintln` 作为预置名字注入
- 类型推导（`auto`、lambda 返回类型）
- 真值规则检查（数值不可隐式转 `bool`；引用/指针/接口/`optional` 可判空）
- 泛型实例化收集、约束检查（`Equatable` / `Comparable` / `Hashable` / `Numeric`）
- 重载决议、运算符重载决议
- 访问控制检查（`public` / `protected` / `private`）
- `struct`/`class`/`interface` 规则检查（`struct` 全 public、可有非虚方法/构造/模板、不支持派生和接口；`class` 单继承；接口通过 `impl:` 多实现）
- 接口只做编译期契约检查：实现方必须通过 `impl:` 列出接口，并提供名称、参数类型、返回类型和 `const` 均匹配的方法；接口本身无方法体，声明不生成方法实现；接口类型可用于变量、参数、返回值和字段；通过接口类型调用时转到具体类的方法
- 类型别名按真别名解析，与底层类型等同
- `init` 块在字段初始化之后、构造函数体之前执行
- 多返回值与解构 arity 检查
- `const` 不可修改检查；`#const` 不可重定义检查
- 并发检查：`go` 的操作数必须是调用；`<-` 只用于 channel；`select` 的 `case` 必须是发送或接收
- 引用计数相关语义检查（可选早期简化）

### 7. Monomorphization
- 收集所有泛型函数/类/结构体使用点
- 按具体类型参数生成实例（全局去重，跨模块由编译器/链接统一处理）
- 生成具体版本的符号信息（含类型参数）
- 为每个实例确定 `__FUNC__` / `__CLASS__` 的最终值

### 8. Code Generator
- 遍历 AST 生成 LLVM IR
- 处理：
  - 基本类型映射（`bool`、整数、`byte`、`char`、`f64`、`decimal`、`enum`、内建 `string`、内建 `buffer`）
  - 引用类型（引用计数头 + 对象/fat pointer）
  - 容器（`array`、`vector`、`map`、`set`、`optional`）
  - 函数调用、重载、虚派发；通过接口类型调用时按具体对象转到实现类方法
  - 控制流（`switch`、范围 `for`、`out`/`break`/`defer` 清理路径）
  - 异常（landing pad / runtime 调用）与 goroutine 挂起/恢复点
  - 内建函数（`println`、`string(x)`、`reflect` 等）
  - 反射元数据（类型、字段、方法、枚举成员、装饰器、tag）
  - 生成对象布局与初始化/析构调用

### 9. Runtime（运行时）
需要用 C 或 LLVM IR 实现的基础运行时：
- 引用计数操作（retain / release，跨线程原子操作）
- 对象分配器（线程本地缓存，tcmalloc 风格）
- `string` 实现，全面对齐 Node.js / V8：UTF-16 代码单元、Latin-1 单字节与 UTF-16 双字节顺序串、Cons 拼接、Sliced 切片、External、Thin、按需扁平化；Cons / Sliced 最小长度 13；API 对齐 Node.js `String`
- `buffer` 实现，全面对齐 Node.js `Buffer`：backing store + `byteOffset` + `length` 视图、小对象分配池、完整 `Buffer` API
- `decimal` 高精度实现
- `vector` / `map` / `set` / `array` / `optional` 基础实现
- `println` / `print` / 控制台标准流 / 错误类型（`Error`、`FileError`、`IoError`）
- 默认库实现位于 `langlib/`，全部用 xmcpp 编写；对照 Go 标准库源码转换而来
- 系统对接分层对照 Go：`std` -> `internal/syscall` -> 平台运行时。第一版先实现 macOS（经 libSystem），Linux / Windows 保留同一接口
- 异常运行时（throw/unwind/catch）
- goroutine 调度器，完全对齐 Go：G-M-P、`GOMAXPROCS`、启动时只有主线程、工作线程按需创建、`sysmon`、netpoller、可增长栈与约 10 ms 抢占
- channel 与 `select` 实现（`make` / send / receive / `close`）
- 反射元数据访问辅助
- 运行时与用到的标准库以静态方式链接进最终可执行文件；最终产物为单一独立可执行文件，不单独分发运行时库

### 10. Driver（命令行）
```
xmcpp <file>              # 直接执行
xmcpp run <file>          # 直接执行
xmcpp build <file>...     # 编译（可多入口，默认输出 dist/）
xmcpp repl                # 交互模式
xmcpp --emit-llvm ...     # 输出 LLVM IR
```
- 支持 `--feature=name`、`-D NAME[=value]`、`-o`、优化级别、模块搜索路径、`--warnings-as-errors`
- 读取 `xmcpp.toml`（`[project]`、`[[targets]]`）与 `.def` 文件
- 入口规则：未指定且存在多个 `main` 时报错；指定入口后其他 `main` 不参与链接
- 每个入口链接为单一独立可执行文件（类似 Go 的 `go build` 产物）：运行时与用到的标准库静态内嵌，不依赖额外运行时或动态库（操作系统基础系统库除外）
- 诊断输出文件/行/列与级别，退出码 0 成功、非 0 失败

## 第一版范围（MVP）

优先实现：
1. Compile-time Switch Processor（`#define`/`#const`/`#import`/`#if*`、`-D`、feature）
2. Lexer + Parser（基本语法 + 枚举/switch/控制流）
3. 简单类型检查（含真值、访问控制、多返回值）
4. 语法糖脱糖（至少解构、可选链/空值合并、`out`、块级 `break`、范围 `for`、模板字符串）
5. 生成能调用 `println` 的 LLVM IR
6. `void main()` / `i32 main()` 入口
7. 直接执行一个 hello world

暂不实现：
- 完整泛型约束与单态化（先支持简单实例化）
- 并发运行时（先预留接口）
- 反射/装饰器/tag 完整运行时（先支持解析与元数据生成）
- REPL 完整功能（可先做简单版）

## 技术选型

| 组件 | 选择 | 理由 |
|------|------|------|
| 实现语言 | Go | 开发快，适合第一版 |
| LLVM 绑定 | `tinygo.org/x/go-llvm` 或调用 `llc` | 简单可靠 |
| 测试 | Go testing | 标准 |

## 后续自举路径

1. Go 编译器能编译足够多的 xmcpp 代码
2. 用 xmcpp 重写 Lexer / Parser / Checker
3. 逐步替换 Go 实现
4. 最终实现自举
