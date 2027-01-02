# xmlang（xmcpp）语法糖说明文档

> 本文档依据 `docs/requirements.md`、`docs/language-spec.md`、`docs/language-overview.md` 整理。
>
> - 文档中的语言名为 **xmcpp**，项目/仓库名为 **xmlang**，两者指同一门语言。
> - 每个语法糖均给出：**语法形式**、**等价写法或展开说明**、**示例**、**规则与注意点**。
> - “等价写法”用于帮助理解语义，部分语法糖（如 `?.`、`??`、`..`、`out`）由编译器直接支持，不要求手写展开后完全一致。
> - 示例按 `language-spec.md` 编写，用于说明语言设计；编译器实现进度见 `implementation-plan.md`。

---

## 1. 语法糖总览

| 编号 | 语法糖 | 语法形式 | 等价/作用 |
|------|--------|----------|-----------|
| 2.1 | 类型推断 | `auto x = expr;` | 编译器根据右侧推断变量类型 |
| 2.2 | 短变量声明 | `x := expr;`（**不支持**） | 不支持；请改用 `auto x = expr;` |
| 2.3 | 常量 | `const T NAME = expr;` | 不可修改的编译期/语言级常量 |
| 2.4 | 初始化列表 | `T v{...};` | 直接用花括号构造聚合或容器 |
| 2.5 | 条件声明 | `if (auto n = expr)` | 声明变量并同时判断其真值 |
| 2.6 | 空值判断简写 | `if (x)` / `if (!x)` | `if (x != nil)` / `if (x == nil)` |
| 2.7 | 类型别名 | `type UserId = i64;` | C++ 真别名，与底层类型完全等同 |
| 3.1 | 位置解构 | `auto [a, b] = expr;` | 按位置拆出容器元素或结构体字段 |
| 3.2 | 对象解构 | `auto {name, age} = obj;` | 按字段名拆出对象字段 |
| 3.3 | 多返回值 | `[T1, T2] f(...)` + `auto [a, b] = f(...)` | 用元组式返回值一次返回多个结果 |
| 4.1 | 模板字符串 | `` `Hello ${name}` `` | 内插表达式、可跨行的字符串字面量 |
| 4.2 | 范围表达式 | `a..b` / `a..=b` | 左闭右开/闭区间范围 |
| 4.3 | 可选链 | `obj?.field?.method()` | 任一环为 `nil` 则整体结果为 `nil` |
| 4.4 | 空值合并 | `expr ?? default` | 左侧为 `nil` 时取默认值 |
| 4.5 | 扩展运算符 | `{...v, x}` / `f(...v)` | 展开容器或参数列表 |
| 4.6 | 字符串链式调用 | `s.trim().to_lower_case().replace(...)` | 连续调用返回新字符串的方法 |
| 4.7 | Go 风格类型转换 | `T(value)` | 显式类型转换 |
| 4.8 | 动态类型检查 | `x.is<T>()` / `x.as<T>()` | 检查并取出 `unknown` 中的值 |
| 4.9 | Lambda | `[capture](args) -> T { ... }` | 匿名函数/闭包 |
| 4.10 | 指针简写 | `&x`、`*p`、`p->m` | 取地址、解引用、成员访问（`(*p).m`） |
| 4.11 | 函数引用 | `&f`、`&C::m`、`(obj.*ref)()` | 把函数/成员函数当作值传递 |
| 4.12 | 运算符重载 | `operator+` 等 | 让自定义类型支持运算符写法 |
| 4.13 | `nil` 空引用 | `nil` | 引用类型的“无对象”值/零值 |
| 5.1 | 范围 for | `for (auto x : container)` | 遍历容器或范围 |
| 5.2 | 枚举遍历 | `for (auto c : Color)` | 遍历枚举全部成员 |
| 5.3 | 块级 `break` | 普通 `{}` 内的 `break;` | 跳出当前语句块 |
| 5.4 | 语句块跳出 | `out;` / `out label;` | 跳出最近或指定标签的语句块 |
| 5.5 | `defer` | `defer expr;` | 所在语句块退出时按 LIFO 执行清理 |
| 5.6 | 异常处理 | `try` / `catch` / `finally` / `throw`、`catch (...)` | 按类型捕获异常、兜底捕获及统一清理 |
| 5.7 | goroutine 并发 | `go` / `chan<T>` / `select` | 对齐 Go：启动并发、channel 通信、多路等待 |
| 6.1 | 可变参数 | `f(...args)` | 把多余实参收集为 `vector` |
| 6.2 | 函数重载 | 同名不同参数类型 | 按实参类型选择函数 |
| 6.3 | 默认虚函数 | `class` 成员函数省略 `virtual`，`override` 可选 | 通过基类引用动态派发；`struct` 方法非虚 |
| 6.4 | 接口实现 | `class A : Base impl: I1, I2` | `:` 只用于单继承，接口写在 `impl:` 后 |
| 6.5 | `init` 初始化块 | `init { ... }` | 在构造函数体之前执行 |
| 7.1 | 枚举名称 | `c.name()` / `Color.name()` | 获取枚举成员名/类型名 |
| 7.2 | `nameof` | `nameof(MAX_SIZE)` | 获取常量标识符名称字符串 |
| 7.3 | 字段 tag | `` `json:"name"` `` | 附加在字段上的编译期元数据 |
| 7.4 | 装饰器 | `@name` / `@name(args)` | 附加在声明上的编译期元数据 |
| 7.5 | 反射 API | `reflect(x)` | 读取类型、字段、方法、tag、装饰器 |
| 8.1 | 导入导出简写 | `import ... as ...`、`import { ... } from ...` | 别名、选择性导入、导出列表 |
| 8.2 | 编译开关 | `#define` / `#const` / `#import` | 集中管理编译期开关与常量 |
| 8.3 | 条件编译 | `#ifdef` / `#if` / `#elif` / `#else` | 按编译开关裁剪代码 |
| 8.4 | 编译期特殊值 | `__LINE__`、`__FUNC__`、`__CLASS__`、`__FILE__` | 替换为当前上下文信息 |
| 8.5 | 系统预定义 | `__XMCPP__`、`__VERSION__` 等 | 编译器注入、不可覆盖的预定义 |

---

## 2. 声明与赋值语法糖

### 2.1 `auto` 类型推断

**语法**

```xmcpp
auto x = expr;
auto x: Type = expr;
```

**等价写法**

显式写出变量类型：

```xmcpp
i32 count = 0;
```

**示例**

```xmcpp
struct Point {
    f64 x;
    f64 y;
};

void main() {
    auto count = 0;                 // 推断为 i32
    auto name = "xmcpp";            // 推断为 string
    auto p = Point{1.0, 2.0};       // 推断为 Point
    auto a: i32 = 42;               // 也可以同时显式标注类型
    println(`${name}: ${count} ${p.x} ${a}`);
}
```

**规则**

- `auto` 让编译器根据右侧表达式推断类型。
- 可与显式类型标注组合使用（如 `auto a: i32 = 42;`）。
- 这是变量声明的推荐写法；`:=` 短变量声明不受支持。
- 来源：`language-spec.md` §5.2；`requirements.md` §7。

---

### 2.2 短变量声明 `:=`（不支持）

xmcpp **不支持** Go 风格的 `:=` 短变量声明语法。若在语句或 `for` 初始化中使用 `:=`，编译器会报错：

```
error: ':=' is not supported; use 'auto x = ...'
```

**正确写法**

```xmcpp
auto name = "xmcpp";
auto count = 0;
auto point = Point{1.0, 2.0};
```

- 请使用 `auto x = expr;`（或显式类型 `Type x = expr;`）声明变量。
- 参考：`language-spec.md` §5.2；`requirements.md` §19.1。

---

### 2.3 常量 `const`

**语法**

```xmcpp
const Type NAME = expr;
```

**示例**

```xmcpp
const i32 MAX_SIZE = 100;
const string APP_NAME = "xmcpp";
const f64 PI = 3.141592653589793;
const Color DEFAULT_COLOR = Color.Blue;

void main() {
    println(APP_NAME);
    println(nameof(MAX_SIZE));      // "MAX_SIZE"
    // MAX_SIZE = 200;              // 编译错误：const 不可修改
}
```

**规则**

- 必须在定义时初始化。
- 可用于局部、全局和类成员。
- 编译器在可能的情况下将其视为编译期常量。
- 尝试修改 `const` 变量会产生编译错误。
- 可以用 `export const` 导出给其他模块。
- 与 `#const` 不同：`const` 是语言级常量，可以参与普通表达式；`#const` 是编译开关，仅用于编译期。
- 来源：`requirements.md` §3.5、§14.7。

---

### 2.4 初始化列表

**语法**

```xmcpp
Type var{...};
Type var = {...};
```

**等价写法**

不使用初始化列表时，需要先声明变量再逐个赋值或 `push`：

```xmcpp
vector<i32> v;
v.push(1);
v.push(2);
v.push(3);
```

**示例**

```xmcpp
struct Point {
    f64 x;
    f64 y;
};

void main() {
    vector<i32> v{1, 2, 3, 4};
    array<i32, 4> a = {1, 2, 3, 4};
    Point p{1.0, 2.0};
    map<string, i32> m{{"a", 1}, {"b", 2}};

    auto p2 = Point{1.0, 2.0};
    println(`${v.size()} ${a[0]} ${p.x} ${m["a"]} ${p2.y}`);
}
```

**规则**

- 用花括号直接给出聚合类型或容器的初值。
- 未声明构造函数的 `struct`，初始化列表按字段声明顺序对应字段。
- 已声明构造函数的 `struct`，`Point{args}` 调用匹配的构造函数，不再按字段顺序做聚合初始化。
- `map` 使用键值对列表 `{{k1, v1}, {k2, v2}}` 初始化。
- 可省略 `=`（`Point p{...}`）或保留 `=`（`array<i32, 4> a = {...}`）。
- 参考：`requirements.md` §19.9；`language-spec.md` §5.2、§8.1。

---

### 2.5 `if` 条件声明

**语法**

```xmcpp
if (auto n = expr) {
    // n 在条件为真时可用
}
```

**示例**

```xmcpp
unknown x = get_something();

if (auto n = x.as<i32>()) {
    println(n);
}
```

**规则**

- 在 `if` 条件中声明变量，并同时根据该变量是否为真决定是否进入分支。
- 变量作用域仅限于该 `if` 语句及其分支。
- 当 `expr` 为 `optional<T>` 时，`n` 在真分支中为解包后的 `T`；否则 `n` 的类型为 `expr` 的类型。
- 常与 `unknown` 的 `as<T>()` 配合，用于类型检查后直接使用结果。
- 参考：`requirements.md` §19.10；`language-spec.md` §6.2。

---

### 2.6 空值判断简写

**语法**

```xmcpp
if (x) { ... }        // x 非 nil 时为真
if (!x) { ... }       // x 为 nil 时为真
```

**等价写法**

```xmcpp
if (x != nil) { ... }
if (x == nil) { ... }
```

**示例**

```xmcpp
void check(string user, error err) {
    if (err) {
        println("error: " + err.message());
    }

    if (!user) {
        println("no user");
    }
}
```

**规则**

- 引用类型（`string`、`buffer`、对象、接口、指针等）可以直接放在条件中判断是否为空。
- `if (x)` 等价于 `if (x != nil)`；`if (!x)` 等价于 `if (x == nil)`。
- 仅适用于可以为 `nil` 的引用类型；值类型（`i32`、`f64`、`byte`、`char`、`bool`）不能为 `nil`。
- 参考：`requirements.md` §19.8；`language-spec.md` §6.2、§4.9。

---

### 2.7 类型别名（真别名）

**语法**

```xmcpp
type UserId = i64;
export type Name = string;
type PointList = vector<Point>;
```

**示例**

```xmcpp
type UserId = i64;
type Id = UserId;

void take(i64 id) {
    println(id);
}

void main() {
    UserId a = 42;
    i64 b = a;                        // 同一类型，可直接赋值
    Id c = b;
    take(a);                          // 重载决议把 UserId 视为 i64
    println(a + 1);
}
```

**规则**

- 语义与 C++ `using` / `typedef` 相同：别名是底层类型的另一个名字。
- 别名**不是**新类型。Go 的 `type UserId i64` 会得到独立类型；xmcpp 不会。
- 别名不能新增方法、构造函数或运算符。
- 可为内建类型、容器、`struct`、`class`、`interface`、`enum`、指针及其他别名起别名。
- 别名循环是编译错误。
- 泛型类型别名当前不支持。
- 来源：`language-spec.md` §2.6；`requirements.md` §3.0。

---

## 3. 解构与多返回值

### 3.1 位置解构

**语法**

```xmcpp
auto [a, b, c] = expr;
```

**等价写法**

```xmcpp
auto tmp = expr;
auto a = tmp[0];
auto b = tmp[1];
auto c = tmp[2];
```

**示例**

```xmcpp
struct Point {
    f64 x;
    f64 y;
};

void main() {
    auto [a, b, c] = vector<i32>{1, 2, 3};
    auto [x, y] = Point{10, 20};       // 按字段顺序

    println(a + b + c);                // 6
    println(x + y);                    // 30
}
```

**规则**

- 用方括号按位置依次接收元素或字段。
- 对容器按索引顺序取值；对 `struct` 按字段声明顺序取值。
- 参考：`requirements.md` §19.2。

---

### 3.2 对象解构

**语法**

```xmcpp
auto {name, age} = obj;
```

**示例**

```xmcpp
struct User {
    string name;
    i32 age;
};

void main() {
    auto user = User{"alice", 18};
    auto {name, age} = user;          // 按字段名解构

    println(`${name} is ${age}`);     // "alice is 18"
}
```

**规则**

- 用花括号按**字段名**解构对象，不依赖字段顺序。
- 参考：`requirements.md` §19.2。

---

### 3.3 多返回值

**语法**

```xmcpp
[T1, T2, ...] func(参数列表) {
    return [v1, v2, ...];
}

auto [r1, r2, ...] = func(实参列表);
```

**示例**

```xmcpp
[i32, error] divide(i32 a, i32 b) {
    if (b == 0) {
        return [0, Error{"div by zero"}];
    }
    return [a / b, nil];
}

void main() {
    auto [result, err] = divide(10, 2);

    if (err) {
        println(err.message());
    } else {
        println(result);              // 5
    }
}
```

**规则**

- 用 `[T1, T2, ...]` 声明多返回值类型。
- `return [v1, v2, ...]` 返回一组结果。
- 通常用解构 `auto [r1, r2, ...] = ...` 接收。
- 常与 `error` 接口配合：成功返回结果与 `nil`，失败返回默认值与错误对象。
- `Error` 是标准库提供的 `error` 实现（`Error("message")`）；也可使用 `FileError` 等其他实现了 `error` 接口的类型。
- 参考：`requirements.md` §19.3。

---

## 4. 表达式语法糖

### 4.1 模板字符串

**语法**

```xmcpp
`文本 ${expr} 文本`
```

**等价写法**

```xmcpp
"Hello " + name + ", version " + string(version)
```

**示例**

```xmcpp
void main() {
    string name = "xmcpp";
    i32 version = 1;

    string msg = `Hello ${name}, version ${version}`;
    println(msg);                         // "Hello xmcpp, version 1"

    auto sum = `sum = ${1 + 2 + 3}`;
    println(sum);                         // "sum = 6"

    string multi = `line1
line2
line3`;
    println(multi);
}
```

**规则**

- 使用反引号 `` ` `` 包围。
- `${expr}` 中的表达式会被求值并转换为字符串。
- 可以跨多行。
- 结果是一个普通的不可变 `string`，可以继续参与其他字符串操作。
- 注意：字段 tag 也使用反引号，但 tag 出现在字段声明之后，语义不同（见 §7.3）。
- 来源：`language-spec.md` §2.4。

---

### 4.2 范围表达式

**语法**

```xmcpp
a..b       // 左闭右开：[a, b)
a..=b      // 闭区间：[a, b]
```

**等价写法**

```xmcpp
for (auto i : 0..10) { ... }
// 等价于遍历 0、1、2、...、9
```

**示例**

```xmcpp
void main() {
    for (auto i : 0..10) {            // 0 到 9
        println(i);
    }

    for (auto i : 0..=10) {           // 0 到 10（含）
        println(i);
    }
}
```

**规则**

- `a..b` 不包含结束值 `b`。
- `a..=b` 包含结束值 `b`。
- 文档示例中用于 `for` 范围遍历；可与范围 `for` 搭配。
- 参考：`requirements.md` §19.6。

---

### 4.3 可选链 `?.`

**语法**

```xmcpp
obj?.field
obj?.method()
```

**等价写法**

```xmcpp
auto len = user != nil
    ? (user.name != nil ? optional<i32>{user.name.length()} : optional<i32>{})
    : optional<i32>{};
```

**示例**

```xmcpp
void main() {
    auto len = user?.name?.length();   // 任一环为 nil，结果为空的 optional<i32>

    if (len) {
        println(len.value());
    }

    auto display = user?.profile?.nickname ?? "anonymous";
    println(display);
}
```

**规则**

- 链上任意一环为 `nil` 时，整个表达式短路为空，不会触发空引用错误。
- 结果类型：最终成员/方法返回引用类型 `R` 时为可空 `R`；返回值类型 `T` 时为 `optional<T>`（短路时为空）。
- 后续可配合 `??` 提供默认值，或配合 `if (x)` 判断是否有值。
- 参考：`requirements.md` §19.4；`language-spec.md` §5.4。

---

### 4.4 空值合并 `??`

**语法**

```xmcpp
expr ?? defaultValue
```

**等价写法**

```xmcpp
auto port = config.port != nil ? config.port : 8080;
```

**示例**

```xmcpp
void main() {
    auto port = config.port ?? 8080;          // 为 nil 时使用 8080
    auto name = user?.name ?? "anonymous";    // 与可选链组合

    println(port);
    println(name);
}
```

**规则**

- 左侧表达式为 `nil`（或空 `optional`）时取右侧默认值；否则取左侧值。
- 若左侧是 `optional<T>`，结果为解包后的 `T`；若左侧是可空引用类型，结果仍为该引用类型。
- 常与可选链 `?.` 组合使用。
- 参考：`requirements.md` §19.4；`language-spec.md` §5.4。

---

### 4.5 扩展运算符 `...`

**语法**

```xmcpp
容器构造：Type{...v, x}
函数调用：f(...v)
```

**等价写法**

```xmcpp
auto v2 = vector<i32>{};
for (auto x : v1) v2.push(x);
v2.push(4);
v2.push(5);
```

**示例**

```xmcpp
void log(...args);

void main() {
    auto v1 = vector<i32>{1, 2, 3};
    auto v2 = vector<i32>{...v1, 4, 5};   // {1, 2, 3, 4, 5}

    log(...v1);                           // 展开为多个实参传入

    println(v2.size());                   // 5
}
```

**规则**

- 在容器初始化列表中展开另一个容器的元素。
- 在函数调用中把容器元素展开为多个实参。
- 与可变参数 `...args` 配合使用（见 §6.1）。
- 参考：`requirements.md` §19.5。

---

### 4.6 字符串方法链式调用

**语法**

```xmcpp
"text".method1().method2().method3()
```

**等价写法**

```xmcpp
auto t = "  Hello World  ".trim();
auto l = t.to_lower_case();
auto r = l.replace("world", "xmcpp");
```

**示例**

```xmcpp
void main() {
    auto s = "  Hello World  "
        .trim()
        .to_lower_case()
        .replace("world", "xmcpp");

    println(s);                       // "hello xmcpp"
}
```

**规则**

- `string` 是与 `i32` 同类的内建基础类型，不可变；变换方法返回新字符串，因此可以连续链式调用。
- 字符串函数全面对齐 Node.js `String`，名称使用 `snake_case`。常用方法包括 `length()`、`includes()`、`slice()`、`substring()`、`split()`、`trim()`、`to_lower_case()`、`replace()`、`replace_all()` 等。`slice` 支持负下标；`substring` 在 `start > end` 时交换参数。
- 参考：`requirements.md` §3.1、§19.7；`language-spec.md` §4.4。

---

### 4.7 Go 风格类型转换 `T(value)`

**语法**

```xmcpp
TargetType(expr)
```

**示例**

```xmcpp
void main() {
    i32 i = 42;
    f64 f = f64(i);                   // 42.0

    f64 x = 3.99;
    i32 y = i32(x);                   // 3（截断）

    string s = "123";
    i32 n = i32(s);                   // 123（解析）

    byte b = byte(255);
    i32 v = i32(b);

    unknown u = "hello";
    string str = string(u);           // 从 unknown 转换

    println(`${f} ${y} ${n} ${v} ${str}`);
}
```

**规则**

- 转换是显式的：`TargetType(expr)`。
- 数值转换遵循常见的截断/舍入规则（示例中 `i32(3.99)` 为 `3`）。
- 字符串与数字之间进行解析或格式化。
- 从 `unknown` 转换时要求动态类型匹配，否则产生运行时错误。
- 不相关类型之间不会隐式转换。
- 来源：`language-spec.md` §4.11；`requirements.md` §13。

---

### 4.8 `unknown` 的 `is<T>()` 与 `as<T>()`

**语法**

```xmcpp
x.is<T>()      // 判断当前值是否为 T
x.as<T>()      // 取出/转换为 T
```

**示例**

```xmcpp
void main() {
    unknown x = 42;

    if (x.is<i32>()) {
        i32 n = x.as<i32>();
        println(n);                   // 42
    }

    x = "hello";
    if (x.is<string>()) {
        println(x.as<string>());      // "hello"
    }

    // 结合 if 条件声明
    x = 100;
    if (auto n = x.as<i32>()) {
        println(n);                   // 100
    }
}
```

**规则**

- `unknown` 可以存放任意类型的值。
- 使用前必须通过 `is<T>()` 检查，或用 `as<T>()` 显式取出。
- `unknown` 是引用类型，常用于可变参数、反射结果和动态数据。
- 来源：`language-spec.md` §4.8。

---

### 4.9 Lambda（匿名函数/闭包）

**语法**

```xmcpp
[capture](parameters) -> return_type { body }
```

- `capture`：`[]`、`[&]`、`[&x, y]` 等
- `-> return_type` 可省略

**示例**

```xmcpp
void main() {
    // 基本 lambda
    auto add = [](i32 a, i32 b) {
        return a + b;
    };

    // 显式返回类型
    auto mul = [](i32 a, i32 b) -> i32 {
        return a * b;
    };

    // 按引用捕获
    auto factor = 10;
    auto scale = [&factor](i32 x) {
        return x * factor;
    };

    println(add(3, 4));               // 7
    println(mul(3, 4));               // 12
    println(scale(5));                // 50

    // 作为参数传给容器方法
    auto nums = vector<i32>{1, 2, 3, 4, 5};
    auto doubled = nums.map([](i32 x) { return x * 2; });
    println(doubled.size());
}
```

**规则**

- 捕获列表可以是空 `[]`、按引用捕获全部 `[&]`，或显式列出 `[&x, y]`。
- 返回类型可以省略，能推断时自动推断。
- Lambda 是引用计数堆对象（闭包），可以存入 `auto` 变量、作为参数传递或返回。
- 来源：`language-spec.md` §5.7。

---

### 4.10 指针简写：`&`、`*`、`->`

**语法**

```xmcpp
&expr           // 取地址
*p              // 解引用
p->member       // 等价于 (*p).member
```

**等价写法**

```xmcpp
(*pp).x
```

**示例**

```xmcpp
struct Point {
    f64 x;
    f64 y;
};

void main() {
    i32 x = 10;
    i32* p = &x;                      // 取地址
    println(*p);                      // 10

    *p = 20;
    println(x);                       // 20

    i32* q = nil;
    if (q == nil) {
        println("q is nil");
    }

    Point pt = {1.0, 2.0};
    Point* pp = &pt;
    println(pp->x);                   // 1.0，等价于 (*pp).x
    pp->y = 3.0;
    println(pt.y);                    // 3.0
}
```

**规则**

- `T*` 表示指向 `T` 的指针。
- `&expr` 取变量地址，`*p` 解引用，`p->member` 是 `(*p).member` 的简写。
- 指针可以为 `nil`。
- **不支持指针运算**（`p++`、`p + 1` 等不允许）。
- 指针指向堆对象时同样参与引用计数。
- 多数场景优先使用引用/对象；需要显式可选或可变共享语义时使用指针（类似 Go）。
- 来源：`language-spec.md` §13.1；`requirements.md` §5。

---

### 4.11 函数引用与成员函数引用

**语法**

```xmcpp
&function_name                 // 自由函数引用
&Class::method                 // 成员函数引用
(obj.*member_ref)(args...)     // 通过成员函数引用调用
```

**示例**

```xmcpp
i32 add(i32 a, i32 b) {
    return a + b;
}

class Counter {
public:
    Counter(i32 v) : value(v) {}
    i32 get() { return value; }
    void add(i32 n) { value += n; }
private:
    i32 value;
};

void main() {
    auto f = &add;
    auto result = f(3, 4);            // 7

    auto c = Counter{10};
    auto getter = &Counter::get;
    auto adder  = &Counter::add;

    auto v = (c.*getter)();           // 10
    (c.*adder)(5);
    println(v);
    println(c.get());                 // 15
}
```

**规则**

- `&function_name` 创建自由函数引用。
- `&Class::method` 创建成员函数引用。
- 成员函数引用通过 `.*` 调用：对象在左侧，`(obj.*ref)(args...)`。
- 函数引用是堆分配、引用计数对象，可存储、传递和返回。
- 来源：`language-spec.md` §5.8。

---

### 4.12 运算符重载

**语法**

```xmcpp
ReturnType operator+(参数列表) { ... }
```

可作为成员函数或非成员（自由）函数定义。

**示例**

```xmcpp
class Vec2 {
public:
    f64 x;
    f64 y;

    // 成员运算符
    Vec2 operator+(Vec2 other) {
        return Vec2{x + other.x, y + other.y};
    }

    Vec2 operator*(f64 s) {
        return Vec2{x * s, y * s};
    }
};

// 非成员运算符
Vec2 operator*(f64 s, Vec2 v) {
    return v * s;
}

void main() {
    auto a = Vec2{1.0, 2.0};
    auto b = Vec2{3.0, 4.0};

    auto c = a + b;                   // 调用 a.operator+(b)
    auto d = c * 2.0;
    auto e = 3.0 * d;                 // 调用非成员 operator*

    println(`${c.x} ${d.y} ${e.x}`);
}
```

**规则**

- 可定义为成员函数或自由函数。
- 至少有一个操作数必须是用户定义类型。
- 支持算术、比较、赋值、下标、函数调用、自增/自减等大多数 C++ 运算符。
- 内置类型（`i32`、`f64`、`string` 等）上的运算符行为不可改变。
- 重载决议尽量遵循 C++ 规则。
- 来源：`language-spec.md` §5.9。

---

### 4.13 `nil` 空引用

**语法**

```xmcpp
nil
```

**示例**

```xmcpp
void main() {
    string s = nil;
    vector<i32> v = nil;

    if (s == nil) {
        println("s is nil");
    }

    s = "hello";
    s = nil;                          // 清空引用
    println(s == nil);                // true

    i32* p = nil;
    if (p == nil) {
        println("p is nil");
    }
}
```

**规则**

- `nil` 表示“没有对象”。
- 只有引用类型可以为 `nil`：`string`、`buffer`、`vector`、`map`、`set`、`array`、`optional<T>`、`decimal`、`unknown`、`chan<T>`、`class` 对象、接口、函数引用、指针等。
- 值类型（`i32`、`f64`、`byte`、`char`、`bool`）不能为 `nil`。
- 与 `nil` 比较用于检查引用是否为空。
- 对 `nil` 引用解引用或调用方法会产生运行时错误。
- `nil` 是所有引用类型的零值。
- 来源：`language-spec.md` §4.9。

---

## 5. 控制流语法糖

### 5.1 范围 `for`

**语法**

```xmcpp
for (auto x : container) { ... }
```

**等价写法**

```xmcpp
for (i32 i = 0; i < container.size(); i++) {
    auto x = container[i];
    // ...
}
```

**示例**

```xmcpp
void main() {
    auto nums = vector<i32>{1, 2, 3, 4};

    for (auto x : nums) {
        println(x);
    }

    for (auto i : 0..3) {
        println(i);
    }

    for (auto ch : "ab") {            // 按 Unicode 码点产出 string
        println(ch);
    }

    buffer buf = buffer.from("ab");
    for (auto b : buf) {              // 按字节产出 byte
        println(b);
    }
}
```

**规则**

- 使用 C++ 风格的 `for (auto x : container)` 统一遍历容器。
- 适用于 `vector`、`array`、`map`、`set`、范围表达式、枚举、`string`（按 Unicode 码点产出 `string`）、`buffer`（按字节产出 `byte`），以及 `chan<T>`（持续接收直到关闭并取空）。
- `auto` 自动推断元素类型。
- 来源：`requirements.md` §3.3、§7；`language-spec.md` §4.6、§6.4。

---

### 5.2 枚举遍历

**语法**

```xmcpp
for (auto x : EnumName) { ... }
```

**示例**

```xmcpp
enum Color {
    Red,
    Green,
    Blue
};

enum Status : i32 {
    Ok = 0,
    NotFound = 404,
    Error = 500
};

void main() {
    for (auto c : Color) {
        println(c);                   // 依次输出 Red, Green, Blue
    }

    for (auto s : Status) {
        println(s);                   // 依次输出 Ok, NotFound, Error
        println(i32(s));              // 0, 404, 500
    }
}
```

**规则**

- 支持指定枚举底层类型和显式值。
- 枚举成员是编译期常量，不可赋值修改。
- `for (auto x : EnumName)` 遍历该枚举的全部成员。
- 可通过 `i32(enum_value)` 转换为底层整数。
- 也可通过反射获取枚举信息。
- 来源：`requirements.md` §3.4。

---

### 5.3 块级 `break`

**语法**

```xmcpp
{
    if (条件) {
        break;          // 跳出当前普通语句块
    }
    // ...
}
```

**示例**

```xmcpp
void process(i32 x) {
    {
        if (x < 0) {
            println("invalid");
            break;                    // 跳出这个块
        }
        println("processing");
        // 更多逻辑
    }
    println("after block");           // 总会执行到这里
}

void main() {
    for (auto i : 0..10) {
        {
            if (i == 5) {
                break;                // 只跳出内层块，不跳出 for
            }
            println(i);
        }
    }
}
```

**规则**

- `break` 出现在普通 `{}` 语句块中时，跳出该块。
- 出现在 `for` / `while` / `switch` 中时，行为与 C++ 一致（跳出循环或 `switch`）。
- 就近原则：跳出最内层可 `break` 的结构。
- 用于减少嵌套、提前结束一段逻辑。
- 普通块中的 `break` 不影响外层循环，除非 `break` 直接写在循环体内。
- 参考：`requirements.md` §19.11。

---

### 5.4 语句块跳出 `out`

**语法**

```xmcpp
out;            // 跳出最近一层语句块
out label;      // 跳出指定标签的语句块
```

**示例**

```xmcpp
void example() {
    println("start");
    {
        println("in block");
        out;
        println("never reached");
    }
    println("end");                   // 会执行
}

void nested() {
    println("outer");
    {
        if (condition) {
            out;                      // 只跳出内层
        }
        println("inner");
    }
    println("still in outer");
}

void labeled() {
    outer: {
        inner: {
            if (need_exit_all) {
                out outer;            // 跳出指定标签的块
            }
            out;                      // 跳出 inner
        }
    }
}
```

**规则**

- `out;` 跳出最近一层 `{}` 语句块。
- `out label;` 跳出指定标签的语句块。
- 跳出后从该块之后的语句继续执行。
- 与 `break` 的区别：`break` 用于循环、`switch` 或普通块且不能带标签；`out` 专用于语句块并支持 `out label;` 带标签跳出。
- 在循环体块中使用 `out;` 只退出当前迭代的循环体块（不是退出整个循环）。
- 语句块内的 `defer` 在 `out` 时仍会执行。
- 可用于减少深层嵌套、中途放弃一段逻辑。
- 参考：`requirements.md` §19.12。

---

### 5.5 `defer`

**语法**

```xmcpp
defer expr;
```

**等价写法**

在函数所有返回路径上手动执行清理代码（容易遗漏）。

**示例**

```xmcpp
void process_file(string path) {
    auto f = open(path);
    defer f.close();                  // 函数返回时执行

    auto data = f.read_all();
    if (data.length() == 0) {
        return;                       // 提前返回，defer 仍执行
    }
    // ...
}

void example() {
    auto x = 10;
    defer println(`deferred: ${x}`);

    if (x > 5) {
        return;                       // 仍会打印 "deferred: 10"
    }
}

void multiple() {
    defer println("first");           // 最后执行
    defer println("second");          // 先执行
    println("body");
}
```

**规则**

- `defer` 将表达式/函数调用安排在当前**所在语句块**退出时执行（正常退出、`return`、`break`、`out` 或抛出异常）；函数体顶层声明的 `defer` 在函数返回时执行。
- 多个 `defer` 按 **LIFO**（后进先出）顺序执行。
- 函数提前 `return` 时 `defer` 仍会执行。
- 发生异常时 `defer` 仍会执行。
- 适合关闭文件、释放锁等清理工作。
- 语句块内的 `defer` 在该块退出（包括 `out` 跳出）时执行。
- 来源：`language-spec.md` §6.9；`requirements.md` §19.12。

---

### 5.6 `try` / `catch` / `finally` / `throw` 与 `catch (...)`

**语法**

```xmcpp
try {
    // 可能抛出异常的代码
}
catch (ErrorType e) {
    // 按类型捕获
}
catch (...) {
    // 捕获所有
}
finally {
    // 无论正常结束、return 还是异常都会执行
}
```

**示例**

```xmcpp
class MyError {
public:
    string message;
    MyError(string msg) : message(msg) {}
};

void risky() {
    throw MyError{"something went wrong"};
}

void main() {
    try {
        risky();
        println("no error");
    }
    catch (MyError e) {
        println("caught: " + e.message);
    }
    catch (...) {
        println("unknown error");
    }
}
```

**与内建 `error` 接口配合**

```xmcpp
void main() {
    try {
        open_file("");
    }
    catch (error e) {
        println(e.code());            // 404
        println(e.message());         // "path is empty"
    }
}
```

> `error` 是编译器内建接口，不需要（也不应）在用户代码中重新声明；`open_file` 失败时抛出实现 `error` 的标准错误（如 `FileError`）。

**`finally` 示例**

```xmcpp
void main() {
    try {
        println("open resource");
    }
    catch (error e) {
        println("failed: " + e.message());
    }
    finally {
        println("cleanup");   // 正常返回、return 或异常时都会执行
    }
}
```

**规则**

- `throw expr` 抛出异常，任何引用类型都可以抛出。
- `catch` 按类型匹配，最派生类型优先。
- `catch (...)` 捕获所有异常。
- `finally` 无论 `try` 块正常完成、`return` 还是抛出异常都会执行；它在匹配的 `catch` 之后、离开整个 `try` 语句之前执行。
- 异常是引用计数的堆对象。
- 未捕获的异常会终止当前 goroutine（若在 `main` 中则终止程序）。
- 抛出异常时 `defer` 仍会执行。
- 内建 `error` 接口包含 `code()` 和 `message()`；类须写 `impl: error`（或继承已实现该接口的基类）并提供匹配方法，才能作为 `error` 使用。
- 来源：`language-spec.md` §10；`requirements.md` §10。

---

### 5.7 `go` / `chan` / `select`

**语法**

```xmcpp
go f(...);                       // 启动 goroutine
go obj.method(...);
go [&]() { ... }();

auto ch = make(chan<T>);         // 无缓冲
auto buf = make(chan<T>, n);     // 有缓冲
ch <- value;                     // 发送
auto v = <-ch;                   // 接收
auto [v, ok] = <-ch;             // comma-ok 接收
close(ch);

i32 v = 0;
select {
case v = <-ch1:
    ...
case ch2 <- value:
    ...
default:
    ...
}
```

**示例**

```xmcpp
string fetch_user(i32 id) {
    return `user-${id}`;
}

vector<string> load_all() {
    auto ch1 = make(chan<string>);
    auto ch2 = make(chan<string>);
    go [&]() { ch1 <- fetch_user(1); }();
    go [&]() { ch2 <- fetch_user(2); }();
    return { <-ch1, <-ch2 };
}

void main() {
    auto done = make(chan<string>);
    go [&]() {
        done <- fetch_user(1);
    }();
    auto user = <-done;
    println(user);

    auto names = load_all();
    println(names.size());

    auto jobs = make(chan<i32>, 2);
    jobs <- 1;
    jobs <- 2;
    close(jobs);
    for (auto n : jobs) {
        println(n);
    }

    auto idle = make(chan<i32>);
    i32 v = 0;
    select {
    case v = <-idle:
        println(v);
    default:
        println("no value");
    }
}
```

**规则**

- 并发模型完全对齐 Go goroutine；关键字为 `go`、`chan`、`select`。
- 不提供 `async` / `await` / `yield` / `Promise`。
- 任意普通函数都可以 `go` 出去；I/O 写成同步阻塞调用。网络 I/O 走 netpoller，只挂起当前 goroutine；文件等阻塞系统调用对齐 Go，可能阻塞 OS 线程且不计入 `GOMAXPROCS`。
- 调度与初始线程对齐 Go：`GOMAXPROCS` 个 P，启动时只有主线程，额外工作线程按需创建。
- `chan<T>` 是内建引用类型；`nil` channel 上的发送和接收会永久阻塞。
- `go` 调用的返回值被丢弃，结果通过 channel 传回。
- `main` 返回后进程退出，不等待其他 goroutine。
- 来源：`language-spec.md` §14；`requirements.md` §9。

---

## 6. 函数相关便捷语法

### 6.1 可变参数

**语法**

```xmcpp
ReturnType func(固定参数, ...args) { ... }
```

**示例**

```xmcpp
void log(string level, ...args) {
    // args 为 vector<unknown>
    println(level);
    for (auto a : args) {
        println(a);
    }
}

i32 sum(...nums) {
    // 若所有实参都是 i32，则 nums 为 vector<i32>；
    // 否则为 vector<unknown>
    i32 total = 0;
    for (auto n : nums) {
        total += n;
    }
    return total;
}

void main() {
    log("info", "hello", 42, 3.14);

    auto s = sum(1, 2, 3, 4);         // 10
    println(s);

    auto v = vector<i32>{1, 2, 3};
    auto t = sum(...v);               // 结合扩展运算符展开传入
    println(t);                       // 6
}
```

**规则**

- `...name` 放在参数列表末尾，用于收集剩余实参。
- 收集到的实参成为一个 `vector`。
- 如果编译器能确定公共类型，则使用该类型；否则使用 `vector<unknown>`。
- 类似 Node.js 的 rest 参数，但有类型信息。
- 可与扩展运算符 `...` 在调用处配合（见 §4.5）。
- 来源：`language-spec.md` §7.2；`requirements.md` §7。

---

### 6.2 函数重载

**语法**

```xmcpp
void print(i32 x) { ... }
void print(string s) { ... }
void print(f64 x) { ... }
```

**示例**

```xmcpp
void print(i32 x) {
    println("i32: " + string(x));
}

void print(string s) {
    println("string: " + s);
}

void print(f64 x) {
    println("f64: " + string(x));
}

void main() {
    print(42);                        // 调用 print(i32)
    print("hello");                   // 调用 print(string)
    print(3.14);                      // 调用 print(f64)
}
```

**规则**

- 函数可以基于参数类型重载（C++ 风格）。
- 适用于自由函数和成员函数。
- 仅返回类型不同不能用于区分重载。
- 重载决议尽量遵循 C++ 规则。
- 来源：`language-spec.md` §7.1；`requirements.md` §7。

---

### 6.3 成员函数默认虚函数与 `override` 可省略

**语法**

```xmcpp
class 中定义成员函数时：
- 默认就是虚函数，virtual 可省略
- 派生类重写时 override 可省略（推荐写出）

struct 中定义成员函数时：
- 不是虚函数，禁止 virtual / override / final
```

**示例**

```xmcpp
class Shape {
public:
    Shape() {}
    f64 area() {                      // virtual 可省略，class 成员函数默认虚
        return 0.0;
    }
};

class Circle : Shape {
public:
    Circle(f64 r) : Shape(), r(r) {}

    f64 area() override {             // override 可选但推荐
        return 3.14159 * r * r;
    }

private:
    f64 r;
};

struct Point {
    f64 x;
    f64 y;

    f64 length_sq() const {           // 非虚，静态派发
        return x * x + y * y;
    }
};

void main() {
    Shape s = Circle{2.0};            // 实际持有 Circle 引用
    println(s.area());                // 调用 Circle::area

    auto p = Point{3.0, 4.0};
    println(p.length_sq());           // 25
}
```

**规则**

- `struct` 可以定义成员函数，但全部 `public`，且不是虚函数；`struct` 不支持派生。
- xmcpp 中所有 `class` 成员函数默认都是虚函数，不需要写 `virtual`。
- `override` 是可选关键字，但建议写出以增强可读性。
- 通过基类引用调用 `class` 方法时使用动态派发。
- 来源：`language-spec.md` §8.1、§8.4。

---

### 6.4 用 `impl:` 实现接口

**语法**

```xmcpp
class Circle impl: Drawable, Printable { ... }
class a : parentClass impl: IColor, ICapture { ... }
```

**示例**

```xmcpp
interface Drawable {
    void draw();
};

interface Printable {
    string to_string();
};

class Shape {
public:
    virtual f64 area() const { return 0.0; }
};

class Circle : Shape impl: Drawable, Printable {
public:
    Circle(f64 r) : Shape(), r(r) {}

    void draw() override { println("circle"); }
    f64 area() const override { return 3.14159 * r * r; }
    string to_string() override { return "circle"; }

private:
    f64 r;
};

void render(Drawable d) {             // 接口类型作参数
    d.draw();
}

void main() {
    Drawable d = Circle{2.0};         // 接口类型作变量
    render(d);
}
```

**规则**

- 接口的作用是让编译器检查实现方是否实现了接口声明的全部方法。
- 接口只声明方法签名，没有方法体或默认实现；接口声明本身不生成方法实现。
- 支持接口类型的变量、参数、返回值和字段。
- 通过接口类型调用方法时，执行具体类上的对应方法。
- 类保持单继承：`:` 后面只能是一个基类。
- 接口必须写在 `impl:` 后面，可一次实现多个接口。
- 派生类自动继承基类已经实现的接口；再次列出允许，但不是必须。
- 方法匹配要比对方法名、参数类型及顺序、返回类型和 `const`。
- 仅实现接口、不继承类时，省略 `:`，直接写 `class Circle impl: Drawable, Printable`。
- `class Circle : Drawable` 这种把接口写在 `:` 后的旧写法是编译错误。
- `struct` 不能使用 `impl:`。
- 作为 `error` 使用时，必须 `impl: error`，不能只靠提供 `code()` / `message()`。
- 来源：`language-spec.md` §8.5；`requirements.md` §6。

---

### 6.5 `init` 初始化块

**语法**

```xmcpp
class Counter {
    init { ... }
};

struct Point {
    init { ... }
};
```

**示例**

```xmcpp
class Counter {
public:
    i32 value = 0;

    init {
        if (value < 0) {
            value = 0;
        }
    }

    Counter(i32 v) : value(v) {}
};

struct Point {
    f64 x;
    f64 y;

    init {
        // 聚合初始化给字段赋值后执行
    }
};

void main() {
    auto c = Counter{-3};             // init 把负值纠正为 0
    auto p = Point{1.0, 2.0};         // 先写入 x/y，再执行 init
    println(c.value);
    println(p.x);
}
```

**规则**

- `class` 与 `struct` 都可以声明 `init`。
- 执行顺序：基类构造完成（若有）→ 初始化列表/字段默认值 → `init` 块 → 构造函数体。
- 多个 `init` 按声明顺序执行。
- `init` 无参数、不可重载、不可显式调用。
- 每个构造函数（含隐式默认构造）以及无构造函数的 `struct` 聚合初始化都会执行 `init`。
- 来源：`language-spec.md` §8.6；`requirements.md` §6。

---

## 7. 类型、元数据与反射

### 7.1 枚举 `.name()`

**语法**

```xmcpp
enum_value.name()      // 成员名
EnumType.name()        // 类型名
```

**示例**

```xmcpp
enum Color {
    Red,
    Green,
    Blue
};

void main() {
    Color c = Color.Red;

    string enum_name = c.name();      // "Red"
    string type_name = Color.name();  // "Color"

    println(enum_name);
    println(type_name);

    auto info = reflect(Color);
    println(info.name());             // "Color"

    for (auto member : info.members()) {
        println(member.name());       // "Red", "Green", "Blue"
        println(member.value());
    }
}
```

**规则**

- 枚举值支持 `.name()` 获取成员名称。
- 枚举类型支持 `.name()` 获取类型名称。
- 名称信息由编译器生成，运行时可用。
- 也可通过反射 `reflect(Color)` 获取类型名与成员信息。
- 来源：`requirements.md` §3.4、§3.5。

---

### 7.2 `nameof`

**语法**

```xmcpp
nameof(标识符)
```

**示例**

```xmcpp
const i32 MAX_SIZE = 100;
const string APP_NAME = "xmcpp";

void main() {
    string const_name = nameof(MAX_SIZE);   // "MAX_SIZE"
    println(const_name);
    println(nameof(APP_NAME));              // "APP_NAME"

    auto cinfo = reflect(MAX_SIZE);
    println(cinfo.name());                  // "MAX_SIZE"
}
```

**规则**

- 文档中 `nameof` 用于常量，返回其标识符名称字符串。
- 名称信息由编译器生成，运行时可用。
- 也可通过反射 `reflect(常量).name()` 获取。
- 来源：`requirements.md` §3.5、§19.13；`language-spec.md` §5.11。

---

### 7.3 字段 tag

**语法**

```xmcpp
FieldType field_name `key:"value" key2:"value2"`;
```

**示例**

```xmcpp
struct User {
    string name  `json:"name" xml:"user_name"`;
    i32    age   `json:"age"`;
    string email `json:"email,omitempty"`;
};

class Product {
public:
    string id    `db:"product_id" json:"id"`;
    f64    price `json:"price"`;
private:
    i32    stock `json:"-"`;          // "-" 表示被 json 忽略
};

void main() {
    auto info = reflect(User);
    auto name_field = info.field("name");

    println(name_field.tag("json"));  // "name"
    println(name_field.tag("xml"));   // "user_name"
}
```

**规则**

- tag 是写在字段声明后的反引号字符串字面量。
- 语法为 `` `key:"value" key2:"value2"` ``，多个键值对用空格分隔。
- 可同时用于 `struct` 和 `class` 的数据成员。
- tag 是编译期元数据，可通过反射 `field.tag("key")` 读取。
- 常用于 JSON/XML 序列化、ORM、表单绑定、校验等。
- 可与装饰器组合使用。
- 来源：`language-spec.md` §11.2；`requirements.md` §12。

---

### 7.4 装饰器

**语法**

```xmcpp
@decorator_name
@decorator_name(arg1, arg2)
```

**示例**

```xmcpp
@deprecated
void old_function() {
    // ...
}

@inline
i32 fast_add(i32 a, i32 b) {
    return a + b;
}

@route("/api/user")
string get_user(i32 id) {
    return "user";
}

@serializable
class User {
public:
    string name;
    i32 age;
};

class Config {
public:
    @required
    string host;

    @default(8080)
    i32 port;
};

void main() {
    auto info = reflect(User);
    if (info.has_decorator("serializable")) {
        // 基于装饰器执行序列化
    }
}
```

**规则**

- 语法为 `@name` 或 `@name(args)`。
- 可出现在函数、类、结构体和字段上。
- 可以叠加多个装饰器。
- 装饰器是编译期元数据，编译器和反射系统都可以读取。
- 装饰器本身不改变核心语言语义，除非某个装饰器被明确定义为具有该作用。
- 文档列出的内建装饰器示例：`@deprecated`、`@inline`、`@serializable`、`@required`、`@default(v)`。
- 自定义装饰器可通过反射 `info.has_decorator("...")` 查询。
- 来源：`language-spec.md` §11.3；`requirements.md` §12。

---

### 7.5 反射 API

**语法**

```xmcpp
auto info = reflect(类型或对象);
info.name();
info.field("字段名");
info.fields();
info.methods();
info.call("方法名", 参数...);
info.call<T>("方法名");
```

**示例**

```xmcpp
struct Point {
    f64 x;
    f64 y;
};

class Counter {
public:
    Counter(i32 v) : value(v) {}
    i32 get() { return value; }
    void add(i32 n) { value += n; }
private:
    i32 value;
};

void main() {
    // 结构体反射
    auto p = Point{1.0, 2.0};
    auto info = reflect(p);

    println(info.name());             // "Point"
    println(info.is_struct());        // true
    println(info.field_count());      // 2

    for (auto field : info.fields()) {
        println(field.name());        // "x", "y"
        println(field.type().name()); // "f64"
    }

    auto x_field = info.field("x");
    println(x_field.get<f64>());      // 1.0
    x_field.set(10.0);
    println(p.x);                     // 10.0

    // 类与方法反射
    auto c = Counter{0};
    auto cinfo = reflect(c);

    for (auto m : cinfo.methods()) {
        println(m.name());
    }

    cinfo.call("add", 5);
    println(cinfo.call<i32>("get"));  // 5
}
```

**规则**

- `reflect(x)` 获取类型或对象的反射信息，反射数据由编译器生成。
- 可获取类型名、种类（`struct` / `class` / `interface` / 内置类型）、字段、方法。
- 可读写字段值（`get<T>()` / `set(v)`），按名称调用方法（`call` / `call<T>`）。
- 反射对编译期已知类型和运行时对象都可用。
- 私有成员也可以通过反射访问（用于序列化、调试等）。
- 性能敏感的热路径应避免大量反射。
- 反射还可以读取装饰器和 tag。
- 来源：`language-spec.md` §11.1；`requirements.md` §11、§12。

---

## 8. 模块与编译期语法

### 8.1 导入导出简写

**语法**

```xmcpp
import module_name;
import module_name as alias;
import "path/to/module" as alias;
import { a, b } from module_name;
import { a as local_a } from module_name;

export 声明;
export { a, b };
```

**示例**

```xmcpp
// 基本导入
import math;
import std.io;
import "./utils";
import "path/to/module";

// 别名导入
import math as m;
import std.io as io;
import "./string_utils" as str;
import "vendor/json" as json;

// 选择性导入
import { add, sub } from math;
import { add as addNum } from math;
import { readFile } from std.fs;

// 导出
export i32 add(i32 a, i32 b) {
    return a + b;
}

export class User {
public:
    string name;
};

export enum Color {
    Red,
    Green,
    Blue
};

export const i32 MAX_SIZE = 100;

export { add, sub };
```

**规则**

- 无 `#include`，`import` / `export` 参考 Node.js。
- 每个源文件就是一个模块，不需要 `module` 声明。
- 支持模块名和路径（相对路径 `./`、`../`；模块名在搜索路径中查找；`std.xxx` 为标准库）。
- `as` 为本地别名，用于解决重名；同一模块可用不同别名多次导入。
- 选择性导入 `import { ... } from ...` 只引入所需符号，并支持对单个符号起别名。
- `export` 标记对外可见项；未导出的内容仅在模块内可见。
- 循环导入会导致编译错误。
- 来源：`requirements.md` §2；`language-overview.md`。

---

### 8.2 编译开关：`#define`、`#const`、`#import`

**语法**

```xmcpp
#define NAME
#define NAME 值
#const NAME 值
#import "file.def"
```

**示例**

```xmcpp
// config.def
#define DEBUG
#define VERSION 2
#define ENABLE_LOG

// main.xmcpp
#import "config.def"

#define LOCAL_FLAG

void main() {
#ifdef DEBUG
    println("debug");
#endif

#if VERSION >= 2
    println("version 2");
#endif
}

#const MAX_CONNECTION 100
#const APP_NAME "xmcpp"
```

**规则**

- 这里只保留用于编译开关的 `#define`，不是通用宏系统：不支持带参数的宏，也不做文本替换。
- `#define` 只支持简单标识符、整数/字符串字面量或 `true`/`false`；不做文本替换。同一来源内允许重复定义，后出现的覆盖前面的；高优先级定义不可被低优先级覆盖。
- `#const` 定义不可覆盖的编译期常量；同名标识符只能出现一次，重复定义会产生编译错误。
- `#import "file.def"` 引入 def 文件中的定义；可多次 `#import` 同一文件，以最后一次为准；`#import` 只用于 def 文件。
- 定义生效优先级从高到低：
  1. 系统级定义（不可修改）
  2. `#const`（唯一、不可覆盖）
  3. 命令行 `-D` 选项
  4. `#import` 引入的 def 文件（按出现顺序）
  5. 源文件中的 `#define`（最低；同文件内后者覆盖前者，但不能覆盖更高优先级定义）
- 与 `language-spec.md` §12 的关系：此处仅保留编译开关用途，不提供 C/C++ 式宏展开能力。
- 来源：`requirements.md` §14；`language-overview.md`。

---

### 8.3 条件编译

**语法**

```xmcpp
#ifdef NAME
#ifndef NAME
#if 条件表达式
#elif 条件表达式
#else
#endif
```

**示例**

```xmcpp
void main() {
#ifdef DEBUG
    println("debug build");
#endif

#ifndef ENABLE_LOG
    // 未定义 ENABLE_LOG 时保留
#endif

#if VERSION >= 2
    println("version 2");
#elif VERSION == 1
    println("version 1");
#else
    println("unknown version");
#endif

#if __VERSION__ >= 100
    // 编译器版本 >= 1.0.0
#endif
}
```

**编译开关方式（feature 开关）**

```xmcpp
// 命令行：xmcpp build --feature=debug --feature=logging
if (feature("debug")) {
    println("debug mode");
}
```

**规则**

- 支持 `#ifdef` / `#ifndef` / `#if` / `#elif` / `#else` / `#endif`。
- 条件为假的代码在编译期丢弃。
- 条件中可以使用 `#define`、`#const` 和系统级定义。
- 除了条件编译指令，也可以通过 `feature("名称")` 配合编译选项控制功能。
- 来源：`requirements.md` §14.5；`language-spec.md` §12。

---

### 8.4 编译期特殊值

**语法**

```xmcpp
__LINE__
__FUNC__
__CLASS__
__FILE__
```

**示例**

```xmcpp
void foo() {
    println(__FUNC__);                // "foo"
    println(__LINE__);                // 当前行号（i32）
    println(__FILE__);                // 当前源文件名
}

T process<T>(T value) {
    println(__FUNC__);                // process<i32> / process<string>
    return value;
}

class Box<T> {
public:
    void show() {
        println(__CLASS__);           // 例如 "Box<i32>"
        println(__FUNC__);            // "show"
    }
};

void main() {
    process<i32>(42);
    process<string>("hi");

    auto b = Box<i32>{};
    b.show();
}
```

**规则**

| 标识符 | 替换为 | 类型 |
|--------|--------|------|
| `__LINE__` | 当前源文件行号 | `i32` |
| `__FUNC__` | 当前函数名 | `string` |
| `__CLASS__` | 当前类名 | `string` |
| `__FILE__` | 当前源文件名 | `string` |

- 普通函数中 `__FUNC__` 为函数名。
- 模板函数中 `__FUNC__` 为 `函数名<实际类型参数>`，例如 `process<i32>`、`max<i32, i64>`。
- 模板类中 `__CLASS__` 为 `类名<实际类型参数>`，例如 `Box<i32>`、`Map<string, i32>`。
- 多个类型参数按声明顺序排列，用逗号分隔。
- 这些值在实例化后确定，每个具体类型组合有自己的值。
- `__CLASS__` 在非成员函数中为空字符串 `""`。
- 不能被 `#define` 或 `#const` 覆盖。
- 来源：`requirements.md` §14.10。

---

### 8.5 系统预定义

**示例**

```xmcpp
void main() {
#ifdef __XMCPP__
    println("running on xmcpp");
#endif

#ifdef __DEBUG__
    println("debug build");
#endif

#if __VERSION__ >= 100
    // 编译器版本 >= 1.0.0
#endif

#ifdef __PLATFORM__
    // 目标平台：linux / windows 等
#endif

#ifdef __ARCH__
    // 目标架构：x86_64 / aarch64 等
#endif
}
```

**规则**

| 名称 | 含义 | 示例 |
|------|------|------|
| `__XMCPP__` | 标识使用 xmcpp 编译器 | 始终定义 |
| `__VERSION__` | 编译器版本 | `100` 表示 1.0.0 |
| `__DEBUG__` | 是否调试构建 | 调试模式时定义 |
| `__PLATFORM__` | 目标平台 | `"macos"` / `"linux"` / `"windows"` |
| `__ARCH__` | 目标架构 | `"x86_64"` / `"aarch64"` 等 |

- 系统级定义由编译器注入。
- 用户不能用 `#define` 或 `#const` 修改它们；尝试覆盖会产生编译错误。
- 可在条件编译中使用。
- 来源：`requirements.md` §14.8。

---

## 9. 组合示例

下面这个示例把多种语法糖放在一起使用（`FileError` 为实现了 `error` 接口的错误类型）：

```xmcpp
import std.io;
import { add, sub } from math;

class FileError impl: error {
public:
    i32 err_code;
    string msg;

    FileError(i32 c, string m) : err_code(c), msg(m) {}

    i32 code() override { return err_code; }
    string message() override { return msg; }
};

@serializable
class User {
public:
    string name `json:"name"`;
    i32 age `json:"age"`;

    User(string n, i32 a) : name(n), age(a) {}

    string greet() {
        return `Hello, ${name} (${age})`;
    }
};

[i32, error] parse_port(string text) {
    if (text == "") {
        return [0, FileError{400, "empty port"}];
    }
    return [i32(text), nil];
}

void main() {
    auto name = "xmcpp";                             // 类型推断
    auto version = 1;
    println(`Hello ${name}, version ${version}`);    // 模板字符串

    auto nums = vector<i32>{1, 2, 3};                // 初始化列表
    auto total = 0;
    for (auto i : 0..nums.size()) {                  // 范围 for + 范围表达式
        total += nums[i];
    }
    println(total);                                  // 6

    auto [port, err] = parse_port("8080");           // 解构 + 多返回值
    if (err) {                                       // 空值判断简写
        println(err.message());
        return;
    }
    auto port_opt = optional<i32>{port};
    println(port_opt ?? 80);                         // 空值合并

    auto user = User{"alice", 18};
    println(user?.greet());                          // 可选链
    println(user.name ?? "anonymous");

    auto values = vector<i32>{...nums, 4, 5};        // 扩展运算符
    println(values.size());                          // 5

    {
        if (values.size() > 3) {
            break;                                   // 块级 break：只跳出这个块
        }
    }
    println("done");
}
```

---

## 10. 边界说明：不属于语法糖的核心特性

以下特性是 xmcpp 的核心语言能力，虽然常与语法糖配合使用，但本身不属于“简写”范畴，详细规则请查阅对应文档：

| 特性 | 说明 | 参考 |
|------|------|------|
| 模块系统 | `import` / `export` 参考 Node.js；每个源文件是一个模块，不需要 `module` 声明 | `language-spec.md` §3 |
| 类型别名 | `type UserId = i64;`，C++ 真别名，与底层类型等同 | `language-spec.md` §2.6；`requirements.md` §3.0 |
| `struct` / `class` / `interface` | `struct` 全 public、可有非虚方法/模板、不支持派生；`class` 成员函数/访问控制/单继承；接口用 `impl:` 实现，编译器按完整签名检查方法，接口类型可用于变量、参数、返回值和字段；二者均可声明 `init` | `language-spec.md` §8；`requirements.md` §6 |
| 泛型与约束 | `T max<T>(T a, T b) where T: Comparable`，单态化生成代码 | `language-spec.md` §9；`requirements.md` §8 |
| `switch` | 支持整数和枚举分支 | `language-spec.md` §6.5；`requirements.md` §7 |
| `error` 接口 | 内建错误接口，包含 `code()` 与 `message()` | `language-spec.md` §10；`requirements.md` §10 |
| 内存模型 | 全堆分配 + 引用计数；不自动处理循环引用 | `language-spec.md` §13；`requirements.md` §4 |
| goroutine 与 channel | 对齐 Go：`go` / `chan` / `select`，G-M-P 调度，`GOMAXPROCS`，启动时只有主线程 | `language-spec.md` §14；`requirements.md` §9 |
| 内建容器与类型 | `string`、`buffer` 是与 `i32` 同类的基础类型；`string` 对齐 Node.js / V8，`buffer` 对齐 Node.js `Buffer`；另有 `vector`、`map`、`set`、`array`、`decimal`、`optional`、`unknown` 等 | `language-spec.md` §4；`requirements.md` §3 |
| 直接执行与 REPL | `xmcpp file.xmcpp`、`xmcpp repl` | `requirements.md` §22 |

---

## 11. 参考文档

- [`docs/requirements.md`](requirements.md)：完整需求文档，§19 为“补充语法糖”主要来源。
- [`docs/language-spec.md`](language-spec.md)：语言规范草案，包含模板字符串、`defer`、`nil`、可变参数、`unknown`、类型转换、指针、`error`、tag、装饰器、反射、lambda、函数引用、运算符重载、并发等细节。
- [`docs/language-overview.md`](language-overview.md)：语言特性概览。
