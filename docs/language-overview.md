# xmcpp 语言特性概览

> 详细规范见 `language-spec.md`（v0.3），完整需求见 `requirements.md`，语法糖见 `syntactic-sugar.md`。

## 核心设计

| 特性 | 说明 |
|------|------|
| 语言名 | xmcpp（项目/仓库名 xmlang） |
| 无头文件 | `import` / `export` 参考 Node.js；每个源文件是一个模块，不需要 `module` 声明 |
| 无通用宏 | 仅保留 `#define` / `#const` / `#import` / `#if*` 编译开关，不做文本替换 |
| 内建类型 | `string`、`buffer` 与 `i32` 等一样是基础语言类型；另有 `vector`、`map`、`set`、`array`、`decimal`、`optional`、`unknown`、`error` 等 |
| 内存模型 | 全堆分配 + 引用计数 + Go 风格显式指针（无指针运算） |
| 面向对象 | `struct` 全 public、可有方法/模板、方法非虚、不支持派生；`class` 支持方法、单继承，用 `impl:` 实现接口；接口供编译器检查实现，并可作为变量、参数、返回值和字段类型 |
| 泛型 | 简化泛型 + 约束，单态化，无 SFINAE |
| 并发 | 对齐 Go：`go` / `chan` / `select`，G-M-P 调度，`GOMAXPROCS` 默认按逻辑 CPU、亲和性与 Linux cgroup 配额，启动时只有主线程 |
| 错误处理 | 内建 `error` 接口；`try`/`catch`/`finally`/`throw`；多返回值 `[T, error]`；`optional<T>` |
| 元编程 | 反射、装饰器、字段 tag |
| 输出 | LLVM IR；构建产物为单一独立可执行文件（类似 Go `go build`，内嵌运行时与标准库） |
| 执行方式 | 直接运行 / 编译 / REPL |

## 模块

`import` / `export` 参考 Node.js。每个 `.xmcpp` 文件就是一个模块，模块名由文件名或导入路径确定，因此不需要 `module` 声明。

```xmcpp
import math;
import math as m;
import { add, sub } from math;
import { add as addNum } from math;

export i32 add(i32 a, i32 b) {
    return a + b;
}
```

## 基本类型

- 整数：`i8` `i16` `i32` `i64` `i128` 与无符号 `u8` `u16` `u32` `u64` `u128`；没有 `int` / `uint` 类型
- `bool`：布尔类型，值为 `true` / `false`
- `f64`（仅 64 位浮点）
- `decimal`（高精度十进制）
- `string`：内建基础类型；UTF-16 代码单元、V8 风格堆布局，API 对齐 Node.js `String`
- `buffer`：内建基础类型；可变定长字节序列，布局与 API 对齐 Node.js `Buffer`
- `byte`、`char`（32 位 Unicode 码点）
- `bool`、`nil`
- 容器：`array<T, N>`、`vector<T>`、`map<K, V>`、`set<T>`、`optional<T>`、`unknown`
- 通道：`chan<T>`（Go 风格，见并发一节）
- 枚举：`enum`（不可变、可遍历、支持 `.name()`）

## 函数与控制流

```xmcpp
i32 add(i32 a, i32 b) {
    return a + b;
}

void main() {
    auto result = add(1, 2);
    println(result);
}
```

- C++ 风格函数定义、参数重载、可变参数 `...args`、lambda、函数引用与成员函数引用、运算符重载
- `if` / `else`、`while`、`do-while`、传统 `for`、范围 `for`、`switch`（支持整数和枚举）
- `break`（循环/`switch`/普通块）、`continue`、`out;` / `out label;`
- 多返回值 `[T1, T2, ...]` 与解构 `auto [a, b]`
- `defer`：块退出时执行，LIFO，异常/`out`/`return` 时仍执行
- 范围表达式 `a..b`（左闭右开）与 `a..=b`（闭区间）
- 模板字符串 `` `Hello ${name}` ``

## 字符串

`string` 是与 `i32` 同类的内建基础类型。编码、内存布局和函数全面对齐 Node.js / V8：

```xmcpp
void main() {
    auto s = "  Hello World  "
        .trim()
        .to_lower_case()
        .replace("world", "xmcpp");
    println(s);                 // "hello xmcpp"
    println("😄".length());     // 2，按 UTF-16 代码单元
    println("cat"[1]);          // "a"
}
```

- 不可变；`length()`、索引、`slice` / `substring` 都按 UTF-16 代码单元
- `s[i]` / `char_at` 返回单代码单元 `string`；`char_at` 越界返回 `""`，`s[i]` 越界为运行时错误
- `slice` 支持负下标；`substring` 会交换反序参数，二者都对齐 Node.js
- 堆表示对齐 V8：单字节/双字节顺序串、Cons 拼接、Sliced 切片、External、Thin
- 方法名使用 `snake_case`，语义对齐 Node.js，例如 `includes`、`to_lower_case`、`pad_start`、`replace_all`
- 详见 `language-spec.md` §4.4

## Buffer

`buffer` 是与 `i32`、`string` 同类的内建基础类型。内存布局、编码和函数全面对齐 Node.js `Buffer`：

```xmcpp
void main() {
    buffer buf = buffer.from("tést");
    println(buf.length());             // 5
    println(buf.to_string("hex"));     // "74c3a97374"

    buffer view = buf.subarray(0, 2);
    view[0] = byte(0x54);              // 与 buf 共享字节
    println(buf.to_string());          // "Tést"

    buffer joined = buffer.concat(vector<buffer>{
        buffer.from("hello"),
        buffer.from(" "),
        buffer.from("xmcpp")
    });
    println(joined.to_string());       // "hello xmcpp"
}
```

- 可变、定长；`length()` 与索引都按字节
- `alloc` 填零且不入池；`alloc_unsafe` / `from` / `concat` 在小于半池大小时使用内部池
- `subarray` 共享内存；`buffer.from(buf)` 复制字节
- 方法名使用 `snake_case`，例如 `to_string`、`index_of`、`read_uint32_le`
- 详见 `language-spec.md` §4.5

## 类与结构体

```xmcpp
type UserId = i64;                    // 真别名，与 i64 是同一类型

struct Point {
    f64 x;
    f64 y;

    init {}
    f64 length_sq() const { return x * x + y * y; }
};

class Counter {
public:
    init {}
    Counter(i32 v) : value(v) {}
    i32 get() const { return value; }
    void add(i32 n) { value += n; }
private:
    i32 value;
};

interface Printable {
    string to_string();
};

class ColoredCounter : Counter impl: Printable {
public:
    ColoredCounter(i32 v) : Counter(v) {}
    string to_string() override { return "counter"; }
};

class NamedCounter : ColoredCounter {   // 继承基类已实现的 Printable
public:
    NamedCounter(i32 v) : ColoredCounter(v) {}
};
```

- 类型别名：`type Name = Existing;`，与 C++ 一样是真别名，不是 Go 的新类型
- `struct`：数据成员和方法全部 `public`；可有构造函数、`init`、模板；成员函数非虚；不支持派生和接口实现
- `class`：数据 + 方法，默认 `private`，支持构造/析构、`this`、`static`、`const` 成员函数、`init`
- `class` 成员函数默认虚函数；支持单继承与 `super`；接口用 `impl:` 实现，例如 `class a : parentClass impl: IColor, ICapture {}`
- 不支持多重类继承与抽象类
- `interface`：只声明方法签名，没有方法体或默认实现，接口声明本身不生成方法实现；编译器按方法名、参数类型、返回类型和 `const` 检查实现是否齐全；支持接口类型的变量、参数、返回值和字段；通过接口类型调用时执行具体类上的方法
- 派生类自动继承基类已经实现的接口
- `init`：`class`/`struct` 的初始化块，在构造函数体之前执行
- 内建 `error` 接口：`i32 code(); string message();`，类须写 `impl: error`（或继承已实现该接口的基类）

## 泛型

```xmcpp
T max<T>(T a, T b) where T: Comparable {
    return a > b ? a : b;
}

class Box<T> {
public:
    Box(T v) : value(v) {}
    T get() { return value; }
private:
    T value;
};

struct Pair<T> {
    T first;
    T second;
    T left() { return first; }
};
```

- 内置约束：`Equatable`、`Comparable`、`Hashable`、`Numeric`
- 单态化生成具体版本，同一类型参数组合全局只生成一份

## 并发

```xmcpp
string fetch(string url) {
    auto data = http.get(url);     // 普通阻塞调用，运行时挂起当前 goroutine
    return data.body;
}

void main() {
    auto done = make(chan<string>);
    go [&]() {
        done <- fetch("https://example.com");
    }();
    auto result = <-done;
    println(result);
}
```

- 关键字与 Go 相同：`go`、`chan`、`select`
- 没有 `async` / `await` / `Promise`；任意函数都可以 `go f()`
- I/O 写成同步阻塞调用；网络 I/O 走 netpoller，只挂起当前 goroutine；文件等阻塞系统调用对齐 Go，可能阻塞 OS 线程且不计入 `GOMAXPROCS`
- 调度与初始线程对齐 Go：G-M-P、`GOMAXPROCS`、启动时只有主线程，额外线程按需创建
- `make(chan<T>)` / `make(chan<T>, n)`、`ch <- v`、`<-ch`、`close(ch)`、`select`
- `main` 返回后进程退出；需要等待其他 goroutine 时用 channel

## 错误处理

```xmcpp
void main() {
    try {
        risky();
    } catch (error e) {
        println(e.message());
    } catch (...) {
        println("unknown error");
    } finally {
        println("cleanup");
    }
}
```

- `throw expr`、`throw;` 重抛
- `catch (error e)` 匹配任意通过 `impl: error` 实现该接口的类型；`catch (...)` 必须最后
- 也可返回 `[T, error]` 或 `optional<T>`
- 未捕获异常终止当前 goroutine；若发生在 `main` 则终止程序

## 反射、装饰器与 Tag

```xmcpp
@serializable
class User {
public:
    string name `json:"name"`;
    i32 age `json:"age"`;
};

void main() {
    auto info = reflect(User);
    println(info.field("name").tag("json"));   // "name"
}
```

- 反射：`reflect(x)` 获取类型、字段、方法、枚举成员；可读写字段、调用方法、读取装饰器与 tag
- 装饰器：`@name` / `@name(args)`；内置 `@deprecated`、`@inline`、`@serializable`、`@required`、`@default(v)`
- 字段 tag：Go 风格 `` `json:"name"` ``，通过 `FieldInfo.tag(key)` 读取

## 编译开关

```xmcpp
#define DEBUG
#const VERSION 1

void main() {
#ifdef DEBUG
    println("debug");
#endif

#if VERSION >= 1
    println("version ok");
#endif
}
```

- 支持 `.def` 文件和 `#import "config.def"` 集中管理
- 条件指令：`#ifdef` / `#ifndef` / `#if` / `#elif` / `#else` / `#endif`
- 命令行：`-D NAME=value`、`--feature=name`；代码中用 `feature("name")`
- 系统定义：`__XMCPP__`、`__VERSION__`、`__DEBUG__`、`__PLATFORM__`、`__ARCH__`
- 编译期特殊值：`__LINE__`、`__FUNC__`、`__CLASS__`、`__FILE__`

## 其他特性

- lambda、函数引用与成员函数引用、运算符重载
- 语法糖：解构、多返回值、可选链 `?.`、空值合并 `??`、`out`、块级 `break`、范围表达式、模板字符串、展开 `...`（不支持 Go 风格 `:=`）
- 工具链：`xmcpp run`、`xmcpp build`、`xmcpp repl`；工程配置 `xmcpp.toml`
- 默认库：源码位于 `langlib/`，全部用 xmcpp 实现；通过 `std.io` / `std.console` 等导入，提供控制台打印、读行与标准错误输出
- 系统对接对照 Go：`std` → `internal/syscall` → 平台运行时；当前先实现 macOS，Linux / Windows 保留接口
- 构建产物：`xmcpp build` 为每个入口生成一个单一独立可执行文件（类似 Go 的 `go build`），内嵌运行时与用到的标准库，除操作系统基础系统库外不依赖额外运行时或动态库，可直接拷贝到同平台机器运行
