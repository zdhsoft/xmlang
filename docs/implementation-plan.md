# 实现计划

## 总体策略

第一版用 **Go** 实现一个最小可用编译器，能编译并运行简单程序。后续逐步完善，最终用 xmcpp 自举。语言规范见 `language-spec.md`，需求见 `requirements.md`，架构见 `architecture.md`，语法糖脱糖规则见 `syntactic-sugar.md`。

---

## Phase 0：项目初始化（1-2 天）

- [x] 创建 Go 模块
- [x] 建立目录结构（`cmd/`、`internal/lexer`、`internal/parser`、`internal/checker`、`internal/codegen`、`runtime/`、`tests/`）
- [x] 实现命令行框架（cobra 或标准 flag）
- [x] 能打印版本和帮助
- [x] 建立文档与测试目录（`docs/`、`examples/`、`tests/`）

**验收**：`xmcpp --help` 能运行

---

## Phase 1：编译开关与词法分析器（3-5 天）

- [x] Compile-time Switch Processor：`#define`、`#const`、`#import`、`#ifdef`/`#ifndef`/`#if`/`#elif`/`#else`/`#endif`
- [x] 定义优先级（系统定义 > `#const` > `-D` > `.def` 导入 > 源文件 `#define`）
- [x] `.def` 文件解析与搜索路径、重复导入处理
- [x] 系统定义（`__XMCPP__`、`__VERSION__`、`__DEBUG__`、`__PLATFORM__`、`__ARCH__`）与 `feature()`、`-D`
- [x] Token 定义
- [x] 基本字面量（整数及后缀、浮点、布尔、字符、字符串、模板字符串 `` `...${}...` ``）
- [x] 关键字与运算符
- [x] 注释、import/export、字段 tag 反引号、装饰器 `@name`

**验收**：
- 能把 `void main() { println("hello"); }` 切成正确 Token
- 能正确处理 `#ifdef` 条件为假时丢弃分支、`.def` 导入、`-D` 覆盖与 `#const` 不可重定义

---

## Phase 2：语法分析器（5-8 天）

- [x] 表达式解析（含 `?.`、`??`、`..`/`..=`、`...`、lambda、初始化列表）
- [x] 函数声明（重载、可变参数、函数引用/成员函数引用）
- [x] 变量声明（`auto`、`:=`、`const`、解构 `auto [a, b]` / `auto {x, y}`）
- [x] 语句：`if`/`else`、`while`、`do-while`、传统 `for`、范围 `for`、`switch`、`break`/`continue`、`out`/`out label`、`return`、`defer`、`try`/`catch`/`finally`/`throw`
- [x] 声明：`struct`、`class`（构造/析构/访问控制/单继承/接口）、`interface`、`enum`、类型别名
- [x] 泛型语法与 `where` 约束
- [x] `async`/`await`/`yield`、`Promise`
- [x] 字段 tag 与装饰器
- [x] 生成 AST
- [x] 单元测试（`compiler/parser/parser_test.go`）

**验收**：能解析 hello world、枚举/switch、类/接口、泛型、语法糖并打印 AST

---

## Phase 3：类型检查（最小 → 完整）（4-7 天）

- [x] 符号表与模块导入解析（相对路径、`lib/`、`std.*`、循环导入检测）
- [x] 基本类型检查、`auto` / `:=` 推导
- [x] 函数调用检查与重载决议
- [x] 真值规则（数值不可隐式转 `bool`；引用/指针/接口/`optional` 判空）
- [ ] 访问控制（`public`/`protected`/`private`）与 `struct`/`class`/`interface` 规则检查
- [x] `const` 不可修改、`#const` 不可重定义
- [x] 多返回值与解构 arity 检查
- [ ] 泛型实例化收集与约束检查（`Equatable`/`Comparable`/`Hashable`/`Numeric`）
- [x] 异步上下文检查（`await` 位置）
- [x] 语法糖脱糖（或与 Parser 协作完成 AST Lowering）

**验收**：类型错误、访问控制错误、约束不满足、非法 `await` 能报出

---

## Phase 4：LLVM IR 生成（6-9 天）

- [x] 接入 LLVM（或生成文本 IR）
- [x] 生成 `main` 函数（`void main()` / `i32 main()`）
- [x] 支持 `println`（调用运行时）
- [x] 支持整数、浮点、布尔、字符、字符串、枚举运算
- [x] 引用类型布局（引用计数头）与分配/释放
- [x] 容器基础支持（`array`、`vector`、`map`、`set`、`optional`）
- [x] 控制流（`if`、循环、`switch`、`break`/`continue`/`out`、`defer` 清理路径）
- [x] 函数调用、重载、类方法/虚派发/接口动态派发、构造/析构
- [x] 异常运行时接入（`try`/`catch`/`finally`/`throw`）
- [x] 链接生成单一独立可执行文件（静态并入运行时与用到的标准库，类似 Go 的 `go build` 产物，无额外运行时/动态库依赖）

**验收**：
```xmcpp
void main() {
    println("hello xmcpp");
}
```
能编译并运行，输出 `hello xmcpp`；生成的单个可执行文件拷贝到同平台其他目录/机器后可直接运行

---

## Phase 5：直接执行（2-3 天）

- [x] `xmcpp file.xmcpp` 直接运行
- [x] `xmcpp run file.xmcpp`
- [x] 临时文件或内存执行
- [x] 多入口规则（未指定且有多个 `main` 时报错）

**验收**：无需手动 build 即可运行

---

## Phase 6：扩展语法与运行时（持续）

按优先级逐步加入：

1. 更多控制流（for、while、switch、范围 for、`out`、块级 `break`）
2. 结构体、类（构造/析构/单继承）、接口多实现
3. `import` / `export` / 模块解析与多入口构建
4. 字符串方法、容器 API、`decimal`
5. 指针（Go 风格，无指针运算）与 `optional` / `unknown`
6. 错误处理完善（标准 `Error`、`FileError`、`[T, error]`、异常与 `defer` 交互）
7. 泛型约束与单态化（跨模块去重、`__FUNC__`/`__CLASS__`）
8. 反射、装饰器、字段 tag 与 `std.json`
9. 并发运行时（线程池 + 纤程 + `Promise`/`async`/`await`/`yield`）
10. 标准库（源码在 `langlib/`，全部用 xmcpp 实现：`std.io`、`std.console`、`std.fs`、`std.math`、`std.string`、`std.collections`、`std.env` 等）
11. REPL
12. 工具链完善（`--emit-llvm`、`--feature`、`-D`、`--warnings-as-errors`、`xmcpp.toml`）

---

## Phase 7：自举准备（远期）

- 用 xmcpp 重写部分编译器模块
- 实现自举

---

## 里程碑

| 里程碑 | 目标 | 预计时间 |
|--------|------|----------|
| M1 | Hello World 能运行 | 2-3 周 |
| M2 | 支持函数、变量、基本控制流、枚举/switch、语法糖 | +2 周 |
| M3 | 支持 import、多文件与多入口构建 | +2 周 |
| M4 | 支持类、结构体、接口、泛型基础 | +3 周 |
| M5 | 标准库、反射/装饰器/tag、编译开关完整支持 | +3 周 |
| M6 | 并发运行时与 Promise | +3 周 |
| M7 | 可用的 REPL 与工具链 | +2 周 |

---

## 开发建议

1. **先求跑通，再求完整**
2. 每个 Phase 都写测试（词法/语法/类型/端到端）
3. 尽早打通 LLVM 后端
4. 运行时先用最简单的 C 实现
5. 文档与代码同步更新；语法糖脱糖与 `language-spec.md` 保持一致
