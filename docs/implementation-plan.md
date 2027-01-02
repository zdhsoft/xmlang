# 实现计划

## 总体策略

第一版用 **Go** 实现一个最小可用编译器，能编译并运行简单程序。后续逐步完善，最终用 xmcpp 自举。语言规范见 `language-spec.md`，需求见 `requirements.md`，架构见 `architecture.md`，语法糖脱糖规则见 `syntactic-sugar.md`。

> 当前状态（2027-01-02）：Phase 0-5 已完成；Phase 6 的语言面、标准库、REPL、工具链已落地。并发模型对齐 Go 的 goroutine：`go` / `chan` / `select` 已实现，调度按 `GOMAXPROCS`、启动时只有主线程、额外线程按需创建。`string`、`buffer` 已作为与 `i32` 同类的内建基础类型落地：`string` 对齐 Node.js / V8（UTF-16 代码单元、Cons / Sliced 表示、`String` API），`buffer` 对齐 Node.js `Buffer`（视图布局、分配池、Buffer API）。
>
> 已实现并验证：真类型别名、`struct` 方法/构造/public/模板、`impl:` 接口、`init`、访问控制、`defer` LIFO、泛型单态化与 `where` 约束、`__LINE__`/`__FUNC__`/`__CLASS__`/`__FILE__`、`optional<struct>` 可选链、反射与字段 tag、`std.fs`/`std.math`/`std.string`/`std.collections`/`std.json`（含 `omitempty`）、`FileError`、`xmcpp.toml`、内建 `string` / `buffer`、`go` / `chan` / `select`。
>
> 尚未完成、不计入 Phase 6 收口：完整 G-M-P（可增长栈、`sysmon`、netpoller、约 10 ms 抢占）、`std.http`（v0.2 可选）、`std.sync`、Phase 7 自举。

---

## Phase 0：项目初始化（1-2 天）

- [x] 创建 Go 模块
- [x] 建立目录结构（`compiler/` 下 `cmd`、`ast`、`lexer`、`preprocess`、`parser`、`desugar`、`checker`、`monomorph`、`codegen`、`runtime`、`loader`、`driver`、`diag`、`types`；`langlib/`；`examples/`；`tests/`）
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
- [x] 变量声明（`auto`、`const`、解构 `auto [a, b]` / `auto {x, y}`；不支持 `:=`）
- [x] 语句：`if`/`else`、`while`、`do-while`、传统 `for`、范围 `for`、`switch`、`break`/`continue`、`out`/`out label`、`return`、`defer`、`try`/`catch`/`finally`/`throw`
- [x] 声明：`struct`、`class`（构造/析构/访问控制/单继承/`impl:` 接口）、`interface`、`enum`、类型别名、`init` 块、`struct` 方法与构造
- [x] 类外成员定义：`ReturnType Class::method(...)`、`Class::Class(...)`、`Class::~Class()`、`ReturnType Class::operator+(...)`
- [x] 泛型语法与 `where` 约束
- [x] `go`/`chan`/`select`、`make`/`close`
- [x] 字段 tag 与装饰器
- [x] 生成 AST
- [x] 单元测试（`compiler/parser/parser_test.go`）

**验收**：能解析 hello world、枚举/switch、类/接口、泛型、语法糖并打印 AST

---

## Phase 3：类型检查（最小 → 完整）（4-7 天）

- [x] 符号表与模块导入解析（相对路径、`lib/`、`std.*`、循环导入检测）
- [x] 基本类型检查、`auto` 推导（`:=` 不支持）
- [x] 函数调用检查与重载决议
- [x] 真值规则（数值不可隐式转 `bool`；引用/指针/接口/`optional` 判空）
- [x] 访问控制（`public`/`protected`/`private`）与 `struct`/`class`/`interface` 规则检查
  - `struct` 允许 public 方法/构造/`init`，拒绝访问标签、析构、派生和 `impl:`；方法非虚
  - `class` 单继承；接口只通过 `impl:` 实现，并按完整签名检查方法
  - 派生类继承基类已实现的接口；`error` 必须 `impl: error`
  - `interface` 不能声明字段/构造/析构/方法体
- [x] `const` 不可修改、`#const` 不可重定义
- [x] 多返回值与解构 arity 检查
- [x] 泛型实例化收集与约束检查（`Equatable`/`Comparable`/`Hashable`/`Numeric`）
  - 泛型函数/类按调用点单态化；`Box<i32>(7)` / `Box<i32>{7}` 可构造
  - `Comparable` 不含 `bool`（`bool` 仅满足 `Equatable`/`Hashable`）
- [ ] 并发检查（`go` 调用、channel 收发、`select` case）
- [x] 语法糖脱糖（或与 Parser 协作完成 AST Lowering）
- [x] 类外成员实现检查（须与类声明同文件、匹配类内声明签名与 `const`、禁止重复定义；`compiler/checker/checker_test.go`）
- [x] 审核修复：显式 `unknown` 保持声明类型；`as` 可作成员方法名；`break label;` 按规范报错并提示使用 `out label;`；移除规范未定义的泛型 `int`/`uint` 并给出固定宽度类型提示

**验收**：类型错误、访问控制错误、约束不满足、非法 channel/`select` 用法能报出

---

## Phase 4：LLVM IR 生成（6-9 天）

- [x] 接入 LLVM（或生成文本 IR）
- [x] 生成 `main` 函数（`void main()` / `i32 main()`）
- [x] 支持 `println`（调用运行时）
- [x] 支持整数、浮点、布尔、字符、字符串、枚举运算
- [x] 引用类型布局（引用计数头）与分配/释放
- [x] 容器基础支持（`array`、`vector`、`map`、`set`、`optional`；含默认构造为空容器、`map` 新键下标赋值插入、`map` 范围遍历条目、`set` 去重与 `contains`）
- [x] 控制流（`if`、循环、`switch`、`break`/`continue`/`out`；`if/else` 与 `try/catch/finally` 分支不截获块级 `break`/`out`）
- [x] `defer` 清理路径（块退出 / `return` / `break` / `continue` / `out` / 异常路径按 LIFO 顺序执行）
- [x] 函数调用、重载、类方法/虚派发/接口动态派发、构造/析构（含类外成员实现）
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

- [x] 1. 更多控制流（`for`、`while`、`switch`、范围 `for`、`out`、块级 `break`）；已用统一 `ctrlScope` 区分 block/loop/loop_body/switch
- [x] 2. 结构体、类（构造/析构/单继承）、接口多实现；补充类外成员函数/构造/析构/运算符重载实现
  - `struct` 可有 public 方法/构造/`init`；接口通过 `impl:` 实现
- [x] 3. `import` / `export` / 模块解析与多入口构建（`checkMain` 检测多 `main`；`build` 支持逐文件构建）
- [x] 4. 字符串方法、容器 API 与 `decimal`：`decimal` 运行时与 `decimal a = 1.5;`、`decimal` 算术已可用（原 codegen 浮点字面量误把 `double` 转 `ptr` 的缺陷已修复）
- [x] 4b. 按 Node.js / V8 实现 `string`：UTF-16 代码单元、V8 表示形式、完整 `String` API
- [x] 4c. 按 Node.js `Buffer` 实现内建 `buffer`：视图布局、分配池、完整 Buffer API
- [x] 5. 指针（Go 风格，无指针运算）与 `optional` / `unknown`：指针与 `unknown.is<T>()` / `unknown.as<T>()` / `unknown.to_string()`、`if (auto x = opt)`、`optional<struct>?.field` 与 `??` 组合已可用
- [x] 6. 错误处理完善（标准 `Error`、`IoError`、`FileError`；`[T, error]`；异常路径执行 `defer`）
- [x] 7. 泛型约束与单态化（跨模块实例化、`__FUNC__`/`__CLASS__` 含具体类型实参）
- [x] 8. 反射、装饰器、字段 tag 与 `std.json`：运行时 TypeInfo/FieldInfo/MethodInfo，`to_json`/`from_json<T>` 按 `json` tag 工作
- [x] 9. `go` / `chan` / `select`：已实现 channel 与 `select`，并去掉 `async` / `await` / `Promise` / `yield`。调度按 `GOMAXPROCS`、启动时只有主线程、额外线程按需创建、channel 操作会 park。完整 G-M-P（可增长栈、`sysmon`、netpoller、约 10 ms 抢占）仍待补齐
- [x] 10. 标准库（源码在 `langlib/`，全部用 xmcpp 实现）：`std.io`、`std.console`、`std.env`、`std.error`、`std.fs`、`std.math`、`std.string`、`std.collections`、`std.json` 及 `langlib/internal/*`
  - `std.json` 已支持 `to_json` / `from_json<T>`、`json:"-"`、`omitempty`、`vector`/`array` 以及 class 反序列化
  - `std.http` 为 v0.2 可选规划，尚未实现
- [x] 11. REPL（`xmcpp repl` 或 TTY 下直接运行 `xmcpp`）：交互式读取-求值-打印、表达式自动打印（字符串带引号转义、枚举按成员名）、多行续行 `NeedsMore`、状态持久化与静音重放、声明/函数/类外成员/运算符重载重定义、单行多声明拆分、容器与解构状态保持、`unknown` 动态检查、`lambda` 闭包、模块导入去重、错误恢复与 `.help`/`.exit`/`.quit`/`.clear`/`.vars`/`.funcs`/`.src` 元命令；测试见 `compiler/repl/repl_test.go`
- [x] 12. 工具链完善：`--emit-llvm`、`--feature`、`-D`、`--warnings-as-errors`、`run`/`build`/`check`、`xmcpp.toml`（`[project].entry` 与 `[[targets]]`；命令行入口覆盖配置；无参数时若存在配置则按配置运行，否则在 TTY 下进入 REPL）

### 审核与修复记录

- **REPL 会话与重放**：
  - 修复多轮重放时已提交语句和全局初始化重复打印输出：在 `runtime.c` 增加 `xm_repl_muted` 静音开关与 `xm_repl_mute_guard()`（全局初始化守卫），对输出函数与 `runtime_write` 统一短路；`eval.go` 在 `buildSynthetic` 中插入 guard 全局变量并在 `main` 中先 `xm_repl_set_mute(1)` 重放语句、再 `xm_repl_set_mute(0)` 执行当前轮。
  - 修复 `const [a, b] = [3, 4]` / `const {x, y} = Point{1, 2}` 解构声明解析失败：`parser/stmt.go` 的 `looksLikeDestructureFrom` 与 `looksLikeObjectDestructureFrom` 传入 `p.pos+1`（原为常量 `1`）；`repl/classify.go` 对 `const [`/`const {` 走 probe 求值。
  - 修复解构声明的变量无法在后续回合访问：`eval.go` 将解构变量提升为全局声明并在 main 中改写为解构赋值，`rewriteDestructureAssign` 处理 `auto/const`、位置与对象解构。
  - 修复类外成员方法/运算符重载重定义报 `redefinition of "Class::method"`：`funcKey` 纳入 `Receiver::Member(params...)` 与 `operator<op>`；`handleDecl`/`registerDeclMeta` 允许替换类外成员 chunk。
  - 修复同一行多声明（如 `i32 f() {} i32 g() {}`）重定义其一时丢失兄弟声明：新增 `splitDeclSources` 按词法偏移拆分并逐个提交。
  - 修复 `unknown.as<T>()` 在 codegen 中重复定义 SSA 临时寄存器导致 clang 报 `multiple definition of local value`：`emitAsCheck` 改为互斥分支。
  - 修复连续 `print()` 输出报 `uncaught exception: write failed`（隐式 `this` 被当作临时对象释放导致单例 `stdout_stream` 悬挂）：`emitMethodCall` 对隐式 `this` 不加入释放列表。
  - 修复前向声明的成员函数/运算符在 IR 中生成非法符号（如 `@operator+`）：`funcName` 始终对接收者方法/运算符做名称修饰。
  - 修复类静态字段初始化表达式未被求值（`C::total` 恒为 0）：`VarInfo` 增加 `Init ast.Expr` 保存静态字段初始化器并在 `emitGlobalInitAssign` 求值。
  - 修复未初始化的定长数组 `array<i32, 3> a;` 运行报 `nil array`：`defaultContainer` 增加 `KindArray` 默认分配。
  - 修复类默认字段初始化（`i32 x = 3;`）在无显式构造函数或隐式构造函数路径下不生效：抽取 `emitFieldDefaults` 并在 `emitCtorPrologue`、`emitImplicitCtorCall`、`emitCtorInvoke`、结构体/类聚合字面量路径统一调用。
  - 修复全局变量与块内同名局部变量遮蔽错误（`i32 x = 1; { auto x = 2; }` 后全局 `x` 被污染）：`lookupVar` 仅使用与 `VarInfo` 精确绑定的 slot，禁止对全局/静态/已声明变量回落按名匹配；`ensureDestSlot` 使用 `lookupSlot`。
- **控制流**：修复循环体 `{}` 拦截 `break` 导致死循环、`if/else` 与分支块截获块级 `break`/`out`、`switch` 分支 `break` 未被 checker 放行的问题；`break` 仅跳最近可跳出结构，`out` 退出最近 `{}` 块（循环体中仅结束本次迭代）。
- **逻辑运算**：修复 `&&`/`||` 短路求值在汇合块无条件覆盖结果（`true && true` 错算为 `false`、`false || false` 错算为 `true`）：`emitShortCircuit` 拆出 `and_false`/`or_true` 分支并正确标记 `terminated` 后再汇合加载结果。
- **容器**：修复 `map[k] = v` 对新键解引用空指针崩溃、`for (auto e : map)` 缺少 `{key,value}` 条目结构、`set` 元素槽宽（8 字节）与运行时 `key_cmp` 不一致导致去重/`contains` 失效。
- **语义/类型**：修复默认构造的 `vector`/`map`/`set` 被设为 null、显式 `unknown` 被初始值类型覆盖、`if (auto x = opt)` 条件变量槽类型错误、缺失 `xm_box_as_*` 声明、`as` 不能作为成员方法名。
- **类外成员实现**：解析与检查支持 `Class::member` 形式（含构造/析构/运算符重载），统一绑定到类内声明参与方法检查与代码生成；修复析构函数类型描述符符号缺少 `@` 的问题。
- **Phase 0-6 审核**：标准库、反射 JSON、泛型嵌套实例化、结构体默认初始化、`unknown` 装箱与 `to_string`、LLVM 类型名按 TypeID 去重、`xmcpp.toml` 入口解析已落地；示例与 `compiler/driver` 端到端测试覆盖上述路径。
- **审核修复（2027-01-01）**：async `throw` 转为 rejected Promise；`Promise.reject` 装箱；补齐 `then`/`catch`/`all`；`void main()` 允许 `await`/`yield`；`FieldInfo.tag()` 返回完整 tag，`omitempty` 生效；`info.method()` 可查找；`from_json<class>` 通过 `TypeInfo.create()` 构造对象；JSON 数组可编解码；Comparable 按 `<`/`>` 检查并在实例化后复查泛型体；`File` 析构关闭与读错误上报。
- **并发改版（2027-01-01）**：语言设计改为完全对齐 Go goroutine。文档、语法糖与示例已去掉 `async`/`await`/`Promise`，改为 `go`/`chan`/`select`。调度与初始线程按 Go：G-M-P、`GOMAXPROCS`、启动时只有主线程、额外线程按需创建。旧实现（async 包装、Promise、按槽位限制的 OS 线程）不再作为目标模型。
- **字符串改版（2027-01-02）**：`string` 定为与 `i32` 同类的内建基础类型。文档、示例、编译器与运行时已按 Node.js / V8 对齐：UTF-16 代码单元、Cons / Sliced 等表示、`snake_case` 的 `String` API。
- **Buffer 改版（2027-01-02）**：`buffer` 定为与 `i32` 同类的内建基础类型。文档、示例、编译器与运行时已按 Node.js `Buffer` 对齐：视图布局、分配池、`snake_case` 的 Buffer API。
- **编译器落地（2027-01-02）**：编译器与运行时已实现 `go` / `chan` / `select`、Node.js / V8 `string`、Node.js `Buffer` 风格 `buffer`，并移除语言面的 `async` / `await` / `Promise` / `yield`。示例与端到端测试已覆盖上述路径。
- **仍开放**：完整 G-M-P 调度细节、`std.http`（v0.2 可选）、`std.sync`、Phase 7 自举。

---

## 语法补充（已落地）

文档与编译器已按 2027-01-01 语法补充对齐；审核后补齐的口径见下列检查项。

### 文档

- [x] `language-spec.md`：真别名、`struct` 新规则、`impl:`、接口契约检查与接口类型变量/参数/返回值/字段、`init`、关键字 `impl`/`init`
- [x] `requirements.md`、`language-overview.md`、`syntactic-sugar.md`、`architecture.md`、`README.md`
- [x] 审核口径：`error` 必须 `impl: error`；派生类继承基类接口；接口方法按完整签名匹配；`struct` 声明构造函数后不再使用聚合初始化；通过接口类型调用转到实现类方法

### 编译器

- [x] 词法：增加关键字 `impl`、`init`
- [x] 语法：解析 `type Name = T`、`class Name : Base` / `class Name impl: I` / `class Name : Base impl: I1, I2`、`struct`/`class` 体内 `init { ... }`、`struct` 方法与构造
- [x] 明确拒绝旧接口写法：`class Circle : Drawable`、`class Circle : Base, Drawable`
- [x] 类型检查：别名与底层类型等同；`struct` 成员全 public、禁止访问标签、方法非虚、禁止派生和 `impl:`；`class` 单继承 + `impl:` 必须实现全部接口方法；接口无方法体；接口类型可用于变量、参数、返回值和字段；`error` 必须 `impl: error`
- [x] 构造顺序：基类构造 → 字段初始化/初始化列表 → `init` 块（声明顺序）→ 构造函数体；无构造函数的 `struct` 聚合初始化后也执行 `init`
- [x] 代码生成：`struct` 方法静态派发；`init` 插入构造路径；别名不生成新类型
- [x] 更新 `langlib/std/error.xmcpp` 等为 `class Error impl: error`
- [x] 更新 parser/checker 测试与 VS Code 关键字/内置说明

**验收**：
- `type UserId = i64; UserId x = 1; i64 y = x;` 通过，且重载不把 `UserId` 当成新类型
- `struct Point { f64 x; f64 y; f64 length_sq() const { return x * x + y * y; } };` 可调用方法
- `class Child : Base impl: IColor, ICapture {}` 可解析和检查；缺接口方法报错；`class Child : IColor` 报错
- `Drawable d = Circle{2.0}; void render(Drawable d);` 可通过类型检查并调用接口方法
- 带 `init` 的 `class`/`struct` 在构造函数体之前执行 `init`

---

## Phase 7：自举准备（远期）

- [ ] 用 xmcpp 重写部分编译器模块
- [ ] 实现自举

---

## 后续待办

按优先级：

1. 补齐完整 G-M-P：可增长栈、`sysmon`、netpoller、约 10 ms 抢占
2. `std.http`（v0.2 可选）、`std.sync`
3. Phase 7 自举

---

## 里程碑

| 里程碑 | 目标 | 状态 |
|--------|------|------|
| M1 | Hello World 能运行 | 已完成 |
| M2 | 支持函数、变量、基本控制流、枚举/switch、语法糖 | 已完成 |
| M3 | 支持 import、多文件与多入口构建 | 已完成 |
| M4 | 支持类、结构体、接口、泛型基础；含真别名、`impl:`、`struct` 方法与 `init` | 已完成 |
| M5 | 标准库、反射/装饰器/tag、编译开关完整支持 | 已完成（`std.http` 除外） |
| M6 | goroutine 并发运行时 | 文档已对齐 Go 的调度与初始线程；编译器与运行时待实现 |
| M6b | Node.js / V8 风格 `string` | 文档与示例已对齐；编译器与运行时待实现 |
| M6c | Node.js `Buffer` 风格 `buffer` | 文档与示例已对齐；编译器与运行时待实现 |
| M7 | 可用的 REPL 与工具链 | 已完成 |

---

## 开发建议

1. **先求跑通，再求完整**
2. 每个 Phase 都写测试（词法/语法/类型/端到端）
3. 尽早打通 LLVM 后端
4. 运行时先用最简单的 C 实现
5. 文档与代码同步更新；语法糖脱糖与 `language-spec.md` 保持一致
