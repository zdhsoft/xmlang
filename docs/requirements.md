# xmcpp 需求文档（审核完善版）

**版本**：v0.2  
**日期**：2026-12-29  
**定位**：一种现代、无头文件、无宏的 C++ 方言，直接生成 LLVM IR。

---

## 1. 设计目标

- 无头文件，仅使用 `import` / `export`
- 无预处理器宏，条件编译通过编译选项控制
- 基础数据结构内建
- 简化泛型（非完整 C++ 模板）
- 语法糖尽量向 C++ 靠拢
- 直接生成 LLVM IR
- 全堆分配 + 引用计数
- 纤程并发（Go 调度理念 + Node.js Promise 风格）
- 优先简单、可预测、易于实现

---

## 2. 模块系统

参考 Node.js 的导入风格，并支持别名。

### 2.1 基本导入

```xmcpp
import math;
import std.io;
import "./utils";
import "path/to/module";
```

- 可使用模块名或路径
- 无 `#include`
- 禁止循环导入

### 2.2 别名导入（解决重名）

```xmcpp
import math as m;
import std.io as io;
import "./string_utils" as str;
import "vendor/json" as json;
```

- `as` 后面是本地别名
- 同一文件中可用不同别名导入多个可能重名的模块
- 使用时通过别名访问：

```xmcpp
import math as m;
import mymath as mm;

auto x = m.add(1, 2);
auto y = mm.add(1, 2);
```

### 2.3 选择性导入

```xmcpp
import { add, sub } from math;
import { add as addNum } from math;
import { readFile } from std.fs;
```

- 可只导入需要的符号
- 支持对单个符号起别名
- 减少命名冲突

### 2.4 导出

```xmcpp
export int add(int a, int b) { ... }
export class User { ... }
export { add, sub };
```

- `export` 标记对外可见项
- 未 export 的内容仅模块内可见

### 2.5 查找规则

- 相对路径（`./`、`../`）
- 模块名（在搜索路径中查找）
- 标准库（`std.xxx`）
- 编译选项可追加搜索路径

### 2.6 规则总结

- 风格接近 Node.js 的 `import ... as ...` 和 `import { ... } from ...`
- 别名是解决重名的主要手段
- 同一模块可被多次导入（用不同别名）
- 循环导入编译报错

---

## 3. 内建类型

| 类型 | 说明 |
|------|------|
| `bool` | 布尔 |
| `i8` / `i16` / `i32` / `i64` / `i128` | 有符号整数（默认 `i32`） |
| `u8` / `u16` / `u32` / `u64` / `u128` | 无符号整数 |
| `byte` | 8 位无符号字节 |
| `char` | 32 位 Unicode 码点 |
| `f64` | 64 位浮点数（仅此一种） |
| `decimal` | 高精度十进制数 |
| `string` | UTF-8 字符串（不可变 + Copy-on-Write） |
| `array<T, N>` | 静态数组 |
| `vector<T>` | 动态数组 |
| `map<K, V>` | 哈希映射 |
| `set<T>` | 哈希集合 |
| `optional<T>` | 可选值 |
| `unknown` | 动态类型 |
| `error` | 内建错误接口 |
| `nil` | 空引用 |
| **`enum`** | **新增：枚举类型** |

### 3.1 字符串

- 不可变，Copy-on-Write
- 支持模板字符串 `` `Hello ${name}` ``
- **补充**：内建常用方法（`length`、`substring`、`contains`、`split`、`trim` 等）
- 可安全跨纤程共享

### 3.2 数组与集合

- 静态数组 `array<T, N>`
- 动态数组 `vector<T>`
- **补充**：`map` 和 `set` 的基本操作（插入、查找、删除、遍历）
- 遍历统一使用 C++ 风格 `for (auto x : container)`

### 3.3 枚举（不可变 + 可遍历）

枚举值在定义后不可修改。

```xmcpp
enum Color {
    Red,
    Green,
    Blue
};

enum Status : int {
    Ok = 0,
    NotFound = 404,
    Error = 500
};
```

#### 作为函数参数

枚举类型可以直接作为函数参数和返回值。

```xmcpp
void set_color(Color c) {
    if (c == Color.Red) {
        println("red");
    }
}

Status check(int code) {
    if (code == 0) return Status.Ok;
    return Status.Error;
}

void process(Color c, Status s) {
    println(c.name());
    println(s.name());
}

void main() {
    set_color(Color.Blue);
    auto st = check(0);
    process(Color.Green, Status.Ok);
}
```

#### 规则

- 函数参数类型可以是任意枚举
- 返回值类型也可以是枚举
- 调用时必须传入对应枚举类型的值（或可转换的值）
- 支持重载时按枚举类型区分
- 与普通类型参数行为一致（传值）

```xmcpp
Color c = Color.Red;
if (c == Color.Green) { ... }

Status s = Status.NotFound;
int code = int(s);          // 404
```

#### 遍历枚举

```xmcpp
for (auto c : Color) {
    println(c);             // 依次输出 Red, Green, Blue
}

for (auto s : Status) {
    println(s);             // Ok, NotFound, Error
    println(int(s));
}
```

#### 规则

- 枚举成员是编译期常量，不可赋值修改
- 支持指定底层类型和显式值
- 支持 `for (auto x : EnumName)` 遍历所有成员
- 可通过 `int(enum_value)` 转换为底层整数
- 可通过反射获取枚举信息

### 3.4 常量（不可修改）

```xmcpp
const int MAX_SIZE = 100;
const string APP_NAME = "xmcpp";
const f64 PI = 3.141592653589793;

const Color DEFAULT_COLOR = Color.Blue;
```

#### 规则

- `const` 定义的值不可修改
- 必须在定义时初始化
- 可用于局部、全局、类成员
- 编译器可将其视为编译期常量（在可能的情况下）
- 尝试修改 `const` 变量 → 编译错误

#### 导出

```xmcpp
export enum Color {
    Red,
    Green,
    Blue
};

export const int MAX_SIZE = 100;
export const string APP_NAME = "xmcpp";
```

- 枚举和常量都可以用 `export` 导出
- 其他模块导入后可直接使用

#### 获取名称

```xmcpp
Color c = Color.Red;

string enum_name = c.name();           // "Red"
string type_name = Color.name();       // "Color"

const int MAX_SIZE = 100;
string const_name = nameof(MAX_SIZE);  // "MAX_SIZE"
```

也可通过反射获取：

```xmcpp
auto info = reflect(Color);
println(info.name());                  // "Color"

for (auto member : info.members()) {
    println(member.name());            // "Red", "Green", "Blue"
    println(member.value());
}

auto cinfo = reflect(MAX_SIZE);
println(cinfo.name());                 // "MAX_SIZE"
```

#### 规则补充

- `export enum` / `export const` 可被其他模块导入
- 枚举值支持 `.name()` 获取成员名称
- 枚举类型支持 `.name()` 获取类型名称
- 常量可通过 `nameof(常量)` 或反射获取名称
- 名称信息由编译器生成，运行时可用

#### 与 #const 的区别

| | `#const` | `const` |
|--|----------|---------|
| 用途 | 编译开关 | 语言级常量 |
| 阶段 | 预处理 | 类型系统 |
| 能否参与普通表达式 | 否 | 是 |

| | `#const` | `const` |
|--|----------|---------|
| 用途 | 编译开关 | 语言级常量 |
| 作用域 | 预处理阶段 | 类型系统内 |
| 可用于代码逻辑 | 仅条件编译 | 正常表达式 |

---

## 4. 内存模型

- 所有用户数据在堆上（包括局部变量）
- 引用计数管理引用类型（智能指针风格）
- 线程本地分配（参考 tcmalloc）
- 函数参数一律传值
- **补充**：引用计数不自动处理循环引用（v0.2 明确为已知限制，后续可加弱引用或周期检测）
- **补充**：对象销毁时调用析构逻辑（`defer` 或类的清理方法）

---

## 5. 指针（Go 风格）

- 支持 `T*`、`&`、`*`、`->`
- 可为 `nil`
- 不支持指针运算
- 与引用类型共存

---

## 6. 类与结构体

### struct
- 只有数据成员，无成员函数
- 全部 public

### class
- 数据成员 + 成员函数
- `public` / `protected` / `private`
- 所有成员函数默认虚函数
- 默认 `private`
- **补充**：支持构造函数
- **补充**：支持析构逻辑（对象引用计数归零时调用）

### 接口
- `interface` 只声明方法
- 类通过继承实现
- 可实现多个接口
- **补充**：接口变量持有具体对象的引用

### 继承
- **补充**：支持单继承（class 继承 class）
- 多继承仅限接口

---

## 7. 函数与控制流

- C++ 风格定义：`int add(int a, int b)`
- 参数重载
- 可变参数 `...args`（收集为 `vector`）
- lambda
- 函数引用与成员函数引用
- 运算符重载
- `defer`（LIFO，异常时也执行）
- **补充**：`switch` 语句（支持枚举和整数）
- **补充**：范围 `for` 与传统 `for`

---

## 8. 泛型

- 简化泛型 + 约束
- 无 SFINAE
- 约束语法示例：
  ```xmcpp
  T max<T>(T a, T b) where T: Comparable { ... }
  ```

### 8.1 实例化与导出（重要）

导出的模板函数按**实际使用的类型参数**生成代码：

```xmcpp
export T process<T>(T value) {
    return value;
}
```

- 如果程序中出现 `process<i32>`，则生成并导出 `process` 的 i32 版本
- 如果程序中出现 `process<i64>`，则生成并导出 `process` 的 i64 版本
- **同一类型参数组合只生成一份代码**（全局去重）
- 未使用的类型参数不生成代码
- 生成的具体版本可以像普通函数一样被其他模块导入使用

#### 规则

- 编译器负责收集所有使用点，进行单态化（monomorphization）
- 相同 `函数 + 类型参数` 的组合在最终二进制中只存在一份
- 跨模块使用时也保证去重（由链接或编译器统一处理）
- 导出符号包含类型信息，以便正确链接

---

## 9. 并发模型

- 只有纤程
- 工作线程数 = CPU 核心数
- 同时运行纤程数 ≤ 核心数
- `async` / `await` / `Promise`
- **补充**：纤程间通信建议优先使用 `Promise` 或共享引用类型
- **补充**：v0.2 不强制提供 channel，可作为后续扩展

---

## 10. 错误处理

- 内建 `error` 接口（`code()` + `message()`）
- `try` / `catch` / `throw`
- `catch (...)`
- 异常时 `defer` 仍执行
- **补充**：也允许函数返回 `error` 或 `optional` 表示失败（两种风格并存）

---

## 11. 反射

- `reflect` 获取类型与成员信息
- 读写字段、调用方法
- 读取装饰器与 tag
- 编译器生成反射数据
- **补充**：反射访问 private 成员是允许的（用于序列化等）

---

## 12. 装饰器与 Tag

- 装饰器：`@name` / `@name(args)`
- Go 风格字段 tag：`` `json:"name"` ``
- 均可通过反射读取

---

## 13. 类型转换

- Go 风格：`T(value)`
- 显式转换
- 支持数值、字符串与数字、`unknown`

---

## 14. 编译开关（#define 与 def 文件）

支持用于编译开关的 `#define`，并可通过专门的 **def 文件**集中管理。

### 14.1 在代码中定义

```xmcpp
#define DEBUG
#define VERSION 1
#define MAX_SIZE 1024
```

- 可以在任意源文件中使用 `#define`
- **允许重复定义**，后出现的定义覆盖前面的定义
- 仅支持简单标识符或整数常量
- 不支持带参数的宏，不支持文本替换

### 14.2 def 定义文件

专门用于集中存放编译开关的文件，建议扩展名为 `.def`。

**config.def**
```
#define DEBUG
#define VERSION 2
#define ENABLE_LOG
```

在源文件中通过 `#import` 引入：

```xmcpp
#import "config.def"

#ifdef DEBUG
    println("debug");
#endif

#if VERSION >= 2
    println("version 2");
#endif
```

### 14.3 #import 规则

- `#import "file.def"` 引入定义文件
- 只处理文件中的 `#define`（以及其他条件编译指令）
- 可以多次 `#import` 同一文件（效果以最后一次为准）
- 查找路径：当前目录、编译选项指定的搜索路径
- `#import` 只用于 def 文件，不用于普通源码

### 14.4 覆盖顺序

定义生效顺序（后者覆盖前者）：

1. 编译命令行传入的 `-D` 选项
2. `#import` 引入的 def 文件（按出现顺序）
3. 源文件中后续的 `#define`

### 14.5 条件编译指令

支持：

- `#ifdef` / `#ifndef`
- `#if` / `#elif` / `#else` / `#endif`

条件为假的代码在编译期丢弃。

### 14.7 #const（唯一且不可覆盖）

`#const` 用于定义**不可覆盖**的编译期常量。

```xmcpp
#const MAX_CONNECTION 100
#const APP_NAME "xmcpp"
```

#### 规则

- `#const` 定义的标识符**只能出现一次**
- 后续再次 `#define` 或 `#const` 同名标识符 → **编译错误**
- 优先级高于普通 `#define`
- 适合定义真正固定的配置（版本上限、协议常量等）

### 14.8 系统级定义（不可修改）

编译器提供一批**系统级预定义**，用户代码无法覆盖。

| 名称 | 含义 | 示例 |
|------|------|------|
| `__XMCPP__` | 标识是 xmcpp 编译器 | 始终定义 |
| `__VERSION__` | 编译器版本 | `100`（表示 1.0.0） |
| `__DEBUG__` | 是否调试构建 | 调试模式时定义 |
| `__PLATFORM__` | 目标平台 | `"linux"` / `"windows"` 等 |
| `__ARCH__` | 目标架构 | `"x86_64"` / `"aarch64"` 等 |

#### 规则

- 系统级定义由编译器注入
- 用户不能用 `#define` 或 `#const` 修改它们
- 尝试覆盖 → 编译错误
- 可在条件编译中使用：

```xmcpp
#ifdef __DEBUG__
    println("debug build");
#endif

#if __VERSION__ >= 100
    // ...
#endif
```

### 14.10 编译期特殊值

以下标识符在编译时被替换为当前上下文的对应值：

| 标识符 | 替换为 | 类型 |
|--------|--------|------|
| `__LINE__` | 当前源文件行号 | `int` |
| `__FUNC__` | 当前函数名（模板带具体类型参数） | `string` |
| `__CLASS__` | 当前类名（模板带具体类型参数） | `string` |
| `__FILE__` | 当前源文件名 | `string` |

#### 普通函数

```xmcpp
void foo() {
    println(__FUNC__);     // "foo"
    println(__LINE__);
    println(__FILE__);
}
```

#### 模板函数（带具体类型）

```xmcpp
T process<T>(T value) {
    println(__FUNC__);     // 调用 process<i32> 时为 "process<i32>"
                           // 调用 process<string> 时为 "process<string>"
    return value;
}

void main() {
    process<i32>(42);      // 输出 "process<i32>"
    process<string>("hi"); // 输出 "process<string>"
}
```

#### 模板类

```xmcpp
class Box<T> {
    void show() {
        println(__CLASS__);  // Box<i32> 实例中为 "Box<i32>"
        println(__FUNC__);   // "show"
    }
};

void main() {
    auto b = Box<i32>();
    b.show();                // __CLASS__ → "Box<i32>"
}
```

#### 规则

- 普通函数：`__FUNC__` 为函数名
- 模板函数：`__FUNC__` 为 `函数名<实际类型参数>`，例如 `process<i32>`、`max<i32, i64>`
- 模板类：`__CLASS__` 为 `类名<实际类型参数>`，例如 `Box<i32>`、`Map<string, int>`
- 多个类型参数按声明顺序排列，用逗号分隔
- 这些值在**实例化后**确定，每个具体类型组合有自己的值
- 不能被 `#define` 或 `#const` 覆盖
- `__CLASS__` 在非成员函数中为空字符串 `""`

### 14.11 定义优先级总结

从高到低（高优先级不可被低优先级覆盖）：

1. **系统级定义**（最高，不可改）
2. **`#const`**（唯一，不可覆盖）
3. **命令行 `-D`**
4. **`#import` 的 def 文件**
5. **源文件中的 `#define`**（最低，可被后面的定义覆盖）

---

## 15. 标准库轮廓（新增）

建议内建或标准库提供：

- `std.io`：打印、基本输入输出
- `std.fs`：文件操作
- `std.math`：常用数学函数
- `std.string`：字符串工具（若未全部内建）
- `std.collections`：额外集合算法
- `std.json`：基于反射的 JSON 序列化（可选）

---

## 16. 工程结构与入口

### 16.1 目录结构

```
project/
├── src/            # 源代码
├── lib/            # 第三方包 / 依赖
├── dist/           # 编译输出
├── config.def      # 可选：编译开关定义
└── xmcpp.toml      # 可选：工程配置文件
```

- `src/`：存放项目源码（`.xmcpp` 文件）
- `lib/`：存放第三方库或本地依赖包
- `dist/`：编译生成的可执行文件、中间文件等
- 其他目录可按需扩展

### 16.2 程序入口

- 程序从 `main` 函数开始执行
- `main` 签名建议为：
  ```xmcpp
  void main() { ... }
  // 或
  int main() { ... }
  ```

### 16.3 多个 main 的处理

`src/` 下允许多个文件都包含 `main` 函数，但**编译或运行时必须指定其中一个**作为入口。

```bash
# 指定入口文件
xmcpp run src/app.xmcpp
xmcpp build src/server.xmcpp

# 或在配置中指定默认入口
# xmcpp.toml
[project]
entry = "src/app.xmcpp"
```

#### 规则

- 未指定入口时，如果存在多个 `main` → 编译/运行报错
- 只存在一个 `main` 时，可自动使用
- 指定入口后，其他文件中的 `main` 被忽略（不参与链接）
- 入口文件中的 `main` 作为程序启动点

### 16.4 lib 目录

- 存放第三方包或本地共享库
- 可通过 `import` 引用 `lib/` 下的模块
- 编译时自动把 `lib/` 加入模块搜索路径
- 第三方包建议也遵循相同的模块规则

### 16.5 一次编译多个入口

一次编译可以指定多个 `main`，分别生成对应的可执行文件。

#### 命令行方式

```bash
# 指定多个入口，分别输出
xmcpp build src/app.xmcpp src/server.xmcpp src/tool.xmcpp

# 指定输出目录（默认 dist/）
xmcpp build src/app.xmcpp src/server.xmcpp -o dist/
```

生成结果：

```
dist/
├── app
├── server
└── tool
```

#### 配置文件方式

```toml
# xmcpp.toml
[project]
name = "myproject"

[[targets]]
entry = "src/app.xmcpp"
output = "dist/app"

[[targets]]
entry = "src/server.xmcpp"
output = "dist/server"

[[targets]]
entry = "src/tool.xmcpp"
output = "dist/tool"
```

#### 规则

- 每个入口文件必须包含一个 `main`
- 一次编译可包含多个入口，互不影响
- 每个入口生成一个独立的可执行文件
- 未在本次编译中指定的 `main` 不参与链接
- 共享代码（被多个入口 import 的模块）只编译一次，分别链接进各个可执行文件
- 输出文件名默认取入口文件名（去掉扩展名），也可手动指定
- 所有输出默认放在 `dist/` 目录下

#### 示例

```bash
# 编译两个程序
xmcpp build src/client.xmcpp src/server.xmcpp

# 结果
# dist/client
# dist/server
```

- 存放第三方包或本地共享库
- 可通过 `import` 引用 `lib/` 下的模块
- 编译时自动把 `lib/` 加入模块搜索路径
- 第三方包建议也遵循相同的模块规则

---

## 17. 编译与工具

- 源文件扩展名建议：`.xmcpp`
- 编译流程：`.xmcpp` → LLVM IR → 目标代码
- 支持基本编译选项（优化级别、搜索路径、feature 开关）
- **补充**：提供简单的包描述文件（可选，后续版本）

---

## 18. 已知限制与后续扩展

- 引用计数不自动回收循环引用
- 无指针运算
- 泛型能力弱于 C++ 模板
- 无传统头文件兼容模式（可作为未来选项）
- 并发原语目前以 Promise 为主

---

## 19. 补充语法糖（参考 C++ / Node.js / Go）

以下语法糖用于提升日常编写体验，语义尽量贴近这三门语言。

### 19.1 短变量声明（参考 Go）

```xmcpp
name := "xmcpp";          // 等价于 auto name = "xmcpp";
count := 0;
point := Point{1.0, 2.0};
```

- `:=` 只能用于新变量
- 类型由右侧推断

### 19.2 解构赋值（参考 Node.js）

```xmcpp
auto [a, b, c] = vector<int>{1, 2, 3};
auto [x, y] = Point{10, 20};          // 按字段顺序

auto {name, age} = user;              // 按字段名（对象解构）
```

### 19.3 多返回值（参考 Go）

```xmcpp
[int, error] divide(int a, int b) {
    if (b == 0) return [0, Error("div by zero")];
    return [a / b, nil];
}

auto [result, err] = divide(10, 2);
if (err != nil) { ... }
```

- 用 `[T1, T2, ...]` 表示多返回值
- 可用解构接收

### 19.4 可选链与空值合并（参考 Node.js）

```xmcpp
auto len = user?.name?.length();     // 任一为 nil 则结果为 nil
auto port = config.port ?? 8080;      // 为 nil 时使用默认值
```

### 19.5 扩展运算符（参考 Node.js）

```xmcpp
auto v1 = vector<int>{1, 2, 3};
auto v2 = vector<int>{...v1, 4, 5};   // {1, 2, 3, 4, 5}

void log(...args);
log(...v1);                           // 展开传入
```

### 19.6 范围表达式（参考 Go / Python）

```xmcpp
for (auto i : 0..10) {                // 0 到 9
    println(i);
}

for (auto i : 0..=10) {               // 0 到 10（含）
    println(i);
}
```

### 19.7 字符串方法链式调用（参考各语言）

```xmcpp
auto s = "  Hello World  "
    .trim()
    .to_lower()
    .replace("world", "xmcpp");
```

### 19.8 空值判断简写

```xmcpp
if (err) { ... }          // 等价于 if (err != nil)
if (!user) { ... }        // 等价于 if (user == nil)
```

### 19.9 初始化列表（参考 C++）

```xmcpp
vector<int> v{1, 2, 3, 4};
Point p{1.0, 2.0};
map<string, int> m{{"a", 1}, {"b", 2}};
```

### 19.11 块级 break

`{ break; }` 用于提前跳出**当前语句块**（不仅限于循环）。

```xmcpp
void process(int x) {
    {
        if (x < 0) {
            println("invalid");
            break;              // 跳出这个块
        }
        println("processing");
        // 更多逻辑
    }
    println("after block");     // 总会执行到这里
}
```

#### 在循环中的区别

```xmcpp
for (auto i : 0..10) {
    {
        if (i == 5) {
            break;              // 只跳出内层块，不跳出 for
        }
        println(i);
    }
}
```

#### 规则

- `break` 出现在普通 `{}` 块中时，跳出该块
- 出现在 `for` / `while` / `switch` 中时，行为与 C++ 一致（跳出循环或 switch）
- 就近原则：跳出最内层可 break 的结构
- 可用于减少嵌套、提前结束一段逻辑
- 不影响外层循环（除非 break 直接写在循环体内）

```xmcpp
unknown x = get_something();
if (auto n = x.as<int>()) {
    println(n);
}
```

---

### 19.12 语句块跳出（out）

用 `out;` 跳出当前语句块。

```xmcpp
{
    auto x = get_value();
    if (x < 0) {
        out;                    // 跳出外层语句块
    }
    println(x);
    process(x);
}
// 从这里继续

// 嵌套时默认跳出最近一层
{
    println("outer");
    {
        if (condition) {
            out;                // 只跳出内层
        }
        println("inner");
    }
    println("still in outer");
}
```

#### 带标签跳出

```xmcpp
outer: {
    inner: {
        if (need_exit_all) {
            out outer;          // 跳出指定标签的块
        }
        out;                    // 跳出 inner
    }
}
```

#### 规则

- `out;` 跳出最近一层 `{}` 语句块
- `out label;` 跳出指定标签的语句块
- 跳出后从该块之后继续执行
- 与 `break` 的区别：
  - `break`：用于循环和 switch
  - `out`：用于普通语句块
- 语句块内的 `defer` 在 `out` 时仍会执行
- 可用于减少深层嵌套、中途放弃一段逻辑

#### 示例

```xmcpp
void example() {
    println("start");
    {
        println("in block");
        out;
        println("never reached");
    }
    println("end");             // 会执行
}
```

以上语法糖均为可选增强，不改变核心语义，实现时可分阶段支持。

## 22. 直接执行与交互模式（参考 Node.js）

### 22.1 直接执行（无需显式编译）

像 Node.js 一样，可以直接运行源文件，无需先编译成可执行文件。

```bash
# 直接运行
xmcpp src/app.xmcpp

# 等价于
xmcpp run src/app.xmcpp
```

#### 行为

- 内部可先编译到内存或临时文件再执行
- 对用户表现为“直接运行”
- 支持传入参数：
  ```bash
  xmcpp src/app.xmcpp --port 8080
  ```
- 多个入口时仍需指定文件

### 22.2 交互模式（REPL）

支持类似 Node.js 的交互式环境。

```bash
xmcpp
# 或
xmcpp repl
```

进入交互界面：

```
xmcpp> 1 + 2
3

xmcpp> string s = "hello"
xmcpp> s + " world"
"hello world"

xmcpp> void greet() { println("hi"); }
xmcpp> greet()
hi
```

#### 功能要求

- 支持逐行输入表达式和语句
- 表达式自动打印结果
- 支持定义函数、变量、类（在会话中保持）
- 支持 `import`
- 支持多行输入（未完成语句时继续等待）
- 提供基本命令：
  - `.exit` / `.quit`：退出
  - `.help`：帮助
  - `.clear`：清空会话状态（可选）

#### 实现说明

- 第一版可用 Go 实现一个简单解释执行或即时编译执行的 REPL
- 后续自举后可用 xmcpp 自身实现
- REPL 与直接执行共享同一套前端（词法/语法/类型检查）

### 22.3 与编译模式的关系

| 模式 | 命令示例 | 说明 |
|------|----------|------|
| 直接执行 | `xmcpp src/app.xmcpp` | 类似 node，即时运行 |
| 编译 | `xmcpp build src/app.xmcpp` | 生成可执行文件到 dist/ |
| 交互 | `xmcpp` 或 `xmcpp repl` | REPL 环境 |

三种模式共存，按需使用。

---

## 21. 编译器实现路线

### 21.1 第一版（Go 实现）

- 第一版编译器使用 **Go 语言**实现
- 目标：能正确编译 xmcpp 核心语法，生成 LLVM IR
- 包含：词法分析、语法分析、类型检查、LLVM IR 生成
- 支持本需求文档中定义的主要特性
- 输出可执行文件（通过 LLVM 工具链）

### 21.2 后续版本（自举）

- 当 xmcpp 语言足够成熟后，用 **xmcpp 自身重写编译器**
- 实现自举（self-hosting）
- 自举后的编译器应能编译自身源码
- Go 版本可作为引导编译器保留一段时间

### 21.3 阶段建议

| 阶段 | 实现语言 | 目标 |
|------|----------|------|
| v0.1 | Go | 核心语法 + LLVM IR 生成 |
| v0.2 | Go | 完善标准库、泛型、并发运行时 |
| v0.3+ | xmcpp | 用 xmcpp 重写编译器，完成自举 |

### 21.4 说明

- 第一版选择 Go 是为了快速实现和验证语言设计
- 自举是长期目标，不要求第一版就完成
- 自举过程中可逐步迁移，不必一次重写全部

---

## 20. 相关文件

- 详细规范草案：`xmcpp-spec-v0.1.md`
- 本需求文档：`xmcpp-requirements-v0.2.md`

- 详细规范草案：`xmcpp-spec-v0.1.md`
- 本需求文档：`xmcpp-requirements-v0.2.md`

---

**审核说明**：  
本版本在原有需求基础上补充了枚举、构造/析构、switch、标准库轮廓、模块查找、循环引用限制说明等，使需求更完整、可实现。  
原有核心设计（无头文件、全堆、引用计数、纤程、Promise、反射、装饰器、tag 等）均保留。
