# xmcpp 需求文档（审核完善版）

**版本**：v0.3  
**日期**：2027-01-02  
**语言名**：xmcpp（项目/仓库名：xmlang）  
**定位**：一种现代、无头文件、无通用宏的 C++ 方言，直接生成 LLVM IR。  
**规范基准**：详细语言规则以 `language-spec.md`（v0.3）为准，本文档描述需求与验收口径。

---

## 1. 设计目标

- 无头文件，仅使用参考 Node.js 的 `import` / `export`；每个源文件就是一个模块，不需要 `module` 声明
- 无通用预处理器宏（不做文本替换）；仅保留编译开关（`#define`/`#const`/`#import`/`#if*`）与编译选项控制条件编译
- `string` 与 `buffer` 都和 `i32` 等一样是内建基础语言类型；`string` 的内存布局和函数全面对齐 Node.js / V8，`buffer` 的内存布局和函数全面对齐 Node.js `Buffer`
- 基础数据结构内建
- 简化泛型（非完整 C++ 模板），支持约束
- 语法糖尽量向 C++ / Go / Node.js 靠拢
- 直接生成 LLVM IR
- 构建产物为单一独立可执行文件（类似 Go 的 `go build`），内嵌运行时与用到的标准库，不依赖额外运行时或动态库
- 全堆分配 + 引用计数 + Go 风格显式指针（无指针运算）
- goroutine 并发，完全对齐 Go：关键字 `go` / `chan` / `select`；调度器、`GOMAXPROCS` 与初始线程也按 Go；I/O 使用普通同步写法
- 优先简单、可预测、易于实现

---

## 2. 模块系统

`import` / `export` 参考 Node.js：每个 `.xmcpp` 源文件就是一个模块，模块名由文件名或导入路径确定。因此不需要 `module` 声明，源文件直接通过 `import` / `export` 组织可见性，并支持别名。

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
export i32 add(i32 a, i32 b) { ... }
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
- 不使用 `module` 声明；文件本身就是模块
- 别名是解决重名的主要手段
- 同一模块可被多次导入（用不同别名）
- 循环导入编译报错

---

## 3. 内建类型

| 类型 | 说明 |
|------|------|
| `bool` | 布尔 |
| `i8` / `i16` / `i32` / `i64` / `i128` | 有符号整数（默认字面量类型 `i32`；没有 `int` 类型） |
| `u8` / `u16` / `u32` / `u64` / `u128` | 无符号整数（没有 `uint` 类型；`u` 后缀表示 `u32`） |
| `byte` | 8 位无符号字节 |
| `char` | 32 位 Unicode 码点 |
| `f64` | 64 位浮点数（仅此一种） |
| `decimal` | 高精度十进制数 |
| `string` | 内建基础类型，与 `i32` 同类；内存布局与 API 对齐 Node.js / V8 字符串 |
| `buffer` | 内建基础类型，与 `i32` 同类；内存布局与 API 对齐 Node.js `Buffer` |
| `array<T, N>` | 静态数组 |
| `vector<T>` | 动态数组 |
| `map<K, V>` | 哈希映射 |
| `set<T>` | 哈希集合 |
| `chan<T>` | Go 风格通道 |
| `optional<T>` | 可选值（值或空） |
| `unknown` | 动态类型 |
| `error` | 内建错误接口（`i32 code(); string message();`） |
| `nil` | 空引用 |
| `enum` | 枚举类型（默认底层类型 `i32`） |

> 类型转换、字面量、运算符优先级、真值判断、相等/引用语义等细节见 `language-spec.md` §2、§4、§5、§13。

### 3.0 类型别名（真别名）

```xmcpp
type UserId = i64;
export type Name = string;
type PointList = vector<Point>;
```

- 类型别名与 C++ 的 `using` / `typedef` 一样，是**真别名**，不是新类型
- 别名与底层类型完全等同，可互换用于声明、赋值、重载决议、转换和泛型实例化
- 与 Go 不同：Go 的 `type UserId i64` 会创建新的具名类型；xmcpp 的 `type UserId = i64` 仍是 `i64`
- 别名不能自己新增方法、构造函数或运算符；这些能力属于底层类型
- 可为内建类型、容器、`chan<T>`、`struct`、`class`、`interface`、`enum`、指针及其他别名起别名
- 别名循环是编译错误
- 泛型类型别名 v0.2 不支持
- 详见 `language-spec.md` §2.6。

### 3.1 字符串

- `string` 是与 `i32`、`bool`、`f64` 同类的内建基础语言类型，不是标准库类
- 不可变；值和 API 全面对齐 Node.js `String`，内存布局对齐 V8
- 编码为 UTF-16 代码单元；纯 Latin-1 字符串可用单字节表示
- `length()` 返回 UTF-16 代码单元数量；索引单位也是 UTF-16 代码单元
- `s[i]` / `at(i)` / `char_at(i)` 返回长度为 1 的 `string`，不返回 `char`
- `s[i]` / `at(i)` 越界为运行时错误（Node.js 此处返回 `undefined`，xmcpp 没有 `undefined`）
- `char_at(i)` 越界返回 `""`，对齐 Node.js；`at(i)` 支持负下标，从末尾计数
- `char_code_at` / `code_point_at` 越界为运行时错误（Node.js 分别返回 `NaN` / `undefined`）
- `slice` 负下标从末尾计数，规范化后若 `end <= start` 返回 `""`；`substring` 负下标钳制为 0，且 `start > end` 时交换参数
- `split("")` 按 UTF-16 代码单元拆分；`limit == 0` 返回空 `vector`
- `replace` 只替换第一处，`replace_all` 替换全部；替换串支持 Node.js 的 `$$` / `$&` / `` $` `` / `$'`
- 范围 `for` 按 Unicode 码点产出 `string`，对齐 Node.js `for...of`
- 表示形式对齐 V8：顺序单字节、顺序双字节、Cons 拼接、Sliced 切片、External、Thin；Cons / Sliced 最小长度 13；xmcpp 仍用引用计数，不用 V8 追踪式 GC
- 支持模板字符串 `` `Hello ${name}` ``（`${expr}` 求值并转换为字符串，可跨行）
- 不提供数字到字符串的隐式 `+` 转换；使用模板字符串或 `string(x)`
- `string` 句柄可为 `nil`（xmcpp 引用模型）；这与 `i32` 不同
- 内建方法对齐 Node.js，名称使用 xmcpp 的 `snake_case`：
  - 静态：`string.from_char_code`、`string.from_code_point`、`string.raw`
  - 访问：`length()`、`at()`、`char_at()`、`char_code_at()`、`code_point_at()`
  - 查找：`includes()`、`starts_with()`、`ends_with()`、`index_of()`、`last_index_of()`
  - 截取：`slice()`、`substring(start, end)`、`split()`、`concat()`
  - 变换：`trim()`、`trim_start()`、`trim_end()`、`to_lower_case()`、`to_upper_case()`、`to_locale_lower_case()`、`to_locale_upper_case()`、`normalize()`、`pad_start()`、`pad_end()`、`repeat()`、`replace()`、`replace_all()`
  - 其它：`locale_compare()`、`is_well_formed()`、`to_well_formed()`、`to_string()`、`value_of()`
- `string.raw(parts, ...subs)` 对应 Node.js `String.raw`；语言没有标签模板，因此显式传入原始片段
- `locale_compare` / `to_locale_*` 使用进程默认 locale；v0.3 不提供额外 locale 参数
- 不提供已废弃的 HTML 包装方法，也不提供 `substr` / `byte_length` / `contains`
- 正则方法 `match` / `match_all` / `search`，以及 `replace` / `split` 的正则重载、函数替换器，等到语言具备正则类型后再提供
- 可安全跨 goroutine 共享
- 详见 `language-spec.md` §4.4。

### 3.2 Buffer

- `buffer` 是与 `i32`、`string` 同类的内建基础语言类型，不是标准库类
- 可变、定长字节序列；内存布局、编码与函数全面对齐 Node.js `Buffer`
- 句柄复制后共享视图；`subarray` 与原 buffer 共享底层字节；`buffer.from(buf)` 复制字节
- `length()` 返回字节数；`buf[i]` 读写一个字节，取值 `0..=255`；越界读写为运行时错误（Node.js 读越界返回 `undefined`、写越界忽略，xmcpp 没有 `undefined`）
- `at(i)` 返回一个 `byte`；负下标从末尾计数，对齐 `Uint8Array.prototype.at`
- 向 `buf[i]` 写入整数时保存 `value & 255`，对齐 Node.js
- 范围 `for` 按字节产出 `byte`，对齐 Node.js `for...of`
- 默认编码 `"utf8"`；支持 Node.js 的 `utf8` / `utf16le` / `ucs2` / `latin1` / `binary` / `ascii` / `base64` / `base64url` / `hex` 及其别名
- 布局：buffer 句柄保存 backing 指针、`byteOffset`、`length`；backing store 保存字节。对应 Node.js `ArrayBuffer` 视图模型；xmcpp 仍用引用计数
- `alloc` 独立分配并填零，不使用池；`alloc_unsafe` / `from` / `concat` 在 `size < pool_size / 2` 时使用内部池，默认 `pool_size` 为 `65536`；`alloc_unsafe_slow` 不使用池
- `alloc_unsafe` / `alloc_unsafe_slow` 可选 `alignment`，对齐 Node.js v26.8.0
- `==` 按字节比较，等价于 `equals`；排序按无符号字节字典序，等价于 `compare`
- 不提供 `buffer` 与 `string` 的隐式转换；使用 `buffer.from(s)` 与 `buf.to_string()`
- `println(buf)` 打印 Node.js inspect 形式 `<Buffer xx xx ...>`，默认最多 50 字节
- 方法名使用 `snake_case`；Node.js 属性改为方法，例如 `length()`、`byte_offset()`
- 静态方法对齐 Node.js：`alloc`、`alloc_unsafe`、`alloc_unsafe_slow`、`from`、`concat`、`compare`、`byte_length`、`string_length`、`copy_bytes_from`、`is_buffer`、`is_encoding`、`is_ascii`、`is_utf8`、`is_latin1`、`atob`、`btoa`、`transcode`，以及常量 `pool_size`、`max_length`、`max_string_length`、`inspect_max_bytes`
- 实例方法对齐 Node.js `Buffer` / `Uint8Array`：索引与 `at`、`set`、`compare`、`copy`、`equals`、`fill`、`includes`、`index_of`、`last_index_of`、`subarray`、`reverse`、`swap16` / `swap32` / `swap64`、`to_string`、`to_json`、`write`、按编码的 `*_slice` / `*_write`，以及全部 `read_*` / `write_*` 数值方法（含 64 位整数与 float/double）
- `includes` / `index_of` / `last_index_of` 支持 `start`、`end` 与 encoding；负 `start` 从末尾计数
- 不提供已废弃的 `new Buffer(...)`、`slice`、`parent`
- 不提供用户侧 `ArrayBuffer` / `Uint8Array`、`Blob` / `File`、`keys` / `values` / `entries` 迭代器对象
- `buffer` 句柄可为 `nil`（xmcpp 引用模型）；这与 `i32` 不同
- `buffer` 可变；跨 goroutine 共享时需同步，或先复制
- 详见 `language-spec.md` §4.5。

### 3.3 数组与集合

- 静态数组 `array<T, N>`：编译期固定长度，无 `push`/`pop`
- 动态数组 `vector<T>`：`push`、`pop`、`size`、`resize`、`clear`、`contains`、`map`、`filter`、`for_each`、`clone`
- `map<K, V>`：`m[k]`（缺失为运行时错误）、`get(k) -> optional<V>`、`insert`、`contains`、`remove`、`size`、`clear`
- `set<T>`：`insert`、`contains`、`remove`、`size`、`clear`
- 遍历统一使用 C++ 风格 `for (auto x : container)`；`map` 遍历项包含 `.key` / `.value`（可按 `auto [k, v]` 解构）；`map`/`set` 遍历顺序未定义
- 集合均为堆分配引用类型；`clone()` 复制容器结构
- 详细 API 见 `language-spec.md` §4.6。

### 3.4 枚举（不可变 + 可遍历）

枚举值在定义后不可修改。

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
```

#### 作为函数参数

枚举类型可以直接作为函数参数和返回值。

```xmcpp
void set_color(Color c) {
    if (c == Color.Red) {
        println("red");
    }
}

Status check(i32 code) {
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
i32 code = i32(s);          // 404
```

#### 遍历枚举

```xmcpp
for (auto c : Color) {
    println(c);             // 依次输出 Red, Green, Blue
}

for (auto s : Status) {
    println(s);             // Ok, NotFound, Error
    println(i32(s));
}
```

#### 规则

- 枚举成员是编译期常量，不可赋值修改
- 默认底层类型为 `i32`，可通过 `enum Name : Type` 指定其他整数类型
- 未显式赋值时从 0 自动递增；显式值在同一枚举内必须唯一（重复值编译错误）
- 支持 `for (auto x : EnumName)` 按声明顺序遍历所有成员
- 可通过 `i32(enum_value)` 转换为底层整数（非 `i32` 底层类型使用对应类型转换）
- `c.name()` 获取成员名，`Color.name()` 获取类型名；可通过反射获取枚举信息
- `switch` 支持枚举分支；重复的 `case` 为编译错误
- 枚举可用作函数参数、返回值和重载区分类型；与普通类型一样按值传递

### 3.5 常量（不可修改）

```xmcpp
const i32 MAX_SIZE = 100;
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

export const i32 MAX_SIZE = 100;
export const string APP_NAME = "xmcpp";
```

- 枚举和常量都可以用 `export` 导出
- 其他模块导入后可直接使用

#### 获取名称

```xmcpp
Color c = Color.Red;

string enum_name = c.name();           // "Red"
string type_name = Color.name();       // "Color"

const i32 MAX_SIZE = 100;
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
| 用途 | 编译期开关常量 | 语言级常量 |
| 阶段 | 预处理/编译期开关 | 类型系统 |
| 作用域 | 编译期条件与定义 | 正常词法作用域 |
| 能否参与普通表达式 | 否（仅用于条件编译/定义） | 是 |
| 是否可重复定义 | 否（同名重复即编译错误） | 同一作用域内不可重复声明 |

`const` 变量必须在定义时初始化，尝试修改会产生编译错误；`#const` 规则见 §14.7。

---

### 3.6 optional<T> 与 unknown

- `optional<T>`：持有类型 `T` 的值或为空；`optional<T>{value}`、`optional<T>{}` 或 `nil` 表示空
- 方法：`has_value() -> bool`、`value() -> T`（空时运行时错误）、`value_or(default) -> T`
- 条件中为真当且仅当有值；支持 `opt ?? default`；与 `nil` 可比较
- `unknown`：可持有任意类型的引用类型；`x.is<T>() -> bool`、`x.as<T>() -> optional<T>`（类型不匹配时为空）
- `T(x)` 从 `unknown` 转换要求动态类型匹配，否则运行时错误
- 详见 `language-spec.md` §4.7、§4.8。

---

## 4. 内存模型

- 所有用户数据在堆上（包括局部变量、临时值、引用类型参数与返回值）；调用栈只保存控制信息与引用句柄
- 值类型：`bool`、定宽整数、`byte`、`char`、`f64`，具有值语义；实现可在证明安全时放入寄存器或内联
- 引用类型：`string`、`buffer`、`decimal`、`array`、`vector`、`map`、`set`、`optional`、`unknown`、`chan<T>`、`struct`/`class` 对象、接口、函数引用、lambda；复制引用会递增引用计数，赋值/传参复制句柄（对象共享）
- 引用计数管理引用类型（智能指针风格）；引用计数为 0 时释放对象
- `string` 不可变，堆表示对齐 V8（顺序、Cons、Sliced 等）；`buffer` 可变，布局对齐 Node.js `Buffer` 视图与分配池；容器可变且按引用共享，提供 `clone()`
- 线程本地分配（参考 tcmalloc）；跨线程共享对象时引用计数为原子操作
- 函数参数一律传值（值类型复制值；引用类型复制引用句柄；指针复制指针值）
- 引用计数不自动处理循环引用（v0.3 明确为已知限制，后续可加弱引用或周期检测）
- 对象销毁：引用计数归零时，`class` 对象先执行析构函数 `~ClassName()`，再释放内存；`struct` 无析构函数
- 不支持 C 风格指针运算（`p++`、`p + 1` 禁止）；支持 Go 风格显式指针（见 §5）
- 详见 `language-spec.md` §13。

---

## 5. 指针（Go 风格）

- 支持 `T*`、`&expr`、`*p`、`p->member`（等价于 `(*p).member`）
- 指针可为 `nil`
- 不支持指针运算
- 与引用类型共存；指针指向堆对象时参与引用计数
- 多数场景优先使用引用/对象；需要显式可选或可变共享语义时使用指针
- 详见 `language-spec.md` §13.1。

---

## 6. 类与结构体

### struct
- 可包含数据成员、成员函数、构造函数、`static` 成员与 `init` 块
- 所有数据成员和方法都是 `public`；不允许 `public:` / `protected:` / `private:`
- 不支持派生/继承，也不实现接口（不能写 `:` 或 `impl:`）
- 成员函数**不是虚函数**；禁止 `virtual` / `override` / `final`；调用按静态派发
- 支持模板/泛型（`struct Box<T> { T value; T get() { return value; } }`）
- 未声明构造函数时使用聚合初始化 `Point{1.0, 2.0}` 或 `Point p = {1.0, 2.0}`；声明构造函数后 `Point(args)` / `Point{args}` 调用构造函数
- 一旦声明任意构造函数，不再使用按字段顺序的聚合初始化；`Point{args}` 必须匹配某个构造函数
- 无析构函数
- 成员函数可在 `struct` 内定义，或在同一源文件类外定义（规则同 class 的 `Type::method`）
- 堆分配、引用计数、引用语义（复制变量复制句柄）
- 需要访问控制、继承或接口实现时使用 `class`
- 详见 `language-spec.md` §8.1。

### class
- 数据成员 + 成员函数；支持构造函数重载、析构函数 `~ClassName()`
- 访问控制：`public` / `protected` / `private`，默认 `private`
- 所有成员函数默认虚函数；`override` 可选但推荐；`final` 可阻止继承/重写
- 构造：`T(args)` 与 `T{args}` 均可调用构造函数；字段可用默认初始化器 `i32 count = 0;`
- 析构：`~ClassName() { ... }`，对象引用计数归零时调用
- `this` 指向当前对象；支持 `static` 成员/方法与 `const` 成员函数
- 支持单继承（`class Derived : Base`）；`:` 后只能是基类，不能写接口
- 基类构造函数在初始化列表中调用（`Derived(...) : Base(args), field(...) {}`）；`super.method(...)` 调用基类实现
- 实现接口使用 `impl:`：`class Circle impl: Drawable, Printable`；同时继承并实现接口：`class a : parentClass impl: IColor, ICapture {}`
- 不支持多继承类；v0.2 不支持抽象类/抽象方法，抽象契约使用接口表达
- 详见 `language-spec.md` §8.2、§8.3、§8.4、§8.5。

### 接口
- 接口的作用是让编译器检查：实现方是否实现了接口里声明的全部方法
- `interface` 只声明方法签名（无数据成员、无构造函数、无方法体、无默认实现），接口声明本身不生成方法实现
- 所有接口方法均为 public
- `class` 用 `impl:` 实现一个或多个接口，并必须实现全部方法；缺方法或签名不匹配则编译失败
- 方法匹配要比对：方法名、参数类型及顺序、返回类型、`const` 限定
- 派生类自动获得基类已经实现的接口；再次写在 `impl:` 中允许，但不是必须
- 基类上的方法可以满足派生类需要实现的接口方法
- 仅实现接口：`class Circle impl: Drawable, Printable`
- 单继承并实现接口：`class a : parentClass impl: IColor, ICapture {}`
- 把接口写在 `:` 之后（如 `class Circle : Drawable`）是编译错误
- `struct` 不能实现接口，也不能赋给接口类型
- 支持接口类型的变量、参数、返回值和字段；只有通过 `impl:` 实现了该接口（含从基类继承）的类对象，才能存入这些位置
- 接口声明本身不生成方法实现；通过接口类型调用方法时，按具体对象的类查找并执行实现类上的对应方法
- 接口值是引用类型，持有具体对象的引用
- 内建 `error` 接口同样要求 `impl: error`（或从已实现该接口的基类继承），并提供匹配的 `code()` / `message()`；仅有这两个方法但未写 `impl: error`，不能当作 `error` 使用
- 详见 `language-spec.md` §8.5、§10.1。

### 继承
- 支持单继承（class 继承 class）
- 多接口实现使用 `impl:`，不是多继承
- 基类引用可指向派生类对象并动态派发；派生类构造前先构造基类
- `struct` 不支持派生
- 详见 `language-spec.md` §8.4、§8.5。

### `init` 初始化块
- `class` 与 `struct` 都可声明一个或多个 `init { ... }`
- `init` 在构造函数体**之前**执行
- 构造顺序：基类构造完成（若有）→ 初始化列表/字段默认值 → 本类型 `init` 块（声明顺序）→ 构造函数体
- 无构造函数的 `struct` 聚合初始化在字段赋值后也会执行 `init`
- `init` 无参数、不可重载、不可显式调用；可使用 `this` 与已初始化字段
- 每个构造函数（含隐式默认构造）都会执行同一组 `init` 块
- 详见 `language-spec.md` §8.6。

---

## 7. 函数与控制流

### 7.1 函数

- C++ 风格定义：`i32 add(i32 a, i32 b)`；无 `fn` 关键字
- 参数重载：按参数类型区分；仅返回类型不同不能区分重载；重载决议尽量遵循 C++ 规则
- 可变参数 `...args`：必须位于参数表末尾，收集为 `vector`；所有实参同类型时为 `vector<T>`，否则为 `vector<unknown>`；调用处可用 `f(...v)` 展开
- lambda：`[capture](params) -> ReturnType { body }`；捕获 `[]`、`[&]`、`[=]`、`[x, &y]`、`[this]`；返回类型可推断
- 函数引用与成员函数引用：`&func`、`&Class::method`；成员函数引用用 `(obj.*ref)(args...)` 调用
- 运算符重载：成员或自由函数，至少一个操作数为用户定义类型；内置类型运算符不可改变
- 支持默认参数；命名参数 v0.2 不支持；支持函数前置声明
- 详见 `language-spec.md` §5.7、§5.8、§5.9、§7。

### 7.2 控制流

- `if` / `else if` / `else`；条件必须为 `bool`，或引用类型/接口/`optional<T>`（非 `nil`/有值时为真）；数值类型不可隐式转 `bool`
- `if (auto n = expr)` 条件声明：`expr` 为 `optional<T>` 时，`n` 在真分支中为解包后的 `T`；否则 `n` 为 `expr` 的类型
- `while (cond) { ... }`、`do { ... } while (cond);`
- 传统 `for (init; cond; step) { ... }` 与范围 `for (auto x : container) { ... }`
- 范围 `for` 支持 `array`、`vector`、`map`（项含 `.key`/`.value`）、`set`、`string`（按码点产出 `string`）、`buffer`（按字节产出 `byte`）、范围表达式（`a..b`、`a..=b`）和枚举（声明顺序）
- `switch (expr) { case v: ...; default: ... }`：支持整数和枚举；`case` 值为编译期常量且唯一；不会隐式贯穿（无 fallthrough）；`break` 退出 `switch`
- `continue` 仅可用于循环；`break` 跳出最近循环/`switch`/普通块；`out;` / `out label;` 跳出最近/指定标签的 `{}` 块
- 多返回值：`[T1, T2, ...] f(...)` + `return [v1, v2, ...]`，用 `auto [r1, r2] = f(...)` 解构接收
- 解构：`auto [a, b] = ...`（按位置/字段顺序）、`auto {name, age} = obj`（按字段名）
- 详见 `language-spec.md` §6。

### 7.3 defer 与资源清理

- `defer expr;` 在当前**所在块**退出时执行（正常退出、`return`、`break`、`out` 或异常）
- 同一作用域内多个 `defer` 按 LIFO 顺序执行；函数体内的 `defer` 在函数返回时执行
- 返回表达式先求值，再执行 `defer`
- 异常时 `defer` 仍执行；`out` 跳出块时块内 `defer` 仍执行
- 详见 `language-spec.md` §6.9。

---

## 8. 泛型

- 简化泛型 + 约束；无 SFINAE、无模板元编程
- 泛型函数/类/结构体语法：`T max<T>(T a, T b) where T: Comparable { ... }`、`class Box<T> { ... }`、`struct Pair<T> { T first; T second; }`
- 类型参数可显式指定（`max<i32>(1, 2)`）或从实参推断（`max("a", "b")`）
- 内置约束（v0.2）：
  - `Equatable`：`==`、`!=`
  - `Comparable`：`Equatable` + `<`、`<=`、`>`、`>=`
  - `Hashable`：`Equatable` + 可作为 `map`/`set` 键
  - `Numeric`：`+ - * / %`、一元 `-`、比较
- 约束子句：`where T: Constraint1 + Constraint2`；多类型参数：`where K: Hashable, V: Equatable`
- 约束在实例化点检查，不满足为编译错误
- 泛型方法可在泛型类上追加类型参数
- 泛型反射：`reflect(Box<i32>).name()` 为 `"Box<i32>"`；`__FUNC__`/`__CLASS__` 带具体类型参数
- 详见 `language-spec.md` §9。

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

- 完全对齐 Go 的 goroutine：关键字 `go`、`chan`、`select`；去掉 `async`、`await`、`yield`、`Promise`
- `go f(...)` 启动新的 goroutine；任意普通函数、方法和 lambda 都可以这样启动，没有函数颜色
- `go` 调用的返回值被丢弃；要把结果传回，使用 channel
- `chan<T>` 对应 Go 的 `chan T`；`<-chan<T>` 只收，`chan<-<T>` 只发
- `make(chan<T>)` 创建无缓冲 channel；`make(chan<T>, n)` 创建容量为 `n` 的有缓冲 channel
- `ch <- v` 发送；`<-ch` 接收；`auto [v, ok] = <-ch` 对应 Go 的 comma-ok 接收
- `close(ch)` 关闭 channel；关闭后仍可取出剩余值，再接收得到零值和 `ok == false`
- `for (auto v : ch)` 持续接收，直到 channel 关闭且取空
- `select` 等待多个 channel 操作，规则与 Go 相同；可带 `default`
- I/O、channel、`select` 在源码里写成普通阻塞调用
- 网络 I/O 走 netpoller：只挂起当前 goroutine，工作线程去跑其他就绪 goroutine
- 文件等阻塞系统调用对齐 Go：该 OS 线程可以在内核中阻塞，且不计入 `GOMAXPROCS`；运行时可再拉起线程继续跑其他 goroutine
- 调度完全对齐 Go 的 G-M-P：G 是 goroutine，M 是 OS 线程，P 是执行用户代码所需的处理器上下文；P 的数量等于 `GOMAXPROCS`
- `GOMAXPROCS`：环境变量为正整数时用该值，且不自动更新；否则默认取逻辑 CPU 数、进程 CPU 亲和性掩码数量，以及 Linux 上 cgroup CPU 配额/周期向上取整后的值三者的较小值；配额小于 2 时先提到 2；默认值不低于 2，除非逻辑 CPU 数或 CPU 亲和性掩码数量少于 2。未手动设置时，运行时最多每秒检查一次 CPU 数、亲和性或配额变化并刷新默认值，空闲时可更少
- 初始线程对齐 Go：进程启动时只有主线程；启动时创建 `GOMAXPROCS` 个 P，主线程持有第一个 P；第一个 goroutine 完成运行时启动后进入用户 `main`
- 额外工作线程按需创建，启动时不会按 CPU 数预创建线程池；另有一个不持有 P 的系统监控线程，职责对齐 Go 的 `sysmon`
- 阻塞在系统调用中的线程不计入 `GOMAXPROCS`；OS 线程数可以超过 `GOMAXPROCS`，上限 10000
- 每个 P 有本地运行队列，另有全局队列；空闲 P 按本地、全局、再从其他 P 偷约一半任务的顺序取活
- goroutine 初始栈最小 2 KiB，按需复制增长；约 10 ms 未让出的 goroutine 由系统监控线程请求抢占
- `main` 本身是一个 goroutine；`main` 返回后进程退出，不等待其他 goroutine
- channel 是主要通信与同步原语；禁止无同步的并发写共享对象
- `Mutex` / `WaitGroup` 等规划为 `std.sync`，对照 Go 的 `sync`，不是语言关键字
- 详见 `language-spec.md` §14。

---

## 10. 错误处理

- 内建 `error` 接口：`i32 code(); string message();`；类必须写 `impl: error`（或继承已实现该接口的基类），并提供匹配的 `code()` / `message()`，才能作为 `error` 使用
- 标准错误类型 `Error(string message)`：`class Error impl: error`，`code()` 返回 0；文件等标准库错误使用各自的错误类型（如 `FileError impl: error`）
- `throw expr` 抛出异常（任意引用类型）；`try` / `catch (T e)` / `catch (error e)` / `catch (...)` / `finally`
- `catch` 按类型匹配，最派生类型优先；`catch (...)` 捕获所有且必须最后
- `catch` 中可用 `throw;` 重新抛出当前异常
- `finally` 无论正常返回、`return` 或异常都会执行，在匹配的 `catch` 之后、离开 try 语句之前执行
- 异常时 `defer` 仍执行；未捕获异常终止当前 goroutine（在 `main` 中则终止程序）
- 也允许函数返回 `[T, error]` 或 `optional<T>` 表示失败（三种风格并存）
- 详见 `language-spec.md` §10。

---

## 11. 反射

- `reflect(type_or_value)` 获取 `TypeInfo`；编译器生成反射数据，无需外部工具
- 类型信息：`name()`、`kind()`、`is_struct()`/`is_class()`/`is_interface()`/`is_enum()`/`is_builtin()`、`field_count()`、`fields()`、`field(name)`、`methods()`、`method(name)`、`members()`（枚举）
- 字段读写：`FieldInfo.name()`、`type()`、`get<T>()`、`set(value)`、`tag(key)`
- 方法调用：`info.call(name, args...)`、`info.call<T>(name, args...)`
- 元数据：`has_decorator(name)`、`get_decorator(name)`
- 缺失字段/方法返回 `nil`；未知方法调用或类型不匹配的 `set` 为运行时错误
- 支持用户定义类型（struct/class/interface/enum）、内建容器、常量、运行时对象
- 反射访问 private 成员是允许的（用于序列化、调试等）；性能敏感路径避免大量反射
- 详见 `language-spec.md` §11.1。

---

## 12. 装饰器与 Tag

- 装饰器：`@name` / `@name(args)`，可叠加，附加在函数、类、结构体、接口、枚举、方法和字段上
- 内置装饰器：`@deprecated`（使用告警）、`@inline`（内联提示）、`@serializable`（启用基于反射的序列化）、`@required`（反序列化时必填）、`@default(v)`（字段默认值）
- 自定义装饰器：未内建的 `@name` / `@name(args)` 作为编译期元数据记录，可通过 `has_decorator` / `get_decorator` 查询
- 装饰器参数必须为编译期常量；装饰器默认不改变核心语义，除非内置装饰器或工具解释
- Go 风格字段 tag：`` `json:"name" xml:"user_name"` ``，键值对空格分隔；可通过 `FieldInfo.tag(key)` 读取，缺失返回 `nil`
- 约定：`json:"-"` 表示 JSON 忽略该字段；`omitempty` 表示空值省略（由 `std.json` 实现）
- tag 可用于 `struct` 和 `class` 字段；可与装饰器组合
- 详见 `language-spec.md` §11.2、§11.3。

---

## 13. 类型转换

- Go 风格：`T(value)`；显式转换，不相关类型之间不隐式转换
- 数值转换遵循截断（向零）/常规舍入规则；整数字面量必须适配目标类型
- 字符串与数字之间解析或格式化；非法解析为运行时错误
- `string(x)` 转换基础类型（含 `char`）、枚举和字符串；`char(s)` 要求 `s` 是单码点 `string`
- `buffer` 与 `string` 不隐式互转；使用 `buffer.from(s)` 与 `buf.to_string()`
- `i32(enum_value)` 将 `i32` 底层枚举转为底层整数
- 从 `unknown` 转换要求动态类型匹配，否则运行时错误；也可用 `x.is<T>()` / `x.as<T>()`
- 数值类型不可隐式转 `bool`；整数拓宽在无损时可隐式，窄化为显式转换
- 详见 `language-spec.md` §4.11。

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
- `#define NAME` 等价于 `#define NAME 1`；`#define NAME value` 支持整数或字符串字面量（以及 `true`/`false`）
- 同一作用域内**允许重复定义**，后出现的 `#define` 覆盖前面的 `#define`
- 不支持带参数的宏，不支持文本替换、字符串化、token 拼接
- `#const` 定义不可覆盖的编译期常量（见 §14.7）

### 14.2 def 定义文件

专门用于集中存放编译开关的文件，扩展名为 `.def`。

**config.def**
```
#define DEBUG
#define VERSION 2
#define ENABLE_LOG
```

在源文件中通过 `#import` 引入：

```xmcpp
#import "config.def"

void main() {
#ifdef DEBUG
    println("debug");
#endif

#if VERSION >= 2
    println("version 2");
#endif
}
```

### 14.3 #import 规则

- `#import "file.def"` 引入定义文件
- 只处理文件中的 `#define`、`#const`（以及其他条件编译指令/注释）
- 可以多次 `#import` 同一文件（以最后一次处理结果为准）
- 查找路径：当前目录、编译选项指定的搜索路径
- `#import` 只用于 def 文件，不用于普通源码
- def 文件支持 `//` 和 `/* */` 注释；可嵌套 `#import` 其他 def 文件

### 14.4 覆盖顺序

定义优先级从高到低（高优先级不能被低优先级覆盖）：

1. 系统级定义（最高，不可修改）
2. `#const`（唯一，不可覆盖）
3. 编译命令行传入的 `-D` 选项
4. `#import` 引入的 def 文件（按出现顺序，后者覆盖前者）
5. 源文件中的 `#define`（最低；同文件内后者覆盖前者）

### 14.5 条件编译指令

支持：

- `#ifdef` / `#ifndef`
- `#if` / `#elif` / `#else` / `#endif`

条件为假的代码在编译期丢弃。指令可嵌套；`#elif`/`#else`/`#endif` 必须与对应 `#if*` 匹配，否则编译错误。

### 14.6 #if 表达式语法

- 支持整数/字符串/布尔字面量、已定义名称、`defined(NAME)`
- 运算符：`!`、`+ - * / %`、`== != < <= > >=`、`&& ||`、括号
- `#ifdef NAME` 等价于 `#if defined(NAME)`；`#ifndef NAME` 等价于 `#if !defined(NAME)`
- 条件按当前生效定义（遵循 §14.11 优先级）求值
- 示例：`#if VERSION >= 2 && defined(ENABLE_LOG)`、`#if __PLATFORM__ == "linux"`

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
| `__PLATFORM__` | 目标平台 | `"macos"` / `"linux"` / `"windows"` |
| `__ARCH__` | 目标架构 | `"x86_64"` / `"aarch64"` 等 |

#### 规则

- 系统级定义由编译器注入
- 用户不能用 `#define` 或 `#const` 修改它们
- 尝试覆盖 → 编译错误
- 可在条件编译中使用：

```xmcpp
void main() {
#ifdef __DEBUG__
    println("debug build");
#endif

#if __VERSION__ >= 100
    // ...
#endif
}
```

### 14.9 feature 开关与命令行 -D

- `xmcpp build --feature=debug --feature=logging` 启用特性开关
- 代码中 `feature("debug")` 为编译期内建函数，返回 `bool`：对应 feature 启用时为 `true`，否则为 `false`
- `-D NAME` 或 `-D NAME=value` 从命令行定义编译开关；优先级见 §14.11
- feature 开关与 `-D` 定义相互独立，可同时使用

### 14.10 编译期特殊值

以下标识符在编译时被替换为当前上下文的对应值：

| 标识符 | 替换为 | 类型 |
|--------|--------|------|
| `__LINE__` | 当前源文件行号 | `i32` |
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
public:
    void show() {
        println(__CLASS__);  // Box<i32> 实例中为 "Box<i32>"
        println(__FUNC__);   // "show"
    }
};

void main() {
    auto b = Box<i32>{};
    b.show();                // __CLASS__ → "Box<i32>"
}
```

#### 规则

- 普通函数：`__FUNC__` 为函数名
- 模板函数：`__FUNC__` 为 `函数名<实际类型参数>`，例如 `process<i32>`、`max<i32, i64>`
- 模板类：`__CLASS__` 为 `类名<实际类型参数>`，例如 `Box<i32>`、`Map<string, i32>`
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
5. **源文件中的 `#define`**（最低；同文件内后者覆盖前者，但不能覆盖更高优先级定义）

---

## 15. 标准库轮廓

默认库源码位于仓库 `langlib/`（对应 Go 的 `src/` 标准库树），全部用 xmcpp 实现；实现时对照 Go 标准库源码再转换。用户通过 `std.<name>` 导入；用到的模块与运行时一起静态链接进独立可执行文件。

建议内建或标准库提供（均通过 `std.<name>` 导入）：

- `std.io`：`println`、`print`、`eprint`、`eprintln`、`read_line`、`try_read_line`、`prompt`
- `std.console`：控制台对象与标准流（`Console`、`ConsoleFile`、`std_in`/`std_out`/`std_err`、终端检测、清屏）
- `std.fs`：文件操作；`File`、`open(path, mode="r")`、`readFile(path)`、`writeFile(path, data)`；`File` 方法 `read_all()`、`read_line()`、`write(s)`、`close()`；失败抛出实现 `error` 的 `FileError`
- `std.math`：常用数学函数（`abs`、`min`、`max`、`sqrt`、`pow`、`sin`、`cos`、`tan`、`floor`、`ceil`、`round`，常量 `PI`）
- `std.string`：字符串工具（Node.js `String` 未覆盖的辅助函数，如 `is_blank`、`join`）
- `std.collections`：额外集合算法（`sort`、`reverse`、`find` 等）
- `std.json`：基于反射与字段 tag 的 JSON 序列化/反序列化（`to_json`、`from_json<T>`）
- `std.http`：HTTP 客户端（如 `http.get(url) -> Response`；阻塞调用，挂起当前 goroutine；v0.2 可选/规划）
- `std.sync`：`Mutex`、`WaitGroup` 等，对照 Go `sync`（规划）
- `std.env`：`args() -> vector<string>`、`exit(code)`
- `std.error`：`Error`、`IoError`

标准错误：`Error(string message)` 实现内建 `error` 接口（`code()` 返回 0）；控制台失败使用 `IoError`。`print` / `println` / `eprintln` 作为预置名字，无需先导入即可使用。`println` 支持任意可打印值，多个参数按序拼接且不额外加空格；用户类型可定义 `to_string()` 供打印/模板字符串使用。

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
- `lib/`：存放第三方库或本地依赖包；可通过 `import` 引用，编译时自动加入模块搜索路径；第三方包遵循相同模块规则
- `dist/`：编译生成的独立可执行文件（以及按需保留的中间文件）
- 其他目录可按需扩展

### 16.2 程序入口

- 程序从 `main` 函数开始执行
- 允许的 `main` 签名：`void main()`、`i32 main()`；`main` 本身作为 goroutine 运行
- `i32 main()` 的返回值作为进程退出码（0 表示成功，非 0 表示失败）
- 命令行参数通过 `std.env.args()` 获取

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

> 配置中 `[project].entry` 指定默认单入口；需要多入口时使用 `[[targets]]` 列表。两者同时存在时，`[[targets]]` 优先；若命令行指定了入口文件，则覆盖配置。

#### 规则

- 每个入口文件必须包含一个 `main`
- 一次编译可包含多个入口，互不影响
- 每个入口生成一个独立的可执行文件
- 每个可执行文件都是**单一独立文件**（类似 Go 的 `go build` 产物）：运行时、用到的标准库与反射元数据在链接阶段静态并入可执行文件，不依赖额外的运行时、虚拟机、解释器或动态库（如 `.so`/`.dll`/`.dylib`，操作系统基础系统库除外）
- 生成的单个可执行文件可直接拷贝到同平台（同操作系统与 CPU 架构）的其他机器运行，无需安装 xmcpp 或额外运行环境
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

---

## 17. 编译与工具

- 源文件扩展名：`.xmcpp`；def 文件扩展名：`.def`
- 编译流程：`.xmcpp` → LLVM IR（`.ll`）→ 目标代码 → 链接（静态并入 xmcpp 运行时与所用标准库）→ 单一独立可执行文件
- 编译产物类似 Go 的构建结果：每个入口生成一个可单独分发的可执行文件，内嵌运行时（引用计数、分配器、异常、goroutine 调度、channel 等）与反射元数据；除操作系统基础系统库外不依赖任何外部运行时或动态库
- 基本编译选项：优化级别、模块搜索路径、feature 开关（`--feature`）、`-D` 编译开关、`-o` 输出路径、`--emit-llvm`
- `xmcpp run <file.xmcpp>` 直接运行（内部可生成临时独立可执行文件或使用 JIT，执行后清理）；`xmcpp repl` 交互模式（详见 §22）
- 诊断信息包含文件、行号、列号与错误/警告级别；`--warnings-as-errors` 可将警告升级为错误
- 提供可选的包描述文件 `xmcpp.toml`（见 §16）
- 工具链应提供确定的退出码：0 成功，非 0 失败（具体错误分类可由实现定义）

---

## 18. 已知限制与后续扩展

- 引用计数不自动回收循环引用（后续可加弱引用/周期检测）
- 无指针运算（仅 Go 风格指针）
- 泛型能力弱于 C++ 模板（无 SFINAE/模板元编程）
- 无传统头文件兼容模式（可作为未来选项）
- 并发模型对齐 Go goroutine / `chan` / `select`，调度与初始线程也按 Go；`std.sync` 锁原语与取消/超时仍属后续扩展
- 无抽象类/抽象方法（使用接口表达抽象契约）；无多重类继承
- 命名参数、泛型类型别名 v0.2 不支持；默认参数已支持
- 类型别名是 C++ 风格真别名，不是 Go 风格的新类型
- 无包管理器（后续版本提供）

---

## 19. 补充语法糖（参考 C++ / Node.js / Go）

以下语法糖用于提升日常编写体验，语义尽量贴近这三门语言。

### 19.1 短变量声明（不支持）

xmcpp **不支持** Go 风格的 `:=` 短变量声明；请使用 `auto`：

```xmcpp
auto name = "xmcpp";
auto count = 0;
auto point = Point{1.0, 2.0};
```

- `:=` 会产生编译错误：`':=' is not supported; use 'auto x = ...'`
- 变量类型由右侧表达式推断

### 19.2 解构赋值（参考 Node.js）

```xmcpp
auto [a, b, c] = vector<i32>{1, 2, 3};
auto [x, y] = Point{10, 20};          // 按字段顺序

auto {name, age} = user;              // 按字段名（对象解构）
```

### 19.3 多返回值（参考 Go）

```xmcpp
[i32, error] divide(i32 a, i32 b) {
    if (b == 0) return [0, Error{"div by zero"}];
    return [a / b, nil];
}

auto [result, err] = divide(10, 2);
if (err != nil) { ... }
```

- 用 `[T1, T2, ...]` 表示多返回值
- 可用解构接收

### 19.4 可选链与空值合并（参考 Node.js）

```xmcpp
auto len = user?.name?.length();     // optional<i32>：任一环为 nil 则为空
auto port = config.port ?? 8080;      // 为 nil/空时使用默认值
auto name = user?.name ?? "anonymous";
```

- `?.` 最终返回引用类型时为可空引用；返回值类型（如 `i32`）时为 `optional<T>`

### 19.5 扩展运算符（参考 Node.js）

```xmcpp
auto v1 = vector<i32>{1, 2, 3};
auto v2 = vector<i32>{...v1, 4, 5};   // {1, 2, 3, 4, 5}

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
    .to_lower_case()
    .replace("world", "xmcpp");
```

### 19.8 空值判断简写

```xmcpp
if (err) { ... }          // 等价于 if (err != nil)
if (!user) { ... }        // 等价于 if (user == nil)
```

### 19.9 初始化列表（参考 C++）

```xmcpp
vector<i32> v{1, 2, 3, 4};
Point p{1.0, 2.0};
map<string, i32> m{{"a", 1}, {"b", 2}};
```

### 19.10 条件声明（if 内联声明）

```xmcpp
unknown x = get_something();
if (auto n = x.as<i32>()) {
    println(n);             // n 是解包后的 i32，仅在条件为真时可用
}
```

- `if (auto n = expr)` 声明 `n`，作用域限于该 `if`/`else` 语句
- 当 `expr` 为 `optional<T>` 时，`n` 在真分支中为解包后的 `T`（条件为真表示 optional 有值）
- 当 `expr` 为其他可判断真值的类型（`bool`、引用/指针/接口等）时，`n` 的类型就是 `expr` 的类型
- 等价于先声明再判断非空/非 nil；常用作安全类型转换与空值检查

---

### 19.11 块级 break

`{ break; }` 用于提前跳出**当前语句块**（不仅限于循环）。

```xmcpp
void process(i32 x) {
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
  - `break`：跳出最近循环 / `switch` / 普通 `{}` 块，不能带标签
  - `out`：专用于语句块，默认跳出最近 `{}` 块，并支持 `out label;` 带标签跳出
- 在循环体块中使用 `out;` 只退出当前迭代的循环体块（相当于结束本次迭代，不是退出整个循环）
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

### 19.13 `nameof` 标识符名

```xmcpp
const i32 MAX_SIZE = 100;
string name = nameof(MAX_SIZE);      // "MAX_SIZE"
```

- `nameof(identifier)` 在编译期返回标识符名称字符串，不计算参数值
- 支持常量、变量、函数、类型和字段；也可用 `reflect(x).name()` 获取元数据
- 详见 `language-spec.md` §5.11

以上语法糖均为可选增强，不改变核心语义，实现时可分阶段支持。

## 20. 相关文件

- 语言规范：`docs/language-spec.md`
- 需求文档：`docs/requirements.md`
- 语法糖说明：`docs/syntactic-sugar.md`
- 语言概览：`docs/language-overview.md`
- 架构设计：`docs/architecture.md`
- 实现计划：`docs/implementation-plan.md`
- 工程结构：`docs/project-structure.md`
- 项目说明：`README.md`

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
| v0.2 | Go | 完善标准库、泛型、并发运行时、编译开关、枚举/switch、反射/装饰器/tag、语法糖 |
| v0.3+ | xmcpp | 用 xmcpp 重写编译器，完成自举 |

### 21.4 说明

- 第一版选择 Go 是为了快速实现和验证语言设计
- 自举是长期目标，不要求第一版就完成
- 自举过程中可逐步迁移，不必一次重写全部

---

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

- 内部可先编译到内存或临时独立可执行文件再执行（临时文件执行后清理）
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
| 编译 | `xmcpp build src/app.xmcpp` | 生成单一独立可执行文件到 dist/（类似 Go） |
| 交互 | `xmcpp` 或 `xmcpp repl` | REPL 环境 |

三种模式共存，按需使用。

---

**审核说明**：  
本版本在原有需求基础上补充了枚举、构造/析构、switch、标准库轮廓、模块查找、循环引用限制说明等，并统一了与 `language-spec.md` 一致的宏/指针/struct/class/接口/继承、并发、错误处理、反射、编译开关与语法糖口径，修正了章节编号与重复内容。  
2027-01-01 语法补充：类型别名明确为 C++ 真别名；`struct` 增加全 public 成员方法/构造/模板且方法非虚、不支持派生；`class` 用 `impl:` 实现接口并保持单继承；接口用于编译器检查方法是否实现，接口声明本身不生成方法实现，并支持接口类型变量、参数、返回值和字段；`class`/`struct` 增加在构造函数之前执行的 `init` 块。审核修复：`error` 必须 `impl: error`；派生类继承基类接口；接口方法按完整签名匹配；声明构造函数后的 `struct` 不再使用聚合初始化。
原有核心设计（无头文件、全堆、引用计数、goroutine、channel、反射、装饰器、tag 等）均保留。
2027-01-01 并发调整：去掉 Node.js 风格的 `async` / `await` / `Promise`，并发关键字与 Go 一致，改为 `go` / `chan` / `select`。调度与初始线程也完全按 Go：G-M-P、`GOMAXPROCS`、启动时只有主线程、额外线程按需创建。
2027-01-02 字符串调整：`string` 明确为与 `i32` 同类的内建基础类型；内存布局、编码与字符串函数全面对齐 Node.js / V8。
2027-01-02 Buffer 调整：`buffer` 明确为与 `i32` 同类的内建基础类型；内存布局、编码与 Buffer 函数全面对齐 Node.js `Buffer`。
