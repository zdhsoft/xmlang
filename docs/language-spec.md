# xmcpp Language Specification (Draft v0.3)

**xmcpp**（仓库名 **xmlang**）是一门现代、无头文件、无通用宏的 C++ 方言，直接生成 LLVM IR。本规范是语言的规范性说明；需求与实现计划见 `requirements.md`、`architecture.md`、`implementation-plan.md`。

## 1. Design Goals

- No header files. Explicit `import` / `export` only, following the Node.js module style. A source file is a module; there is no `module` declaration.
- No general-purpose preprocessor macros or text substitution. Conditional compilation is done with compile-time switches (`#define`, `#const`, `#import`, `#if*`) and compiler flags.
- Built-in fundamental data structures: `string`, `array`, `vector`, `map`, `set`, `decimal`, `optional`, `unknown`, etc.
- Simplified generics with constraints (instead of full C++ templates).
- Familiar C++ syntax for most constructs; syntactic sugar stays close to C++, Go, and Node.js.
- Direct LLVM IR generation.
- Build output is a single standalone executable (like Go's `go build`), with the xmcpp runtime and used standard library statically linked in; no separate runtime or dynamic library is required apart from basic OS system libraries.
- All user-visible data is heap-allocated and reference-counted; Go-style explicit pointers are supported without pointer arithmetic.
- Go-style goroutine concurrency: keywords `go`, `chan`, and `select`; scheduler, `GOMAXPROCS`, and initial threads follow Go; blocking I/O uses ordinary synchronous calls.
- Source extension: `.xmcpp`. Each source file is a module.

## 2. Lexical Structure

### 2.1 Source Files and Encoding

- Source files are UTF-8 encoded with extension `.xmcpp`.
- Every source file is a module, as in Node.js. The module is identified by its file name or import path. Files use `import` / `export` only; there is no `module` declaration.
- Statements are separated by semicolons; blocks `{ ... }` do not require a trailing semicolon.

### 2.2 Comments

```xmcpp
// line comment
/* block comment (non-nested) */
```

### 2.3 Identifiers and Keywords

- Identifiers match `[A-Za-z_][A-Za-z0-9_]*`.
- Reserved keywords include:

```text
import as from export
struct class interface enum type
const auto void bool i8 i16 i32 i64 i128 u8 u16 u32 u64 u128 byte char f64 decimal string
array vector map set optional unknown error nil true false
if else while do for switch case default break continue out return
defer try catch finally throw
this super static public protected private override virtual final
impl init
operator where go chan select
reflect nameof
```

There is no `int` or `uint` type. Signed integers are `i8`/`i16`/`i32`/`i64`/`i128`; unsigned integers are `u8`/`u16`/`u32`/`u64`/`u128`. `bool` is a distinct boolean type.

### 2.4 Literals

**Integer literals**: decimal, hex `0x...`, binary `0b...`, octal `0o...`; underscores may separate digits (`1_000_000`). Optional suffixes select the type:

| Suffix | Type | Example |
|--------|------|---------|
| none | `i32` | `42` |
| `i8` `i16` `i32` `i64` `i128` | signed integers | `42i8`, `42i64` |
| `u` `u8` `u16` `u32` `u64` `u128` | unsigned integers (`u` = `u32`) | `42u`, `42u8` |

A literal must fit its target type; otherwise it is a compile-time error.

**Floating literals**: `3.14`, `1e10`, `1.5e-3` (type `f64`).

**Boolean literals**: `true`, `false`.

**Character literals**: `'A'`, `'中'`, `'\u{1F600}'` (32-bit Unicode code point). Escape sequences: `\n`, `\t`, `\r`, `\\`, `\'`, `\"`, `\0`, `\xNN`, `\u{...}`.

**String literals**: `"hello"` (UTF-8, immutable `string`). Same escape sequences as character literals.

**Template strings**: enclosed in backticks `` ` ``; may span multiple lines and contain `${expr}` interpolation:

```xmcpp
string name = "xmcpp";
i32 version = 1;
string msg = `Hello ${name}, version ${version}`;
string multi = `line1
line2`;
```

- `${expr}` is evaluated and converted to `string` using the same rules as `string(expr)` (or `.to_string()` for user types that define it).
- Use `` \` `` for a literal backtick and `\${` for literal `${`.
- The result is an ordinary immutable `string`.

### 2.5 Operators and Precedence

From highest to lowest precedence:

| Level | Operators | Associativity |
|-------|-----------|---------------|
| 1 | call `()`, index `[]`, member `.`, optional `?.`, member-ref `.*`, postfix `++` `--` | left |
| 2 | unary `!` `-` `+` `*` `&` `<-`, prefix `++` `--` | right |
| 3 | `*` `/` `%` | left |
| 4 | `+` `-` | left |
| 5 | range `..` `..=` | left |
| 6 | `<` `<=` `>` `>=` | left |
| 7 | `==` `!=` | left |
| 8 | bitwise `&` | left |
| 9 | bitwise `^` | left |
| 10 | bitwise `|` | left |
| 11 | logical `&&` (short-circuit) | left |
| 12 | logical `||` (short-circuit) | left |
| 13 | null coalescing `??` | right |
| 14 | conditional `?:` | right |
| 15 | assignment `=` `+=` `-=` `*=` `/=` `%=` `&=` `|=` `^=` `<<=` `>>=` | right |

### 2.6 Type Aliases

```xmcpp
type UserId = i64;
export type Name = string;
type PointList = vector<Point>;
type Id = UserId;                 // alias of an alias
```

A type alias is a **true alias**, following C++ `using` / `typedef` semantics:

- The alias and the underlying type are the **same type**. `UserId` and `i64` are interchangeable in declarations, assignments, overload resolution, conversions, and generic instantiation.
- An alias does **not** create a new distinct type. This differs from Go, where `type UserId i64` is a new named type.
- Aliases cannot add methods, constructors, or operators of their own; those belong to the underlying type.
- Aliases may name builtin types, containers, `chan<T>`, `struct`, `class`, `interface`, `enum`, pointers, and other aliases.
- Alias cycles (`type A = B; type B = A;`) are compile-time errors.
- Generic aliases (`type Vec<T> = vector<T>`) are not supported in v0.2.

## 3. Modules and Imports

The module system follows Node.js: each source file is a module, and visibility is expressed with `import` / `export`. There is no `module` declaration.

### 3.1 Modules

Each `.xmcpp` file is a module. The module is identified by its file name or import path.

```xmcpp
export i32 add(i32 a, i32 b) {
    return a + b;
}
```

### 3.2 Imports

```xmcpp
import math;
import math as m;
import std.io;
import std.io as io;
import "./utils";
import "path/to/module";
import { add, sub } from math;
import { add as addNum } from math;
```

- No `#include`. Import and export follow the Node.js style.
- Imports may use module names or paths (`./`, `../`, `lib/`, `std.*`).
- `as` creates a local alias; a module may be imported multiple times under different aliases.
- Selective imports bring only the listed symbols into scope and support per-symbol aliases.
- Import declarations are processed before the module body; order among imports does not affect name resolution.
- Circular imports are a compile-time error.

### 3.3 Exports

```xmcpp
export i32 add(i32 a, i32 b) { ... }
export class User { ... }
export enum Color { Red, Green, Blue }
export const i32 MAX_SIZE = 100;
export { add, sub };
```

- Only `export`ed items are visible outside the module.
- Types, functions, constants, enums, and interfaces can be exported.
- Exporting a type exports its public surface; private members remain private.
- Non-exported items are module-private.

### 3.4 Resolution Rules

1. Relative paths (`./`, `../`) resolve relative to the importing file.
2. Module names are searched in configured search paths; `lib/` is added automatically for projects.
3. `std.<name>` resolves to the standard library.
4. Compiler flags may add search paths.
5. Importing a module multiple times is allowed; circular imports are forbidden.

## 4. Types and Values

### 4.1 Built-in Types

| Type | Description | Example |
|------|-------------|---------|
| `bool` | Boolean | `true`, `false` |
| `i8` `i16` `i32` `i64` `i128` | Signed integers (`i32` is the default integer literal type) | `42`, `42i8`, `42i64` |
| `u8` `u16` `u32` `u64` `u128` | Unsigned integers (`u32` default for `u` suffix) | `42u`, `42u8` |
| `byte` | 8-bit unsigned byte | `byte(0xFF)` |
| `char` | 32-bit Unicode code point | `'A'`, `'中'`, `'\u{1F600}'` |
| `f64` | 64-bit IEEE-754 floating point (the only float type) | `3.14` |
| `decimal` | Arbitrary-precision decimal | `decimal("0.1")` |
| `string` | Immutable UTF-8 string with copy-on-write | `"hello"` |
| `array<T, N>` | Fixed-size static array | `array<i32, 4>{1, 2, 3, 4}` |
| `vector<T>` | Dynamic array | `vector<i32>{1, 2, 3}` |
| `map<K, V>` | Hash map | `map<string, i32>{}` |
| `set<T>` | Hash set | `set<i32>{1, 2, 3}` |
| `chan<T>` | Go-style channel | `make(chan<i32>)` |
| `optional<T>` | Optional value (value or empty) | `optional<i32>{42}` |
| `unknown` | Dynamic type holding any value | `unknown x = 42;` |
| `error` | Built-in error interface | see §10 |
| `nil` | Empty reference value | `string s = nil;` |
| `enum` | User-defined enumeration | see §4.10 |

### 4.2 Primitive Integer and Character Types

- There is no `int` or `uint` type; use the fixed-width integer types.
- Default integer literal type is `i32`.
- `bool` is a distinct type with values `true` and `false`; it does not convert to or from integers.
- Fixed-width integer arithmetic wraps modulo 2^N (two's complement) unless an operation explicitly checks overflow. Division/modulo by zero is a runtime error.
- `byte` is an 8-bit unsigned byte used for binary data, file I/O, and network protocols.
- `char` is a 32-bit Unicode code point; it can hold any Unicode scalar value.
- No implicit narrowing conversions. Widening between integer types may be implicit when lossless; otherwise use explicit `T(value)`.

```xmcpp
auto a: i32 = 42;
auto b: i128 = 123456789012345678901234567890i128;
auto c: byte = byte(0xFF);
auto ch: char = '中';
auto emoji: char = '\u{1F600}';
i32 n = 7;
u32 u = 7u;
```

### 4.3 bool, f64, and decimal

- `bool`: `!`, `&&`, `||`, `==`, `!=`. Numeric values do not implicitly convert to `bool`.
- `f64`: IEEE-754 double; supports `+ - * / %`, comparisons, NaN/Infinity per IEEE-754; no `f32`.
- `decimal`: arbitrary-precision decimal; avoids binary floating-point representation errors. Default precision is implementation-defined (at least 34 significant decimal digits) and may be configured via compiler/runtime options. Arithmetic is exact within the configured precision (rounding: round-half-even). Construct from string or integer: `decimal("0.1")`, `decimal(1)`. Supports `+ - * / %`, comparisons, `string(d)`.

```xmcpp
decimal a = decimal("0.1");
decimal b = decimal("0.2");
decimal c = a + b;                  // exactly 0.3
println(c);                         // 0.3
println(c == decimal("0.3"));       // true
```

### 4.4 string

`string` is **immutable** with copy-on-write. Any modification creates a new string; assigning a string copies the reference cheaply.

- `s[i]` returns the `char` at Unicode code point index `i` (read-only); out-of-range access is a runtime error.
- `s.length()` returns the number of Unicode code points; `s.byte_length()` returns the UTF-8 byte length.
- `+` and `+=` operate on `string` only; `string + string` produces a new string. Implicit conversion from numbers to string is not allowed; use template strings or `string(x)`.
- Comparison (`==`, `!=`, `<`, `<=`, `>`, `>=`) compares UTF-8/code-point lexicographic order.
- Strings are safe to share across goroutines without locks.

Built-in string methods (v0.2):

```text
length() -> i32
byte_length() -> i32
substring(start: i32, length: i32 = -1) -> string
contains(sub: string) -> bool
starts_with(prefix: string) -> bool
ends_with(suffix: string) -> bool
index_of(sub: string) -> i32          // -1 if not found
split(sep: string) -> vector<string>
trim() -> string
to_lower() -> string
to_upper() -> string
replace(old: string, new: string) -> string
```

Examples:

```xmcpp
string s = "hello";
string t = s;
s += " world";              // s is a new string; t still "hello"
println(s);                 // "hello world"
println(t);                 // "hello"

auto cleaned = "  Hello World  "
    .trim()
    .to_lower()
    .replace("world", "xmcpp");   // "hello xmcpp"
```

### 4.5 Arrays and Collections

All arrays and collections are heap-allocated reference types with reference semantics.

#### Static Array (`array<T, N>`)

- Fixed size `N` known at compile time; size is part of the type.
- Cannot grow or shrink; no `push`/`pop`.
- `array<i32, 4> a = {1, 2, 3, 4};` or `array<i32, 4>{1, 2, 3, 4}`.
- Indexing `a[i]`; out-of-range is a runtime error.

#### Dynamic Array (`vector<T>`)

- Runtime-sized, reference-counted, heap-allocated.
- Literals: `vector<i32>{1, 2, 3}`, `vector<i32> v = {1, 2, 3};`.
- Methods: `push(v)`, `pop() -> T`, `size() -> i32`, `resize(n)`, `clear()`, `contains(v) -> bool`, `map<U>(fn: (T) -> U) -> vector<U>`, `filter(fn: (T) -> bool) -> vector<T>`, `for_each(fn: (T) -> void)`, `clone() -> vector<T>`.
- `pop()` on an empty vector is a runtime error.

#### Map and Set

- `map<K, V>`: `m[k]` returns the value (runtime error if missing); `get(k) -> optional<V>`; `insert(k, v)`; `contains(k) -> bool`; `remove(k)`; `size() -> i32`; `clear()`. Keys must satisfy `Hashable` + `Equatable`. Iteration order is unspecified. Iterating yields entries with `.key` and `.value` (and can be destructured as `auto [k, v]`).
- `set<T>`: `insert(v)`, `contains(v)`, `remove(v)`, `size()`, `clear()`. Elements must satisfy `Hashable` + `Equatable`. Iteration order is unspecified.
- `map`/`set` literals: `map<string, i32>{{"a", 1}, {"b", 2}}`, `set<i32>{1, 2, 3}`.

```xmcpp
vector<i32> v = {1, 2, 3};
v.push(4);
v.pop();
println(v.size());                  // 3
for (auto x : v) {
    println(x);
}

map<string, i32> m{{"a", 1}, {"b", 2}};
println(m["a"]);                    // 1
println(m.contains("c"));           // false
```

### 4.6 optional<T>

`optional<T>` is a built-in reference type holding either a value of type `T` or no value.

```xmcpp
optional<i32> a = optional<i32>{42};
optional<i32> b = nil;              // empty
optional<i32> c{};                  // empty
```

- `has_value() -> bool`; `value() -> T` (runtime error if empty); `value_or(default: T) -> T`.
- In conditions, an `optional<T>` is true iff it has a value: `if (a) { ... }`.
- `a ?? default` returns the contained value or `default`.
- `optional<T>` is compatible with `nil` for assignment and comparison (`b == nil`).

### 4.7 unknown

`unknown` is a built-in reference type that can hold any value.

- `x.is<T>() -> bool`: check whether the dynamic type is `T`.
- `x.as<T>() -> optional<T>`: returns the value as `optional<T>`; empty on type mismatch.
- `T(x)`: explicit conversion; requires dynamic type to match, otherwise runtime error.
- Use before operating: `if (x.is<i32>()) { ... }` or `if (auto n = x.as<i32>()) { ... }`.
- Useful for variadic arguments, reflection results, and dynamic data.

### 4.8 nil

- `nil` represents "no object".
- Only reference types can be `nil`: `string`, `vector`, `map`, `set`, `array`, `optional<T>`, `chan<T>`, `class` objects, interfaces, function references, closures, pointers.
- Value types (`i32`, `f64`, `byte`, `char`, `bool` and other fixed-width integers) cannot be `nil`. `decimal` is a reference type and can be `nil`.
- Comparing with `nil` checks whether the reference is empty.
- Dereferencing or calling methods on `nil` is a runtime error.
- `nil` is the zero value of all reference types.

### 4.9 Enums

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

Rules:

- Enum members are compile-time constants and cannot be assigned.
- Underlying type defaults to `i32`; any integer type may be specified with `: Type`.
- Without explicit values, members auto-increment from 0. Explicit values must be unique within the enum.
- Access: `Color.Red`, `Status.NotFound`.
- Conversion: `i32(e)` returns the underlying integer value for `i32`-backed enums; use `UnderlyingType(e)` for other underlying types.
- `.name()`: enum value returns the member name (`Color.Red.name() == "Red"`); enum type returns the type name (`Color.name() == "Color"`).
- Iteration: `for (auto c : Color)` visits members in declaration order.
- `switch` supports enum values; duplicate `case` values are a compile-time error.
- Reflection: `reflect(Color).members()` returns members with `name()` and `value()`.
- Enums can be function parameters, return values, and overload discriminators.

### 4.10 Type Conversion (Go-style)

Explicit conversion uses `TargetType(expr)`:

```xmcpp
i32 i = 42;
f64 f = f64(i);             // 42.0
f64 x = 3.99;
i32 y = i32(x);             // 3 (truncates toward zero)
string s = "123";
i32 n = i32(s);             // 123 (parses)
byte b = byte(255);
i32 v = i32(b);
unknown u = "hello";
string str = string(u);
```

Rules:

- Conversion is explicit; unrelated types do not convert implicitly.
- Numeric conversions follow truncation toward zero / standard rounding rules.
- String ↔ number conversions parse or format; invalid parsing is a runtime error.
- Conversion from `unknown` requires the dynamic type to match, otherwise runtime error.
- Enum to integer uses `i32(e)` / underlying type conversion.
- `bool` does not convert to/from numbers implicitly.

### 4.11 Equality, Copy, and Identity

- Primitives, `string`, `decimal`, and enums compare by value with `==` / `!=` (and ordering where applicable).
- `struct` and `class` objects, interfaces, vectors, maps, sets, and function references compare by **reference identity** unless `operator==` is overloaded.
- Assignment and argument passing copy the reference handle for reference types; the referenced object is shared.
- Containers provide `clone()` for a shallow copy of the container structure; user types may define a `clone()` method for deep copy.

## 5. Expressions and Operators

### 5.1 Arithmetic, Comparison, Logical, and Bitwise Operators

- Arithmetic: `+ - * / %`, unary `+ -`, prefix/postfix `++ --`.
- Channel receive: unary `<-ch` receives one value from channel `ch` (see §14). Channel send `ch <- v` is a statement, not an expression.
- Comparison: `== != < <= > >=`; chained comparisons are not allowed (write `a < b && b < c`).
- Logical: `!`, `&&`, `||` (short-circuit; operands must be `bool` or convertible to `bool` via the truthiness rules in §6.2).
- Bitwise: `& | ^ ~ << >>` (integers only).
- Arithmetic on fixed-width integers wraps in two's complement; division or modulo by zero is a runtime error.
- Operators may be overloaded for user-defined types (§5.9).

### 5.2 Assignment and Initialization

```xmcpp
x = expr;                 // assignment
x += expr;                // compound assignment
auto x = expr;            // type-inferred declaration
auto x: Type = expr;      // explicit annotation with type inference
const i32 N = 10;         // constant
```

- xmcpp does **not** support Go-style short variable declarations (`:=`); use `auto x = expr;` instead. Using `:=` is a compile-time error.
- `const` values must be initialized at declaration and cannot be modified.
- Initialization lists: `vector<i32> v{1, 2, 3};`, `array<i32, 4> a = {1, 2, 3, 4};`, `Point p{1.0, 2.0};`, `map<string, i32> m{{"a", 1}, {"b", 2}};`.
- Multiple assignment (`a = b = c`) is right-associative.

### 5.3 String Operations

- `+` is defined for `string + string`; `+=` appends and creates a new string.
- Indexing `s[i]` returns `char`; methods are listed in §4.4.
- No implicit conversion between numbers and strings; use `string(x)` or template strings.

### 5.4 Optional Chaining and Null Coalescing

```xmcpp
auto len = user?.name?.length();     // optional<i32>: empty if any link is nil
auto port = config.port ?? 8080;     // default when left side is nil
auto name = user?.name ?? "anonymous";

if (len) {
    println(len.value());
}
```

- `?.` short-circuits: if the receiver is `nil` (or an empty `optional`), the whole chain evaluates to an empty result without dereferencing.
- Result type of `?.`: if the final member/method result is a reference type `R`, the result is nullable `R` (may be `nil`); if it is a value type `T`, the result is `optional<T>` (empty on short-circuit, holding the value otherwise).
- `??` returns the left operand unless it is `nil` (or an empty `optional`), in which case it returns the right operand.
- `??` has lower precedence than `||` and higher than `?:`; it is right-associative.

### 5.5 Range Expressions

```xmcpp
for (auto i : 0..10) { ... }         // 0..9 (exclusive end)
for (auto i : 0..=10) { ... }        // 0..10 (inclusive)
```

- `a..b` is a half-open integer range `[a, b)`; `a..=b` is closed `[a, b]`.
- Ranges are primarily used in range `for`; endpoints are evaluated once. If `a > b`, the range is empty.
- Range expressions are not first-class values in v0.2 beyond iteration.

### 5.6 Spread Operator

```xmcpp
auto v1 = vector<i32>{1, 2, 3};
auto v2 = vector<i32>{...v1, 4, 5};   // {1, 2, 3, 4, 5}

void log(...args);
log(...v1);                            // expand as arguments
```

- `...expr` inside a container initializer expands another container's elements.
- `f(...v)` expands the elements of `v` into the call arguments; commonly used with variadic functions.
- Works with `vector` and `array` values.

### 5.7 Lambdas

```xmcpp
auto add = [](i32 a, i32 b) {
    return a + b;
};

auto mul = [](i32 a, i32 b) -> i32 {
    return a * b;
};

auto factor = 10;
auto scale = [&factor](i32 x) {
    return x * factor;
};

auto nums = vector<i32>{1, 2, 3, 4, 5};
auto doubled = nums.map([](i32 x) { return x * 2; });
```

Syntax:

```text
[capture](parameters) -> return_type { body }
```

- Captures: `[]` (none), `[&]` (all by reference), `[=]` (all by value), `[x, &y]` (explicit value/reference captures), `[this]` (capture current object in a class method).
- Return type is optional; inferred when possible.
- Lambdas are reference-counted heap objects (closures). Value captures are copied at creation; reference captures must not outlive the referenced object.
- Lambdas can be stored in variables, passed as arguments, and returned.

### 5.8 Function References and Member Function References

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
    println(c.get());                 // 15
}
```

- `&function_name` creates a reference to a free function.
- `&Class::method` creates a reference to a member function.
- Member function references are invoked with `.*`: `(obj.*ref)(args...)`.
- Function references are heap-allocated, reference-counted objects; they can be stored, passed, and returned.
- If the function is overloaded, the target type of the variable/parameter disambiguates the overload.

### 5.9 Operator Overloading

```xmcpp
class Vec2 {
public:
    f64 x;
    f64 y;

    Vec2 operator+(Vec2 other) {
        return Vec2{x + other.x, y + other.y};
    }

    Vec2 operator*(f64 s) {
        return Vec2{x * s, y * s};
    }
};

Vec2 operator*(f64 s, Vec2 v) {
    return Vec2{s * v.x, s * v.y};
}

void main() {
    auto a = Vec2{1.0, 2.0};
    auto b = Vec2{3.0, 4.0};
    auto c = a + b;                   // a.operator+(b)
    auto d = c * 2.0;
    auto e = 3.0 * d;                 // non-member operator*
}
```

- Operators can be defined as member functions or free functions.
- At least one operand must be a user-defined type.
- Supported operators: arithmetic (`+ - * / %`), comparison (`== != < <= > >=`), assignment (`= += -= *= /= %= &= |= ^= <<= >>=`), subscript (`[]`), call (`()`), increment/decrement (`++ --`), unary (`- + ! ~`).
- Overload resolution follows C++ rules where practical.
- Operators on built-in types cannot be changed.

### 5.10 Member Access and Indexing

- `obj.member`, `ptr->member` (equivalent to `(*ptr).member`), `obj?.member`.
- `container[index]` performs bounds-checked indexing; out-of-range is a runtime error.
- Map indexing `m[key]` returns the value and raises a runtime error if the key is absent; use `m.get(key)` for a safe `optional<V>`.

### 5.11 nameof

```xmcpp
const i32 MAX_SIZE = 100;
string name = nameof(MAX_SIZE);       // "MAX_SIZE"
```

- `nameof(identifier)` is a compile-time expression returning the identifier's name as a `string`.
- Supported for constants, variables, functions, types, and fields; the argument is not evaluated.
- `reflect(identifier).name()` provides equivalent metadata where applicable.

## 6. Statements and Control Flow

### 6.1 Blocks and Scoping

- `{ ... }` introduces a block scope. Variables declared in a block are visible only in that block and inner blocks; inner declarations may shadow outer ones.
- Block exit runs pending `defer` statements (LIFO).
- A block may be labeled: `outer: { ... }`, used by `out label;`.
- Blocks can appear as statements anywhere a statement is allowed.

### 6.2 if / else and Truthiness

```xmcpp
if (cond) {
    ...
} else if (other) {
    ...
} else {
    ...
}
```

Truthiness rules:

- `bool`: its value.
- Reference types, pointers, interfaces, `optional<T>`: true iff non-`nil` / has a value.
- Numeric types are **not** implicitly convertible to `bool`; `if (1)` is a compile-time error. Use `if (x != 0)`.

Condition declaration:

```xmcpp
unknown x = get_something();
if (auto n = x.as<i32>()) {       // n is the unwrapped i32; true iff optional has a value
    println(n);
}
```

`if (auto n = expr)` declares `n` scoped to the `if`/`else` statement and tests truthiness. When `expr` is `optional<T>`, `n` has type `T` in the true branch (the condition is true only when the optional has a value). For other truthy expressions (`bool`, reference/pointer/interface), `n` has the type of `expr`.

### 6.3 while / do-while / for

```xmcpp
while (cond) {
    ...
}

do {
    ...
} while (cond);

for (i32 i = 0; i < 10; i++) {
    if (i == 5) continue;
    if (i == 8) break;
    println(i);
}
```

- Traditional `for` has the C++ form `for (init; condition; step) body`; each clause may be empty.
- `break` exits the nearest enclosing loop, `switch`, or ordinary block (see §6.6).
- `continue` skips to the next iteration of the nearest enclosing loop.

### 6.4 Range For

```xmcpp
for (auto x : container) {
    ...
}
```

- Works with `array`, `vector`, `map` (entries with `.key`/`.value`), `set`, `string` (yields `char`), ranges (`a..b`, `a..=b`), enums (declaration order), and `chan<T>` (receives until the channel is closed and drained).
- `auto` deduces the element type; explicit types are allowed.
- Modifying the container's length while iterating is undefined behavior; avoid it.

### 6.5 switch

```xmcpp
switch (status) {
case Status.Ok:
    println("ok");
    break;
case Status.NotFound:
    println("not found");
    break;
default:
    println("error");
}
```

- `switch` accepts integer and enum expressions.
- `case` labels must be compile-time constants and unique; `default` is optional.
- Cases do **not** fall through implicitly. `break` exits the `switch`; `return`, `throw`, or `out` also exit.
- An empty `switch` body is allowed; enum switches are not required to be exhaustive in v0.2.

### 6.6 break / continue / out / Labels

```xmcpp
{
    if (x < 0) {
        break;                    // exits this ordinary block
    }
    ...
}

outer: {
    inner: {
        if (need_exit_all) {
            out outer;            // exits labeled block
        }
        out;                      // exits nearest block
    }
}
```

- `break` exits the nearest enclosing loop, `switch`, or ordinary `{}` block.
- `continue` is only valid inside a loop.
- `out;` exits the nearest `{}` block; `out label;` exits the block labeled `label`.
- Blocks' pending `defer` statements run on any exit (`break`, `out`, `return`, exception).

### 6.7 return and Multiple Return Values

```xmcpp
void no_value() {
    return;
}

[i32, error] divide(i32 a, i32 b) {
    if (b == 0) return [0, Error{"div by zero"}];
    return [a / b, nil];
}

void main() {
    auto [result, err] = divide(10, 2);
    if (err) {
        println(err.message());
    } else {
        println(result);          // 5
    }
}
```

- `return;` is valid in `void` functions; `return expr;` otherwise.
- Multi-return type syntax: `[T1, T2, ...]`; return value: `[v1, v2, ...]`; receive with `auto [r1, r2, ...] = call(...)`.
- A function returning `[T, error]` commonly returns `[value, nil]` on success and `[default, error]` on failure.

### 6.8 Destructuring

```xmcpp
auto [a, b, c] = vector<i32>{1, 2, 3};   // by position
auto [x, y] = Point{10, 20};             // struct fields in declaration order
auto {name, age} = user;                 // object destructuring by field name
```

- Positional destructuring `[a, b, ...]` extracts container elements by index or struct fields in declaration order.
- Object destructuring `{name, age}` extracts fields by name, independent of field order.
- Destructuring arity must match the number of elements/fields; mismatch is a compile-time error for structs/arrays and a runtime error for dynamic containers.

### 6.9 defer

```xmcpp
void process_file(string path) {
    auto f = open(path);
    defer f.close();

    auto data = f.read_all();
    if (data.length() == 0) {
        return;                    // defer still runs
    }
}

void multiple() {
    defer println("first");        // runs last
    defer println("second");       // runs first
    println("body");
}
```

Rules:

- `defer expr;` schedules `expr` (usually a call) to run when the **current enclosing block** exits, whether normally, by `return`, `break`, `out`, or exception.
- Multiple defers in the same scope run in **LIFO** order (last deferred runs first).
- Defers in a function body run when the function returns; defers in an inner block run when that block exits.
- Defers run even when an exception is thrown or `out` is used.
- Return expressions are evaluated before defers run.
- Useful for closing files, releasing locks, and cleanup.

### 6.10 main Entry Point

- Execution starts at `main` in the selected entry module.
- Allowed signatures: `void main()` and `i32 main()`. `main` itself runs as a goroutine. When `main` returns, the process exits, even if other goroutines are still running.
- `i32 main()` returns the process exit code (0 = success, non-zero = failure).
- Command-line arguments are available via `std.env.args() -> vector<string>`.
- Multiple files may define `main`, but the entry module must be selected explicitly when more than one exists (see requirements §16.3).

## 7. Functions

### 7.1 Function Declaration and Overloading

```xmcpp
i32 add(i32 a, i32 b) {
    return a + b;
}

void print(i32 x) { println(`i32: ${x}`); }
void print(string s) { println(`string: ${s}`); }
void print(f64 x) { println(`f64: ${x}`); }
```

- Function syntax is C++-style: return type first, then name, then parameters with type before name. There is no `fn` keyword.
- Functions can be overloaded by parameter types. Return type alone cannot distinguish overloads.
- Overload resolution follows C++ rules where practical; ambiguous calls are compile-time errors.
- Default parameters and named arguments are not supported in v0.2.
- Forward declarations are allowed in the form `ReturnType name(parameter_types);`.

### 7.2 Variadic Functions

```xmcpp
void log(string level, ...args) {
    // args is vector<unknown>
    println(level);
    for (auto a : args) {
        println(a);
    }
}

i32 sum(...nums) {
    i32 total = 0;
    for (auto n : nums) {
        total += n;
    }
    return total;
}

void main() {
    log("info", "hello", 42, 3.14);
    auto s = sum(1, 2, 3, 4);       // 10
    auto v = vector<i32>{1, 2, 3};
    auto t = sum(...v);             // 6, using spread
}
```

- `...name` must be the last parameter and collects remaining arguments into a `vector`.
- If all arguments share a common type, the collected vector has that type; otherwise it is `vector<unknown>`.
- A variadic function may be called with `f(...v)` to spread a container's elements.

### 7.3 Lambdas and Function References

See §5.7 and §5.8.

## 8. Classes, Structs, and Interfaces

### 8.1 struct

- `struct` may contain data members, member functions, constructors, `static` members, and `init` blocks.
- **All** data members and member functions are `public`. Access-control labels (`public:` / `protected:` / `private:`) are not allowed.
- `struct` does **not** support inheritance or interface implementation (`:` and `impl:` are compile-time errors). Use `class` for those.
- Member functions of a `struct` are **not virtual**. `virtual`, `override`, and `final` are not allowed on `struct` members. Calls are statically dispatched.
- `struct` supports generics / templates (`struct Box<T> { T value; T get() { return value; } };`).
- If no constructor is declared, construction uses aggregate initialization: `Point{1.0, 2.0}` or `Point p = {1.0, 2.0};`.
- If a constructor is declared, `Point(args)` and `Point{args}` call that constructor. Constructors may be overloaded.
- Once a `struct` declares any constructor, aggregate field-order initialization is no longer used. `Point{args}` must match a constructor; leftover field-by-field brace initialization is a compile-time error.
- `struct` has no destructor.
- Member functions may be defined inside the `struct` or out of line in the same source file (`f64 Point::length_sq() const { ... }`), with the same rules as class out-of-class definitions (§8.2).
- `struct` objects are heap-allocated reference types (see §13.2): copying a struct variable copies the reference handle.

```xmcpp
struct Point {
    f64 x;
    f64 y;

    init {
        // runs after aggregate field assignment; this struct has no constructor
    }

    f64 length_sq() const {
        return x * x + y * y;
    }

    static Point origin() {
        return Point{0.0, 0.0};
    }
};

struct Box<T> {
    T value;
    T get() { return value; }
};

void main() {
    auto p = Point{1.0, 2.0};
    println(p.x);
    println(p.length_sq());
}
```

### 8.2 class

- `class` contains data members and member functions.
- Default access is `private`; use `public:`, `protected:`, `private:` sections.
- All member functions are virtual by default; `virtual` may be omitted.
- A class implements interfaces with `impl:` (see §8.5), not by listing interfaces after `:`.
- `class` and `struct` may declare `init` blocks; they run before constructor bodies (see §8.6).
- Constructors:

```xmcpp
class Counter {
public:
    Counter(i32 v) : value(v) {}
    Counter() : value(0) {}

    i32 get() const { return value; }
    void add(i32 n) { value += n; }

private:
    i32 value;
};
```

- `Counter(10)` and `Counter{10}` both call the matching constructor. If no constructor is declared, an implicit zero-argument constructor initializes fields to their defaults.
- Constructors can be overloaded. Initializer lists run in declaration order of the fields.
- Destructor syntax: `~ClassName() { ... }`; it runs when the object's reference count reaches zero, before memory is released.
- Field default initializers are allowed: `i32 count = 0;`.

#### Out-of-class member function definitions

Like C++, a class member function may be declared inside the class and
implemented outside the class body at file scope, using `ClassName::`:

```xmcpp
class Counter {
public:
    Counter(i32 v);
    ~Counter();
    i32 get() const;
    void add(i32 n);
    Counter operator+(Counter other) const;
private:
    i32 value;
};

Counter::Counter(i32 v) : value(v) {}
Counter::~Counter() {}
i32 Counter::get() const { return value; }
void Counter::add(i32 n) { value += n; }
Counter Counter::operator+(Counter other) const {
    return Counter{value + other.value};
}
```

Rules:

- Supported for regular methods, constructors (including initializer lists), destructors and operator overloads.
- The out-of-class definition must be in the **same source file** as the `class` declaration. Implementing a member of a class declared in another file/module is a compile-time error.
- The member must first be declared inside the `class` (signature: name, parameter types, return type and `const` qualifier must match).
- A member may be implemented either inside the class body or outside it, but not both; defining it twice is a compile-time error.
- Out-of-class definitions may appear before or after the `class` declaration in the same file.

### 8.3 Access Control, this, static, and const

- Access control applies to `class`. `struct` members are always public and cannot use access labels.
- `public`: accessible anywhere; `protected`: accessible in the class and derived classes; `private`: accessible only within the class.
- `this` is a pointer to the current object (`this->field`, `this->method()`); inside a method, `this->` may be omitted. `struct` methods also have `this`.
- `static` members/methods belong to the type, not an instance: `static i32 count = 0;`, `static i32 get_count() { return count; }`. Static methods have no `this`. `struct` may also declare `static` members.
- A member function marked `const` (e.g. `i32 get() const`) cannot modify fields and can be called on a `const` reference/pointer.
- Interfaces and reflection may access private members only through their documented mechanisms; normal code must respect access control.

### 8.4 Inheritance and Virtual Dispatch

```xmcpp
class Shape {
public:
    Shape(string name) : name(name) {}
    virtual f64 area() const { return 0.0; }
    string name;
};

class Circle : Shape {
public:
    Circle(f64 r) : Shape("circle"), r(r) {}

    f64 area() const override {
        return 3.14159 * r * r;
    }

private:
    f64 r;
};

void main() {
    auto s = Shape{"shape"};
    auto c = Circle{2.0};
    Shape base = c;              // reference to the same Circle object
    println(base.area());        // calls Circle::area
}
```

Rules:

- Single class inheritance: `class Derived : Base { ... }`. The name after `:` must be a class, not an interface.
- Base constructor is invoked in the derived initializer list: `Derived(...) : Base(args), field(...) {}`.
- `super.method(...)` calls the base-class implementation; `super` refers to the base subobject.
- All **class** member functions are virtual by default; `override` is optional but recommended; `final` on a method prevents overriding and `final` on a class prevents inheritance.
- Dynamic dispatch is used when calling through a base reference.
- Multiple class inheritance is not supported; multiple interface implementation is supported via `impl:`.
- `struct` member functions are not virtual and `struct` cannot inherit.
- Abstract classes/methods are not supported in v0.2; use interfaces to express abstract contracts.

### 8.5 Interfaces

```xmcpp
interface Drawable {
    void draw();
    f64 area();
};

interface Printable {
    string to_string();
};

class Circle impl: Drawable, Printable {
public:
    Circle(f64 r) : r(r) {}

    void draw() override { println("drawing circle"); }
    f64 area() override { return 3.14159 * r * r; }
    string to_string() override { return `Circle(${r})`; }

private:
    f64 r;
};

class ColoredCircle : Circle {     // inherits Circle's Drawable and Printable
public:
    ColoredCircle(f64 r) : Circle(r) {}
};

void render(Drawable d) {          // interface type as a parameter
    d.draw();
    println(d.area());
}

void main() {
    Drawable d = Circle{2.0};      // interface type as a variable
    render(d);
}
```

Rules:

- The purpose of an `interface` is to let the **compiler check** that a class implements every method declared by that interface.
- An `interface` declares method signatures only: no data members, no constructors, no method bodies, and no default implementations. The interface declaration itself does not emit method implementations.
- All interface methods are public.
- A class implements one or more interfaces with `impl:` and must implement all listed methods:
  - interfaces only: `class Circle impl: Drawable, Printable { ... }`
  - inheritance plus interfaces: `class a : parentClass impl: IColor, ICapture { ... }`
- A derived class automatically implements every interface implemented by its base class. Re-listing an inherited interface in `impl:` is allowed but not required.
- Methods inherited from a base class count as implementations of the required interface methods.
- A matching method must have the same name, the same parameter types in order, the same return type, and the same `const` qualifier. A missing method or a signature mismatch is a compile-time error.
- `:` is reserved for **single class inheritance**. Listing interfaces after `:` (`class Circle : Drawable`) is a compile-time error.
- `struct` cannot implement interfaces and cannot be stored in an interface-typed variable.
- Interface types may be used as variables, parameters, return types, and fields. A class object implements an interface only when that class, or one of its base classes, lists the interface after `impl:`. Such an object can be stored in an interface-typed variable, parameter, return value, or field.
- Calling a method through an interface-typed variable, parameter, return value, or field looks up the concrete object's class and invokes that class's matching method.
- Interface values are reference types and hold a reference to the concrete object.
- A class may implement multiple interfaces.
- The built-in `error` interface follows the same `impl:` rule (see §10.1).

### 8.6 `init` Blocks

`class` and `struct` may declare one or more `init` blocks. An `init` block runs during object construction, **before the constructor body**.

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
        // aggregate initialization also runs init after fields are set
    }
};
```

Construction order:

1. If the type is a derived class, complete the base constructor first (including the base type's field initialization, `init` blocks, and constructor body).
2. Apply constructor initializer lists and field default initializers, in field declaration order.
3. Run this type's `init` blocks in declaration order.
4. Run the constructor body.

Additional rules:

- `init` takes no parameters, is not overloaded, and cannot be called explicitly.
- `init` may use `this` and already-initialized fields.
- Every constructor of the type, including the implicit zero-argument constructor, runs the same `init` blocks.
- Aggregate initialization of a `struct` without a constructor also runs `init` after fields are assigned.
- `init` is declared in the type body; there is no out-of-line `Type::init` form.
- Multiple `init` blocks are allowed and run in source order.

## 9. Generics

### 9.1 Syntax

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

void main() {
    auto n = max<i32>(1, 2);
    auto s = max("a", "b");          // type inferred from arguments
    auto b = Box<i32>{42};
    println(b.get());
}
```

- Generic functions, classes, and structs declare type parameters in angle brackets after the name.
- Type arguments may be explicit (`max<i32>(1, 2)`) or inferred from arguments.
- Generic methods on generic classes may introduce additional type parameters.
- No SFINAE or template metaprogramming; constraints are checked at instantiation.

### 9.2 Constraints

Built-in constraints (v0.2):

| Constraint | Requirements |
|------------|--------------|
| `Equatable` | `==`, `!=` |
| `Comparable` | `Equatable` + `<`, `<=`, `>`, `>=` |
| `Hashable` | `Equatable` + hashable for `map`/`set` keys |
| `Numeric` | `+ - * / %`, unary `-`, comparisons |

- Constraint clause: `where T: Constraint1 + Constraint2`.
- Multiple type parameters: `where K: Hashable, V: Equatable`.
- A constraint violation is a compile-time error at the instantiation site.
- User-defined types satisfy constraints by implementing the required operators/methods.

### 9.3 Monomorphization and Export

- Generic code is monomorphized: each distinct combination of type arguments generates one concrete implementation.
- Each `function + type arguments` combination is emitted once per program (globally deduplicated), including across modules.
- Unused type arguments do not generate code.
- Exported templates generate and export concrete versions for the type arguments used by the program; these versions can be imported and used like ordinary functions.
- Symbols include type-argument information for correct linking.

### 9.4 Reflection of Generic Instances

- `reflect(Box<i32>)` reports the type name `"Box<i32>"`; field types are the instantiated types.
- `__FUNC__` and `__CLASS__` include concrete type arguments in generic code (see §12.6).

## 10. Error Handling

### 10.1 error Interface and Standard Error

```xmcpp
// Built-in interface (compiler-provided; do not redeclare):
interface error {
    i32 code();
    string message();
};
```

- A class can be used as `error` only when it implements the interface with `impl: error`, or inherits from a class that does, and provides matching `code()` and `message()` methods. Providing those two methods without `impl: error` is not sufficient.
- The standard library provides `Error`:

```xmcpp
class Error impl: error {
public:
    Error(string message) : msg(message) {}
    i32 code() override { return 0; }
    string message() override { return msg; }
private:
    string msg;
};
```

- `Error("message")` is the standard error constructor. `FileError` and other standard errors implement the same interface.
- Returning `[T, error]` (with `nil` on success) is a common alternative to throwing for recoverable errors; `optional<T>` is also supported.

### 10.2 try / catch / finally / throw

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
        println(`caught: ${e.message}`);
    }
    catch (error e) {
        println(e.message());
    }
    catch (...) {
        println("unknown error");
    }
    finally {
        println("cleanup");
    }
}
```

Rules:

- `throw expr` throws an exception; any reference type can be thrown.
- `catch (T e)` clauses are matched by type, most-derived first; `catch (error e)` matches any class that implements `error` with `impl: error` (including inherited implementations); `catch (...)` catches anything and must be last.
- `throw;` inside a `catch` block rethrows the current exception.
- `finally` runs whether the `try` block completes normally, returns, or throws; it runs after any matching `catch` block and before control leaves the try statement.
- Exceptions are reference-counted heap objects.
- Uncaught exceptions terminate the current goroutine. If the uncaught exception is in `main`, the process terminates.
- `defer` still runs when an exception is thrown.
- No stack-trace object is guaranteed in v0.2; implementations may provide diagnostics.

### 10.3 Error Handling Styles

Three styles coexist:

1. `throw` / `try` / `catch` / `finally` for exceptional errors.
2. Return `[T, error]` and check the error with `if (err)`.
3. Return `optional<T>` for "no value" cases and check with `if (opt)` / `??`.

## 11. Reflection, Tags, and Decorators

### 11.1 Reflection

```xmcpp
struct Point {
    f64 x;
    f64 y;
};

void main() {
    auto p = Point{1.0, 2.0};
    auto info = reflect(p);

    println(info.name());               // "Point"
    println(info.kind());               // "struct"
    println(info.is_struct());          // true
    println(info.field_count());        // 2

    for (auto field : info.fields()) {
        println(field.name());          // "x", "y"
        println(field.type().name());   // "f64"
    }

    auto x_field = info.field("x");
    println(x_field.get<f64>());        // 1.0
    x_field.set(10.0);
    println(p.x);                       // 10.0
}
```

Reflection API (v0.2):

```text
reflect(type_or_value) -> TypeInfo

TypeInfo:
  name() -> string
  kind() -> string                     // "struct" | "class" | "interface" | "enum" | "builtin"
  is_struct() / is_class() / is_interface() / is_enum() / is_builtin() -> bool
  field_count() -> i32
  fields() -> vector<FieldInfo>
  field(name: string) -> FieldInfo | nil
  methods() -> vector<MethodInfo>
  method(name: string) -> MethodInfo | nil
  members() -> vector<MemberInfo>      // enums
  call(name: string, args...) -> unknown
  call<T>(name: string, args...) -> T
  has_decorator(name: string) -> bool
  get_decorator(name: string) -> optional<vector<unknown>>

FieldInfo:
  name() -> string
  type() -> TypeInfo
  get<T>() -> T
  set(value) -> void
  tag(key: string) -> string | nil

MethodInfo:
  name() -> string

MemberInfo:
  name() -> string
  value() -> unknown
```

Rules:

- `reflect` works on user-defined types (struct/class/interface/enum), built-in containers, constants, and runtime objects.
- Missing field/method returns `nil`; calling an unknown method or setting a field to an incompatible type is a runtime error.
- Private members can be read/written via reflection (for serialization/debugging).
- Reflection data is generated by the compiler; no external tool is required.
- Performance-sensitive code should avoid heavy reflection in hot paths.

### 11.2 Field Tags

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
    i32    stock `json:"-"`;          // "-" means ignored by json
};

void main() {
    auto info = reflect(User);
    auto name_field = info.field("name");
    println(name_field.tag("json"));  // "name"
    println(name_field.tag("xml"));   // "user_name"
}
```

- Tag syntax: `` `key:"value" key2:"value2"` `` after a field declaration.
- Tags are backtick string literals; multiple key-value pairs are separated by spaces; values support backtick escapes.
- Tags are compile-time metadata on `struct` and `class` data members; read via `FieldInfo.tag(key)`.
- Missing key returns `nil`.
- Standard conventions: `json:"-"` excludes the field from JSON; `omitempty` omits empty values. `std.json` implements these conventions.
- Tags can be combined with decorators.

### 11.3 Decorators

```xmcpp
@deprecated
void old_function() {}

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
        // perform serialization
    }
}
```

Syntax:

```text
@name
@name(arg1, arg2)
```

Rules:

- Decorators are compile-time metadata attached to functions, classes, structs, interfaces, enums, methods, and fields.
- Multiple decorators may be stacked; they are recorded in source order.
- Built-in decorators (v0.2):

| Decorator | Meaning |
|-----------|---------|
| `@deprecated` | Mark as deprecated; using it emits a warning |
| `@inline` | Hint to inline the function |
| `@serializable` | Enable reflection-based serialization (`std.json`) |
| `@required` | Field must be provided/checked during deserialization |
| `@default(v)` | Default value for a field when not explicitly initialized/deserialized |

- Custom decorators: any `@name` / `@name(args)` not in the built-in set is recorded as metadata and can be queried with `info.has_decorator("name")` and `info.get_decorator("name")` (returns the argument list as `optional<vector<unknown>>`).
- Decorators do not change core language semantics unless a built-in decorator or tool explicitly interprets them.
- Decorator arguments must be compile-time constants (literals, constants, or simple constant expressions).

## 12. Compile-time Switches and Special Values

### 12.1 #define and #const

```xmcpp
#define DEBUG                 // defined with value 1
#define VERSION 2             // integer constant
#define ENABLE_LOG            // defined with value 1

#const MAX_CONNECTION 100     // unique, non-overridable
#const APP_NAME "xmcpp"       // string constant
```

Rules:

- Compile-time switches are **not** general-purpose macros: no parameterized macros, no token pasting, no text substitution.
- `#define NAME` defines `NAME` as `1`; `#define NAME value` accepts an integer or string literal (or `true`/`false`). Later `#define` of the same name overrides earlier `#define` values.
- `#const NAME value` defines a non-overridable compile-time constant. A duplicate `#const` or any attempt to redefine a `#const` name is a compile-time error.
- `#define`/`#const` may appear in any source file or `.def` file; definitions are processed in source order (with priority rules in §12.7).
- `#const` participates in compile-time conditionals; it is distinct from language-level `const` (which is a typed runtime/compile-time constant usable in ordinary expressions).

### 12.2 #import and .def Files

```text
// config.def
#define DEBUG
#define VERSION 2
#define ENABLE_LOG
```

```xmcpp
#import "config.def"
```

- `#import "file.def"` imports compile-time definitions from a `.def` file.
- Search order: current directory, then compiler include/search paths.
- `#import` is only for `.def` files; ordinary source files use `import`.
- A `.def` file may contain comments (`//`, `/* */`), `#define`, and `#const`; `#import` may itself import another `.def` file.
- Importing the same `.def` file multiple times is allowed; the last processed definition wins for `#define`.
- `#import` directives are processed in source order.

### 12.3 Conditional Compilation

Supported directives:

```xmcpp
#ifdef NAME
#ifndef NAME
#if expression
#elif expression
#else
#endif
```

- `#if` expressions support integer/string/bool literals, defined names, `defined(NAME)`, unary `!`, arithmetic/comparison operators (`+ - * / % == != < <= > >=`), logical `&& ||`, and parentheses.
- `#ifdef NAME` is equivalent to `#if defined(NAME)`; `#ifndef NAME` is equivalent to `#if !defined(NAME)`.
- Directives may be nested. Branches whose condition is false are discarded at compile time.
- Conditions are evaluated using the effective definitions at that point (respecting §12.7 priority).
- `#elif` / `#else` / `#endif` must match a preceding `#if`/`#ifdef`/`#ifndef`; mismatches are compile-time errors.

### 12.4 Feature Flags and Command-Line Defines

- Command line: `xmcpp build --feature=debug --feature=logging` enables feature flags.
- In code: `feature("debug")` is a compile-time intrinsic returning `bool`; it is `true` when the corresponding feature is enabled, `false` otherwise.
- `-D NAME` or `-D NAME=value` defines a compile-time switch from the command line; `-D` has higher priority than `#import` and source `#define` but lower than `#const` (§12.7).
- Feature flags and `-D` defines are independent; both may be used together.

### 12.5 System Definitions

The compiler injects the following predefined definitions; user code cannot override them (attempting to do so is a compile-time error):

| Name | Meaning | Value |
|------|---------|-------|
| `__XMCPP__` | Identifies the xmcpp compiler | Always defined (`1`) |
| `__VERSION__` | Compiler version | `100` means 1.0.0 |
| `__DEBUG__` | Debug build | Defined in debug builds |
| `__PLATFORM__` | Target platform | `"linux"` / `"windows"` / `"macos"` etc. |
| `__ARCH__` | Target architecture | `"x86_64"` / `"aarch64"` etc. |

These definitions may be used in conditional compilation (`#ifdef __DEBUG__`, `#if __VERSION__ >= 100`) and in `#if` expressions. `__PLATFORM__` and `__ARCH__` are string constants usable in `#if` string comparisons.

### 12.6 Compile-time Special Values

| Identifier | Replaced with | Type |
|------------|---------------|------|
| `__LINE__` | Current source line number | `i32` |
| `__FUNC__` | Current function name (with concrete type args for generics) | `string` |
| `__CLASS__` | Current class name (with concrete type args for generic classes) | `string` |
| `__FILE__` | Current source file name | `string` |

Rules:

- In ordinary functions, `__FUNC__` is the function name.
- In generic functions, `__FUNC__` is `name<arg1, arg2, ...>`, e.g. `process<i32>`, `max<i32, i64>`.
- In generic classes, `__CLASS__` is `Name<arg1, arg2, ...>`, e.g. `Box<i32>`, `Map<string, i32>`.
- Type arguments appear in declaration order, separated by `, `.
- `__CLASS__` is the empty string `""` outside a class/struct member.
- Values are determined after instantiation; each concrete type combination has its own value.
- These identifiers cannot be overridden by `#define` or `#const`.

### 12.7 Definition Priority

From highest to lowest (higher priority cannot be overridden by lower priority):

1. **System definitions** (highest, immutable)
2. **`#const`** (unique, non-overridable)
3. **Command-line `-D`**
4. **`#import`ed `.def` files** (in import order; later import wins among them)
5. **Source-file `#define`** (lowest; later `#define` in the same source overrides earlier ones)

## 13. Memory Model

### 13.1 Heap Allocation and Pointers

- All user-visible data is allocated on the heap, including local variables, temporary values, parameters of reference types, and return values.
- The call stack stores only control information and handles/references to heap objects. Compilers may keep pure short-lived temporaries in registers as an optimization.
- xmcpp supports **Go-style explicit pointers**:

```xmcpp
i32 x = 10;
i32* p = &x;              // take address
println(*p);              // 10
*p = 20;
println(x);               // 20

i32* q = nil;
if (q == nil) { println("q is nil"); }

struct Point { f64 x; f64 y; };
Point pt = {1.0, 2.0};
Point* pp = &pt;
println(pp->x);           // 1.0, equivalent to (*pp).x
```

Rules:

- `T*` is a pointer to `T`; `&expr` takes the address of a variable/field; `*p` dereferences; `p->member` is shorthand for `(*p).member`.
- Pointers may be `nil`.
- **No pointer arithmetic** (`p++`, `p + 1` are not allowed).
- Pointers are reference-counted when they point to heap objects.
- Prefer references/objects for most code; use pointers for explicit optional or mutable sharing semantics.
- This replaces the earlier "no pointers" draft: pointers exist, but there is no C-style unsafe pointer arithmetic or manual memory management.

### 13.2 Value Types vs Reference Types

- **Value types**: `bool`, fixed-width integers, `byte`, `char`, `f64`. Variables and parameters of value types have value semantics (assignment/call copies the value); the compiler may box them on the heap as an implementation detail.
- **Reference types**: `string`, `decimal`, `array`, `vector`, `map`, `set`, `optional`, `unknown`, `chan<T>`, user `struct`/`class` objects, interfaces, function references, lambdas. Copying a reference increments the reference count; assignment copies the handle, so the object is shared.
- `string` is immutable with copy-on-write; containers are mutable and shared by reference.

### 13.3 Arrays and Collections

- All arrays and collections live on the heap.
- Value-type elements may be stored boxed or inline when proven safe; reference-type elements store references.
- Collections support `clone()` for copying the container structure.

### 13.4 Reference Counting, Copy-on-Write, and Destructors

- Copying a reference increments the reference count; destroying a reference decrements it.
- When the count reaches zero, the object is deallocated. For `class` objects, the destructor `~ClassName()` runs before deallocation.
- Reference counts are atomic when an object may be shared across threads.
- `string` modifications create a new string (copy-on-write); when refcount is 1, the implementation may optimize in place, but observable behavior is always "new string".
- Cycles are not collected automatically in v0.2 (known limitation); weak references and cycle detection are future work.

### 13.5 Thread-Local Allocation (tcmalloc-inspired)

- Each thread has a thread-local cache of small free lists.
- Fast path allocation/deallocation uses the thread-local cache without locks.
- Empty/overflow caches interact with a central heap that manages spans and transfers memory between threads.
- Benefits: low allocation latency, reduced lock contention, multi-threaded suitability.

### 13.6 Object Layout

A typical reference-counted object:

```text
[ refcount (atomic) | type info | payload ... ]
```

The user-visible reference is a pointer to this header (or a fat pointer containing the header address plus metadata).

### 13.7 Function Parameters (Pass by Value)

All function parameters are passed by value:

- Value types: the value is copied.
- Reference types: the **reference handle** is copied; refcount increments; the object is shared and mutations through the handle are visible to the caller.
- Pointers: the pointer value is copied; pointed-to data can be mutated.

```xmcpp
class Counter {
public:
    Counter(i32 v) : value(v) {}
    void add(i32 n) { value += n; }
    i32 get() const { return value; }
private:
    i32 value;
};

void modify_int(i32 x) { x = 100; }
void modify_string(string s) { s = "changed"; }
void modify_object(Counter c) { c.add(10); }
void modify_via_pointer(i32* p) { *p = 100; }

void main() {
    i32 a = 1;
    modify_int(a);              // a remains 1

    string s = "hello";
    modify_string(s);           // s remains "hello"

    auto c = Counter{0};
    modify_object(c);           // c is modified (shared reference)

    modify_via_pointer(&a);     // a becomes 100
}
```

## 14. Concurrency Model

xmcpp copies Go's goroutine model. Concurrency keywords are the same as Go: `go`, `chan`, and `select`. The scheduler, `GOMAXPROCS`, and initial threads also follow Go. There is no `async`, `await`, `yield`, or `Promise`. Ordinary functions stay ordinary; I/O is written as blocking calls.

### 14.1 Goroutines

`go expr` starts a new goroutine. `expr` must be a function call, method call, or immediately invoked lambda.

```xmcpp
void hello(string name) {
    println(`hello ${name}`);
}

void main() {
    go hello("xmcpp");
    go []() {
        println("from lambda");
    }();
}
```

Rules:

- `go f(...)` evaluates arguments in the current goroutine, then runs `f` concurrently.
- Any function, method, or lambda can be started with `go`. No special return type is required.
- The return value of a `go` call is discarded. Use a channel to send results back.
- `main` is a goroutine. When `main` returns, the process exits and remaining goroutines are not waited for.

```xmcpp
string fetch_user(i32 id) {
    auto data = http.get(`/user/${id}`);   // blocking call; parks this goroutine
    return data.body;
}

void main() {
    auto done = make(chan<string>);
    go [&]() {
        done <- fetch_user(1);
    }();
    auto user = <-done;
    println(user);
}
```

### 14.2 Channels

`chan<T>` is a built-in, reference-counted channel of values of type `T`. Channel types follow xmcpp generic syntax:

| xmcpp | Go | Meaning |
|-------|----|---------|
| `chan<T>` | `chan T` | bidirectional |
| `<-chan<T>` | `<-chan T` | receive-only |
| `chan<-<T>` | `chan<- T` | send-only |

A bidirectional channel converts to either directional type. Directional types do not convert back.

```xmcpp
auto unbuf = make(chan<i32>);       // unbuffered
auto buf = make(chan<i32>, 8);      // buffered, capacity 8
```

- `make(chan<T>)` creates an unbuffered channel.
- `make(chan<T>, n)` creates a buffered channel with capacity `n`. `n` must be `>= 0`.
- The zero value of a channel is `nil`. Send and receive on a `nil` channel block forever.
- `ch.size()` is the number of queued elements (Go `len(ch)`).
- `ch.cap()` is the buffer capacity (Go `cap(ch)`).

Send is a statement:

```xmcpp
ch <- 1;
ch <- "ok";
```

Receive is a unary expression:

```xmcpp
auto v = <-ch;
println(<-ch);
```

Comma-ok receive uses xmcpp multi-return destructuring, matching Go's `v, ok := <-ch`:

```xmcpp
auto [v, ok] = <-ch;
if (!ok) {
    println("channel closed");
}
```

- After `close(ch)`, remaining buffered values can still be received; further receives return the zero value of `T` with `ok == false`.
- Sending on a closed channel is a runtime error.
- Closing a `nil` channel or closing an already closed channel is a runtime error.
- Only the sender should close a channel.

Range over a channel receives until the channel is closed and drained:

```xmcpp
for (auto v : ch) {
    println(v);
}
```

### 14.3 select

`select` waits on multiple channel operations, same shape as Go. It reuses `case` and `default`.

```xmcpp
i32 v = 0;
select {
case v = <-ch1:
    println(v);
case ch2 <- 1:
    println("sent");
case <-ch3:
    println("received and discarded");
default:
    println("no channel ready");
}
```

Rules:

- Each `case` is a send, a receive, or a receive assignment. Receive assignment uses an already declared variable (`v = <-ch`) or a destructuring declaration (`auto [v, ok] = <-ch`).
- If multiple cases are ready, one is chosen at random, as in Go.
- If no case is ready and there is no `default`, `select` parks the current goroutine.
- `default` runs immediately when no other case is ready.
- An empty `select {}` parks forever.

### 14.4 Blocking I/O, Scheduler, and Initial Threads

The scheduler and process bootstrap copy Go.

**I/O**

- Source code uses ordinary blocking calls: file, console, network, channel send/receive, and `select`.
- Channel send/receive, `select`, and network I/O park the current goroutine. Network I/O and other pollable descriptors use a netpoller, same as Go: the goroutine parks and the worker thread runs another goroutine.
- File I/O and other blocking syscalls follow Go: the calling OS thread may block in the kernel; that thread does not count against `GOMAXPROCS`, and the runtime may start another thread so remaining goroutines keep running.
- There is no function coloring. A function that does I/O has the same signature as a pure function.

**G, M, P**

- **G**: a goroutine.
- **M**: an OS worker thread.
- **P**: a processor context required to execute xmcpp code. An M must hold a P to run goroutines. An M blocked in a syscall may release its P.
- The number of P's is `GOMAXPROCS`. At most `GOMAXPROCS` goroutines execute user code at the same time.

**GOMAXPROCS**

- `GOMAXPROCS` limits how many OS threads may execute user xmcpp code simultaneously.
- If the environment variable `GOMAXPROCS` is a positive integer, that value is used and is not auto-updated.
- Otherwise the default follows Go: the minimum of logical CPU count, process CPU affinity mask count, and on Linux the cgroup CPU quota/period rounded up. A fractional quota rounds up; a quota below 2 is raised to 2. The default is never below 2 unless the logical CPU count or CPU affinity mask count is below 2.
- The runtime may refresh the default at most once per second when CPU count, affinity, or quota changes, unless a custom value was set. Idle processes may refresh less often.
- Threads blocked in syscalls are unlimited by `GOMAXPROCS`.

**Initial threads and bootstrap**

- The process starts with one OS thread: the main thread (`m0` in Go).
- Runtime startup creates `GOMAXPROCS` P's. The main thread holds the first P.
- The first goroutine runs runtime startup and then the user's `main`. `main` is a goroutine.
- Extra worker threads are created on demand when runnable goroutines need a thread and no idle M is available. The runtime does **not** pre-create one thread per CPU at startup.
- The runtime also starts a system monitor thread that holds no P, matching Go's `sysmon`: it reclaims P's stuck in syscalls, preempts goroutines that have run too long, polls the netpoller, and may refresh default `GOMAXPROCS`.
- The number of OS threads may exceed `GOMAXPROCS`. The runtime caps the thread count at 10000, same as Go's `maxmcount`.

**Scheduling**

- Each P has a local run queue; there is also a global run queue.
- An idle P looks at its local queue, then the global queue, then steals about half of another P's local queue, same as Go.
- New goroutines start with a small stack: minimum 2 KiB of user stack, matching Go's `stackMin`. The stack grows by copying into a larger contiguous stack.
- Preemption follows Go: cooperative points at calls, channel ops, and blocking runtime calls, plus asynchronous preemption. The system monitor requests preemption of a goroutine that has run about 10 ms without yielding.
- There is no `yield` keyword.

```xmcpp
void task(i32 n, chan<i32> done) {
    println(`running task ${n}`);
    done <- n;
}

void main() {
    auto done = make(chan<i32>, 1000);
    for (i32 i = 0; i < 1000; i++) {
        i32 n = i;
        go task(n, done);
    }
    for (i32 i = 0; i < 1000; i++) {
        <-done;
    }
}
```

### 14.5 Shared Data and Synchronization

- Immutable `string` values are safe to share across goroutines without locks.
- Channels are the primary communication and synchronization primitive.
- Reference types can be shared; concurrent unsynchronized mutation is a data race.
- Mutex, WaitGroup, and similar primitives are planned as `std.sync`, modeled after Go's `sync` package. They are not language keywords.

```xmcpp
void producer(chan<-<i32> out) {
    for (i32 i = 0; i < 3; i++) {
        out <- i;
    }
    close(out);
}

void main() {
    auto ch = make(chan<i32>);
    go producer(ch);
    for (auto v : ch) {
        println(v);
    }
}
```

## 15. LLVM IR Generation

- xmcpp compiles directly to LLVM IR; no traditional header/object separation for language-level modules.
- Type mapping:
  - Value types (`bool`, `i8`..`i128`, `u8`..`u128`, `byte`, `char`, `f64`) map to direct LLVM integers/floats when unboxed; when stored as variables or in containers they may be boxed with reference counting.
  - Reference types (`string`, `vector`, `map`, `set`, `array`, `decimal`, `optional`, `unknown`, `chan<T>`, user structs/classes, interfaces, closures) map to reference-counted heap objects / fat pointers.
  - `string` → `{ ptr, len, refcount }`-style header.
  - `vector<T>` → dynamic array with capacity + refcount; `map` → hash table + refcount; `decimal` → runtime decimal type with refcount.
  - `enum` → underlying integer representation.
- Each module produces LLVM IR; modules are linked by the compiler/driver.
- Exceptions, goroutine spawn, channel operations, and `select` are lowered to runtime calls provided by the runtime library.
- Compilation flow:

```text
source.xmcpp → LLVM IR (.ll) → llc → object → link (static xmcpp runtime + used stdlib) → standalone executable
```

- **Build output**: each program builds into a single standalone executable, similar to Go's `go build` output. The xmcpp runtime (reference counting, allocator, exception handling, goroutine scheduler, channels, reflection metadata) and the used standard library code are statically linked into that file. The executable must not require an installed xmcpp toolchain, a separate runtime/VM, or extra dynamic libraries (`.so`/`.dll`/`.dylib`), apart from basic OS system libraries. It can be copied to another machine with the same OS and CPU architecture and run directly.
- `xmcpp run` uses the same compilation pipeline (temporary executable or in-memory JIT); `xmcpp build --emit-llvm` may emit `.ll` for inspection.

## 16. Standard Library Overview

The default library sources live in `langlib/` (the xmcpp counterpart of Go's `src/` tree) and are written entirely in xmcpp, converted from the corresponding Go standard library sources. Modules are imported with `std.<name>` and resolve to that tree. Used library code is statically linked into the standalone executable.

| Module | Contents |
|--------|----------|
| `std.io` | `println(value...)`, `print(value...)`, `eprint(...)`, `eprintln(...)`, `read_line()`, `try_read_line()`, `prompt(message)` |
| `std.console` | `Console`, `ConsoleFile`, `std_in()` / `std_out()` / `std_err()`, TTY checks, `clear()` |
| `std.fs` | `File`, `open(path, mode="r")`, `readFile(path)`, `writeFile(path, data)`; `File` methods `read_all()`, `read_line()`, `write(s)`, `close()` |
| `std.math` | `abs`, `min`, `max`, `sqrt`, `pow`, `sin`, `cos`, `tan`, `floor`, `ceil`, `round`, constants `PI` |
| `std.string` | string utility helpers not built into `string` |
| `std.collections` | `sort`, `reverse`, `find`, etc. |
| `std.json` | `to_json(value) -> string`, `from_json<T>(text) -> T` using reflection and field tags |
| `std.http` | `http.get(url) -> Response` (response has `.status`, `.body`); blocking call that parks the current goroutine; planned/optional in v0.2 |
| `std.sync` | `Mutex`, `WaitGroup` and related primitives, modeled after Go `sync`; planned |
| `std.env` | `args() -> vector<string>`, `exit(code: i32)` |
| `std.error` | `Error`, `IoError` |

- `print` / `println` / `eprintln` are prelude names: programs may call them without importing `std.io`. Explicit `import std.io` or `import std.console` is also supported.
- `println` accepts any printable value and prints its string representation followed by a newline; multiple arguments are concatenated in order with no extra spaces. `print` omits the trailing newline. `eprintln` writes to standard error.
- Standard streams map to fd 0/1/2. Closing a standard stream is a no-op. Console I/O failures throw `IoError`.
- `read_line()` returns one line without the trailing newline; at EOF with no data it returns an empty string. `try_read_line()` returns an empty `optional<string>` at EOF.
- `string(value)` converts primitives, enums, and strings; user types may implement `string to_string()` for printing/interpolation.
- `Error` is available as a standard error type (see §10.1). File and console operations throw `FileError` / `IoError` (both implement `error`) on failure.

## 17. Differences from C++

| Feature | C++ | xmcpp |
|---------|-----|-------|
| Headers | Yes (`#include`) | No; Node.js-style `import` / `export` |
| Macros | Full preprocessor | No general macros; compile-time switches only |
| Modules | C++20 optional | Each source file is a module; no `module` declaration |
| `string` / `vector` | Library types | Built-in |
| Templates | Full power + complexity | Simplified constrained generics |
| Compilation model | Multiple TUs + link | Direct LLVM IR generation |
| Conditional compilation | Preprocessor | `#define`/`#const`/`#if*` + compiler flags |
| Memory | Manual/RAII | All heap + reference counting + Go-style pointers (no pointer arithmetic) |
| Concurrency | Threads / coroutines | Goroutines + `chan` / `select` (Go model) |

## 18. Roadmap (Suggested)

- v0.1: Core language + built-ins + LLVM backend (MVP)
- v0.2: Complete spec (this document), generics constraints, collections, goroutine/`chan`/`select` runtime, reflection/decorators/tags, compile-time switches
- v0.3: Interop with C libraries, standard library expansion (`std.http`, `std.sync`), performance work
- Future: weak references/cycle handling, package manager, optional limited C++ compatibility mode

---

**Status**: Draft specification v0.3 for discussion and implementation.
**Target**: Fast-to-compile, clean, LLVM-based language with C++ familiarity and Go-style goroutine concurrency.
