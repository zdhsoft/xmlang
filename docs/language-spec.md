# xmcpp Language Specification (Draft v0.1)

**xmcpp** is a modern, header-free, macro-free dialect of C++ designed for fast compilation and clean code. It generates LLVM IR as its primary output.

## 1. Design Goals

- No header files. Explicit `import` / `export` only.
- No preprocessor macros. Conditional compilation via compiler flags / build configuration.
- Built-in fundamental data structures: `string`, `array`, `vector`, `map`, `set`, `decimal`, etc.
- Simplified generics (instead of full C++ templates).
- Familiar C++ syntax for most constructs (syntactic sugar should stay close to C++).
- Direct LLVM IR generation. No traditional object files or link-time header issues.

## 2. Modules

### 2.1 Module Declaration

Every source file is a module.

```xmcpp
module math;

export int add(int a, int b) {
    return a + b;
}
```

### 2.2 Import

```xmcpp
import math;
import std.io;

void main() {
    println(math.add(1, 2));
}
```

- No `#include`.
- Imports are resolved by the compiler based on module names.
- Circular imports are forbidden.

### 2.3 Export Rules

- Only `export`ed items are visible outside the module.
- Types, functions, and constants can be exported.
- Implementation details stay private by default.

## 3. Built-in Types

The following types are language built-ins (not library types):

| Type          | Description                          | Example                          |
|---------------|--------------------------------------|----------------------------------|
| `bool`        | Boolean                              | `true`, `false`                  |
| `i8` `i16` `i32` `i64` `i128` | Signed integers            | `42`, `42i8`, `42i16`, `42i64`, `42i128` |
| `u8` `u16` `u32` `u64` `u128` | Unsigned integers          | `42u`, `42u8`, `42u16`, `42u64`          |
| `byte`        | 8-bit unsigned byte                  | `byte(255)`                      |
| `char`        | 32-bit Unicode code point            | `'A'`, `'中'`, `'\u{1F600}'`     |
| `f64`         | 64-bit floating point                | `3.14`                           |
| `decimal`     | High-precision decimal number        | `decimal("0.1") + decimal("0.2")` |
| `string`      | UTF-8 string                         | `"hello"`                        |
| `array<T, N>` | Fixed-size static array              | `array<int, 4>{1,2,3,4}`         |
| `vector<T>`   | Dynamic array                        | `vector<int>{1, 2, 3}`           |
| `map<K, V>`   | Hash map                             | `map<string, int>{}`             |
| `set<T>`      | Hash set                             | `set<int>{1, 2, 3}`              |
| `optional<T>` | Optional value                       | `optional<int>{42}`              |

### 3.1 Primitive Integer and Character Types

- **`i32` / `u32`**：默认整数类型（32 位）。
- **`i64` / `u64`**：64 位整数。
- **`i128` / `u128`**：128 位整数，用于需要更大范围的场景。
- **`byte`**：8 位无符号字节，主要用于二进制数据处理、文件 I/O、网络协议等。
- **`char`**：32 位 Unicode 码点，可以表示任意 UTF-8 字符（包括 emoji 和所有 Unicode 平面）。

```xmcpp
auto a: i32 = 42;
auto b: i128 = 123456789012345678901234567890i128;
auto c: byte = byte(0xFF);
auto ch: char = '中';
auto emoji: char = '\u{1F600}';
```

### 3.2 String (Immutable + Copy-on-Write)

`string` is **immutable**. Any modification creates a new string (Copy-on-Write).

```xmcpp
string s = "hello";
string t = s;               // t and s share the same data (refcount)

s += " world";              // s now points to a new string
                            // t still points to the original "hello"

println(s);                 // "hello world"
println(t);                 // "hello"
```

#### Rules

- The content of a `string` cannot be changed in place.
- Operations like `+=`, `append`, `replace` etc. produce a **new string**.
- Assignment copies the reference (cheap).
- When a string is modified and its reference count is 1, the implementation may optimize, but the observable behavior is always “new string”.
- This makes strings safe to share across fibers without locks.
- Indexing (`s[i]`) returns a `char` (read-only).

#### Template Strings (JavaScript style)

xmcpp supports backtick template strings with `${}` interpolation.

```xmcpp
string name = "xmcpp";
int version = 1;

string msg = `Hello ${name}, version ${version}`;
// "Hello xmcpp, version 1"

string multi = `line1
line2
line3`;

auto result = `sum = ${1 + 2 + 3}`;
```

#### Template Rules

- Enclosed in backticks `` ` ``.
- `${expr}` is evaluated and converted to string.
- Can span multiple lines.
- The result is a normal immutable `string`.
- Can be mixed with ordinary string operations.

#### Example

```xmcpp
string a = "abc";
string b = a;
a = a + "def";

// a == "abcdef"
// b == "abc"   (unchanged)
```

```xmcpp
string s = "hello";
s += " world";
println(s.length());
```

### 3.3 High-Precision Decimal (`decimal`)

`decimal` is a built-in arbitrary-precision decimal type that avoids binary floating-point representation errors.

```xmcpp
decimal a = decimal("0.1");
decimal b = decimal("0.2");
decimal c = a + b;          // exactly 0.3

println(c);                 // 0.3
println(c == decimal("0.3")); // true
```

- Internally represented as a decimal (not binary) value.
- Supports arbitrary precision (configurable or dynamic).
- Suitable for financial, scientific, and exact decimal calculations.
- Can be constructed from string literals or integers.
- Arithmetic operations are exact within the specified precision.

### 3.4 Arrays

xmcpp has two kinds of arrays:

#### Static Array (`array<T, N>`)

- Fixed size known at compile time.
- Size `N` is part of the type.
- Cannot grow or shrink.
- Elements are stored inline (or boxed if they are reference types).

```xmcpp
array<int, 4> a = {1, 2, 3, 4};
a[0] = 10;
// a.push(...)  // error: static array has no push
```

#### Dynamic Array (`vector<T>`)

- Size can change at runtime.
- Supports `push`, `pop`, `resize`, etc.
- Heap-allocated, reference-counted.

```xmcpp
vector<int> v = {1, 2, 3};
v.push(4);
v.pop();
println(v.size());
```

Both are reference types and live on the heap. The difference is whether the length is fixed at compile time or dynamic.

```xmcpp
vector<int> v = {1, 2, 3};
v.push(4);
for (auto x : v) {
    println(x);
}
```

## 4. No Macros

- No `#define`, `#ifdef`, `#include`, `#pragma`.
- Conditional compilation is done via **compiler flags** and build configuration:

```bash
xmcpp build --feature=debug --feature=logging
```

In code:

```xmcpp
if (feature("debug")) {
    println("debug mode");
}
```

Or at the declaration level via attributes / build system filtering.

## 5. Simplified Generics

Instead of full C++ templates, xmcpp uses constrained generics:

```xmcpp
T max<T>(T a, T b) where T: Comparable {
    return a > b ? a : b;
}

struct Box<T> {
    value: T;
}
```

- Generics are monomorphized (like C++ templates) but with clearer constraints.
- No SFINAE, no template metaprogramming.
- Compiler provides better error messages.

### 6.1 defer (Go-style)

`defer` schedules a function or expression to run when the current function returns (whether normally or by early return).

```xmcpp
void process_file(string path) {
    auto f = open(path);
    defer f.close();          // will run when process_file returns

    auto data = f.read_all();
    if (data.length() == 0) {
        return;               // defer still runs
    }
    // ...
}
```

- Multiple `defer`s run in **LIFO** order (last deferred runs first).
- `defer` runs even if the function returns early.
- Useful for cleanup (close files, release locks, etc.).

### 6.12 nil

`nil` is a built-in value that represents “no object”.

```xmcpp
string s = nil;
vector<int> v = nil;

if (s == nil) {
    println("s is nil");
}

// assigning nil clears the reference
s = "hello";
s = nil;
```

#### Rules

- Only **reference types** can be `nil` (`string`, `vector`, `map`, `class` objects, interfaces, etc.).
- Value types (`int`, `f64`, `byte`, `char`, `bool`) cannot be `nil`.
- Comparing with `nil` checks whether the reference is empty.
- Dereferencing or calling methods on a `nil` reference is a runtime error.
- `nil` is the zero value for all reference types.

### 6.16 Variadic Functions

Functions can accept a variable number of arguments. Extra arguments are collected into a `vector`.

```xmcpp
void log(string level, ...args) {
    // args is vector<unknown>
    println(level);
    for (auto a : args) {
        println(a);
    }
}

int sum(...nums) {
    // nums is vector<int> if all arguments are int,
    // otherwise vector<unknown>
    int total = 0;
    for (auto n : nums) {
        total += n;
    }
    return total;
}

void main() {
    log("info", "hello", 42, 3.14);
    auto s = sum(1, 2, 3, 4);   // 10
}
```

#### Rules

- `...name` at the end of the parameter list collects remaining arguments.
- The collected arguments become a `vector`.
- If the compiler can determine a common type, it uses that; otherwise it uses `vector<unknown>`.
- Similar to Node.js rest parameters, but typed.

### 6.17 unknown Type

`unknown` is a built-in type that can hold any value.

```xmcpp
unknown x = 42;
x = "hello";
x = vector<int>{1, 2, 3};

// must check / convert before use
if (x.is<int>()) {
    int n = x.as<int>();
    println(n);
}
```

#### Rules

- `unknown` can store any type.
- To use the value, you must explicitly convert it (`as<T>()` or type conversion).
- Useful for variadic arguments, reflection results, and dynamic data.
- It is a reference type.

### 6.18 Type Conversion (Go-style)

Explicit type conversion uses Go-like syntax: `T(value)`.

```xmcpp
int i = 42;
f64 f = f64(i);             // 42.0

f64 x = 3.99;
int y = int(x);             // 3 (truncates)

string s = "123";
int n = int(s);             // 123 (parses)

byte b = byte(255);
int v = int(b);

// from unknown
unknown u = "hello";
string str = string(u);
```

#### Rules

- Conversion is explicit: `TargetType(expr)`.
- Numeric conversions follow common truncation / rounding rules.
- String ↔ number conversions parse or format.
- Conversion from `unknown` requires the dynamic type to match (otherwise runtime error).
- No implicit conversion between unrelated types.

xmcpp supports **Go-style pointers**.

```xmcpp
int x = 10;
int* p = &x;          // take address
println(*p);          // dereference → 10

*p = 20;
println(x);           // 20

int* q = nil;         // nil pointer
if (q == nil) {
    println("q is nil");
}
```

#### With Struct / Class

```xmcpp
struct Point {
    f64 x;
    f64 y;
};

Point pt = {1.0, 2.0};
Point* pp = &pt;

println(pp->x);       // 1.0
pp->y = 3.0;
```

#### Rules

- `T*` is a pointer to type `T`.
- `&expr` takes the address of a variable.
- `*p` dereferences a pointer.
- `p->member` is shorthand for `(*p).member`.
- Pointers can be `nil`.
- **No pointer arithmetic** (`p++`, `p + 1` are not allowed).
- Pointers are also reference-counted when they point to heap objects.
- Prefer references / objects for most cases; use pointers when you need explicit optional or mutable sharing semantics (similar to Go).

#### Notes

- This coexists with the earlier “no raw pointers” rule: there is no C-style unsafe pointer arithmetic or manual memory management via pointers.
- The common case remains reference types; pointers are available when Go-like explicit pointing is desired.

xmcpp has a built-in `error` interface.

```xmcpp
interface error {
    int code();
    string message();
};
```

#### Implementing error

```xmcpp
class FileError : error {
public:
    int err_code;
    string msg;

    FileError(int c, string m) : err_code(c), msg(m) {}

    int code() override {
        return err_code;
    }

    string message() override {
        return msg;
    }
};
```

#### Usage with try / catch

```xmcpp
void open_file(string path) {
    if (path == "") {
        throw FileError(404, "path is empty");
    }
}

void main() {
    try {
        open_file("");
    }
    catch (error e) {
        println(e.code());       // 404
        println(e.message());    // "path is empty"
    }
}
```

#### Rules

- `error` is a built-in interface.
- Any type that implements `code()` and `message()` can be used as an `error`.
- It is the recommended type to throw for recoverable errors.
- Can be caught specifically (`catch (error e)`) or together with other types.
- Returning `error` (or `nil`) is also a common pattern for functions that may fail.

xmcpp supports C++-style `try` / `catch` / `throw`.

```xmcpp
class MyError {
public:
    string message;
    MyError(string msg) : message(msg) {}
};

void risky() {
    throw MyError("something went wrong");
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

#### Syntax

```xmcpp
try {
    // code that may throw
}
catch (ErrorType e) {
    // handle specific type
}
catch (...) {
    // catch all
}
```

#### Rules

- `throw expr` throws an exception (any reference type can be thrown).
- `catch` clauses are matched by type (most derived first).
- `catch (...)` catches anything.
- Exceptions are reference-counted heap objects.
- Uncaught exceptions terminate the fiber (or the program if in main).
- `defer` still runs when an exception is thrown.

Data members can have **Go-style tags**.

```xmcpp
struct User {
    string name `json:"name" xml:"user_name"`;
    int    age  `json:"age"`;
    string email `json:"email,omitempty"`;
};

class Product {
public:
    string id    `db:"product_id" json:"id"`;
    f64    price `json:"price"`;
private:
    int    stock `json:"-"`;          // ignored by json
};
```

#### Syntax

```
type name `key:"value" key2:"value2"`;
```

- Tags are string literals in backticks.
- Multiple key-value pairs separated by spaces.
- Commonly used for serialization, ORM, validation, etc.

#### Reading Tags via Reflection

```xmcpp
auto info = reflect(User);
auto name_field = info.field("name");

auto json_tag = name_field.tag("json");   // "name"
auto xml_tag  = name_field.tag("xml");    // "user_name"
```

#### Notes

- Tags are compile-time metadata attached to fields.
- They work on both `struct` and `class` data members.
- Can be combined with decorators if needed.
- Reflection provides a way to query tags by key.
- Typical use cases: JSON/XML serialization, database mapping, form binding.

xmcpp supports decorators (similar to C++ attributes or Python/TypeScript decorators).

#### Syntax

```xmcpp
@decorator_name
@decorator_name(arg1, arg2)
```

#### On Functions

```xmcpp
@deprecated
void old_function() {
    // ...
}

@inline
int fast_add(int a, int b) {
    return a + b;
}

@route("/api/user")
string get_user(int id) {
    return "user";
}
```

#### On Classes

```xmcpp
@serializable
class User {
public:
    string name;
    int age;
};
```

#### On Fields

```xmcpp
class Config {
public:
    @required
    string host;

    @default(8080)
    int port;
};
```

#### Built-in Decorators (examples)

| Decorator       | Meaning                              |
|-----------------|--------------------------------------|
| `@deprecated`   | Mark as deprecated                   |
| `@inline`       | Suggest inlining                     |
| `@serializable` | Enable reflection-based serialization|
| `@required`     | Field must be set                    |
| `@default(v)`   | Default value                        |

#### Custom Decorators

Decorators can be user-defined and are visible via reflection:

```xmcpp
auto info = reflect(User);
if (info.has_decorator("serializable")) {
    // do serialization
}
```

#### Rules

- Decorators are compile-time metadata.
- They can appear on functions, classes, structs, and fields.
- Multiple decorators can be stacked.
- The compiler and reflection system can read them.
- They do not change the core language semantics unless a specific decorator is defined to do so.

xmcpp provides built-in reflection for types, members, and functions.

#### Type Information

```xmcpp
struct Point {
    f64 x;
    f64 y;
};

void main() {
    auto info = reflect(Point);

    println(info.name());               // "Point"
    println(info.is_struct());          // true
    println(info.field_count());        // 2

    for (auto field : info.fields()) {
        println(field.name());          // "x", "y"
        println(field.type().name());   // "f64"
    }
}
```

#### Reading and Writing Fields

```xmcpp
auto p = Point{1.0, 2.0};
auto info = reflect(p);

auto x_field = info.field("x");
println(x_field.get<f64>());           // 1.0

x_field.set(10.0);
println(p.x);                          // 10.0
```

#### Class and Methods

```xmcpp
class Counter {
public:
    int get() { return value; }
    void add(int n) { value += n; }
private:
    int value;
};

void main() {
    auto c = Counter(0);
    auto info = reflect(c);

    for (auto m : info.methods()) {
        println(m.name());
    }

    // call method by name
    info.call("add", 5);
    println(info.call<int>("get"));    // 5
}
```

#### Capabilities

- Get type name, kind (`struct` / `class` / `interface` / built-in)
- Enumerate fields and methods
- Read and write field values
- Invoke methods by name
- Works on both compile-time-known types and runtime objects
- Reflection data is generated by the compiler (no external tool needed)

#### Notes

- Reflection is available for user-defined types and built-in containers.
- Private members can be accessed via reflection (useful for serialization, debugging).
- Performance-sensitive code should avoid heavy reflection in hot paths.

#### struct

- Keyword: `struct`
- **Only data members**, no member functions.
- All members are public by default.
- Used for simple data aggregation.

```xmcpp
struct Point {
    f64 x;
    f64 y;
};

auto p = Point{1.0, 2.0};
println(p.x);
```

#### class

- Keyword: `class`
- Can have both **data members** and **member functions**.
- Supports access control: `public`, `protected`, `private`.
- All member functions are virtual by default.
- Default access is `private` (C++ style).

```xmcpp
class Counter {
public:
    Counter(int v) : value(v) {}

    int get() {
        return value;
    }

    void add(int n) {
        value += n;
    }

protected:
    void internal_reset() {
        value = 0;
    }

private:
    int value;
};

void main() {
    auto c = Counter(10);
    c.add(5);
    println(c.get());
}
```

#### Access Control

| Specifier   | Meaning                                      |
|-------------|----------------------------------------------|
| `public`    | Accessible from anywhere                     |
| `protected` | Accessible from the class and derived classes|
| `private`   | Accessible only from within the class        |

- `struct` has no access control (all public).
- `class` defaults to `private` if no specifier is given.

xmcpp supports explicit **interface** types.

```xmcpp
interface Drawable {
    void draw();
    f64 area();
};

class Circle : Drawable {
    f64 r;

    void draw() override {
        println("drawing circle");
    }

    f64 area() override {
        return 3.14159 * r * r;
    }
};

class Rect : Drawable {
    f64 w, h;

    void draw() override {
        println("drawing rect");
    }

    f64 area() override {
        return w * h;
    }
};

void render(Drawable d) {
    d.draw();
    println(d.area());
}

void main() {
    auto c = Circle{5.0};
    auto r = Rect{3.0, 4.0};

    render(c);
    render(r);
}
```

#### Rules

- An `interface` only declares methods (no data members).
- All methods in an interface are pure virtual.
- A `struct` implements an interface by inheriting from it and providing the methods.
- Interfaces are reference types.
- A type can implement multiple interfaces.
- Interface values hold a reference to the concrete object + type information (for dynamic dispatch).

#### Multiple Interfaces

```xmcpp
interface Printable {
    string to_string();
};

class Circle : Drawable, Printable {
    // must implement both Drawable and Printable
};
```

#### All Member Functions Are Virtual

In xmcpp, **all member functions are virtual by default**.

```xmcpp
struct Shape {
    virtual f64 area() {          // virtual is optional, all are virtual
        return 0.0;
    }
};

struct Circle : Shape {
    f64 r;

    f64 area() override {         // override is optional but recommended
        return 3.14159 * r * r;
    }
};

void main() {
    Shape s = Circle{2.0};        // actually a reference
    println(s.area());            // calls Circle::area
}
```

- No need to write `virtual` (it is the default).
- `override` is optional but can be used for clarity.
- Dynamic dispatch is used when calling through a base reference.

#### Function Overloading

Functions can be overloaded based on parameter types (C++ style).

```xmcpp
void print(int x) {
    println("int: " + x);
}

void print(string s) {
    println("string: " + s);
}

void print(f64 x) {
    println("f64: " + x);
}

void main() {
    print(42);            // calls print(int)
    print("hello");       // calls print(string)
    print(3.14);          // calls print(f64)
}
```

- Overload resolution follows C++ rules where practical.
- Applies to both free functions and member functions.
- Return type alone cannot be used to distinguish overloads.

xmcpp supports C++-style operator overloading.

```xmcpp
class Vec2 {
    f64 x;
    f64 y;

    // member operator
    Vec2 operator+(Vec2 other) {
        return Vec2{x + other.x, y + other.y};
    }

    Vec2 operator*(f64 s) {
        return Vec2{x * s, y * s};
    }
};

// non-member operator
Vec2 operator*(f64 s, Vec2 v) {
    return v * s;
}

void main() {
    auto a = Vec2{1.0, 2.0};
    auto b = Vec2{3.0, 4.0};
    auto c = a + b;          // calls a.operator+(b)
    auto d = c * 2.0;
    auto e = 3.0 * d;        // calls non-member operator*
}
```

#### Supported Operators

Most C++ operators can be overloaded, including:

- Arithmetic: `+` `-` `*` `/` `%`
- Comparison: `==` `!=` `<` `>` `<=` `>=`
- Assignment: `=` `+=` `-=` etc.
- Subscript: `[]`
- Call: `()`
- Increment/Decrement: `++` `--`

#### Rules

- Can be defined as member functions or free functions.
- At least one operand must be a user-defined type.
- Follows C++ overload resolution rules where practical.
- Operators on built-in types (`int`, `f64`, `string`, etc.) cannot be changed.

xmcpp supports references to functions and member functions.

#### Free Function Reference

```xmcpp
int add(int a, int b) {
    return a + b;
}

void main() {
    // function reference
    auto f = &add;
    auto result = f(3, 4);   // 7
}
```

#### Member Function Reference

```xmcpp
class Counter {
    int value;

    int get() {
        return value;
    }

    void add(int n) {
        value += n;
    }
};

void main() {
    auto c = Counter{10};

    // member function reference
    auto getter = &Counter::get;
    auto adder  = &Counter::add;

    auto v = (c.*getter)();     // 10
    (c.*adder)(5);
    println(c.value);           // 15
}
```

#### Notes

- `&function_name` creates a reference to a free function.
- `&Class::method` creates a reference to a member function.
- Member function references are called with the `.*` operator (object on the left).
- Function references are heap-allocated, reference-counted objects.
- They can be stored, passed, and returned like other reference types.

xmcpp supports lambdas with a concise syntax:

```xmcpp
// basic lambda
auto add = [](int a, int b) {
    return a + b;
};

// with explicit return type
auto mul = [](int a, int b) -> int {
    return a * b;
};

// capturing by reference (default for reference types)
auto factor = 10;
auto scale = [&factor](int x) {
    return x * factor;
};

// usage
auto result = add(3, 4);
```

#### Syntax

```
[capture](parameters) -> return_type { body }
```

- `capture` can be empty `[]`, `[&]` (capture all by reference), or explicit `[&x, y]`.
- Return type is optional (inferred when possible).
- Lambdas are reference-counted heap objects (closures).
- They can be stored in `auto` variables or passed to functions.

#### Example with vector

```xmcpp
auto nums = vector<int>{1, 2, 3, 4, 5};
auto doubled = nums.map([](int x) { return x * 2; });
```

```xmcpp
void example() {
    auto x = 10;
    defer println("deferred: " + x);

    if (x > 5) {
        return;
    }
}
```

```xmcpp
int factorial(int n) {
    if (n <= 1) return 1;
    return n * factorial(n - 1);
}

void main() {
    auto result = factorial(5);
    println(result);
}
```

- Function definition uses C++ style: return type first, then name, then parameters with type before name.
- `auto` for local variables with type inference (C++ style). Explicit types are also allowed.
- `struct` for data structures.
- No classes with inheritance by default (composition preferred). Optional `class` with limited inheritance later.
- `defer` for deferred execution (Go style).
- No `fn` keyword.

## 7. LLVM IR Generation

xmcpp compiles directly to LLVM IR.

- Each module produces LLVM IR.
- Built-in types map to efficient LLVM constructs:
  - Value types (`i8`, `i16`, `i32`, `i64`, `i128`, `u8`, `u16`, `u32`, `u64`, `u128`, `f64`, `byte`, `char`, `bool`) → direct LLVM integers/floats
  - Reference types (`string`, `vector`, `map`, `decimal`, user structs, etc.) → fat pointer + reference count
  - `string` → `{ ptr, len, refcount }`
  - `vector<T>` → dynamic array with capacity + refcount
  - `map` → hash table + refcount
  - `decimal` → compiler runtime decimal type with refcount
- No separate compilation of headers.
- Final linking is done by `llc` + system linker, or via LLVM's own tools.

Example compilation flow:

```
xmcpp source.xmcpp → LLVM IR (.ll) → llc → object → link → executable
```

## 8. Memory Model

### 8.1 No Pointers, No Stack Allocation

xmcpp has **no pointer type**. There is no `&`, `*`, or manual address manipulation.

**All data is allocated on the heap**, including:

- Local variables
- Temporary values
- Function parameters (for reference types)
- Return values

There is **no stack allocation** of user data. The call stack only stores control information and references (handles) to heap objects.

### 8.2 Value Types vs Reference Types

Even value types (`i32`, `i64`, `f64`, `byte`, `char`, `bool`) are boxed on the heap when stored as variables or passed around. Only extremely short-lived compiler-internal temporaries may stay in registers.

- **Value types** (integers, `f64`, `byte`, `char`, `bool`):
  - When used as variables or stored in containers → boxed on the heap with reference counting.
  - The compiler may keep them in registers for pure computation.

- **Reference types** (`string`, `vector`, `map`, `decimal`, user `struct`s, etc.):
  - Always heap-allocated.
  - Managed by reference counting.

### 8.3 Arrays and Collections

All arrays and collections live on the heap.

- Elements that are value types are stored as boxed references (or inline if the compiler can prove it is safe and beneficial, but the default is heap).
- Elements that are reference types are stored as references.

```xmcpp
// All of these are heap-allocated
auto nums: array<i32, 4> = {1, 2, 3, 4};
auto names: array<string, 2> = {"alice", "bob"};

auto prices: vector<decimal> = {};
prices.push(decimal("19.99"));
```

### 8.4 Reference Counting and Smart-Pointer Style

All reference types behave like **C++ smart pointers** (`shared_ptr`-like):

- Copying a reference increments the reference count.
- Destroying a reference decrements the reference count.
- When the count reaches zero, the object is deallocated.
- The reference itself is a small handle (pointer + metadata), not the object data.

```xmcpp
auto a: string = "hello";     // refcount = 1
auto b = a;                   // refcount = 2 (copy of reference)
// a and b go out of scope → refcount = 0 → free
```

### 8.5 Thread-Local Allocation (tcmalloc-inspired)

Memory allocation follows a **tcmalloc-style** design:

- **Each thread has its own thread-local cache** (small free lists for common sizes).
- Fast path: allocation and deallocation hit the thread-local cache (no locks).
- When the thread-local cache is empty or too full, it interacts with a **central heap**.
- The central heap manages larger spans and transfers memory between threads.
- Reference counting is atomic when the object may be shared across threads.

Benefits:
- Very low allocation latency in the common case.
- Reduced lock contention.
- Suitable for multi-threaded programs.

### 8.6 Object Layout

A typical reference-counted object in memory:

```
[ refcount (atomic) | type info | payload ... ]
```

The user-visible reference is a pointer to this header (or a fat pointer containing the header address + extra metadata if needed).

### 8.7 Function Parameters (Pass by Value)

**All function parameters are passed by value.**

- For value types (`int`, `f64`, `byte`, `char`, `bool`): the value is copied.
- For reference types (`string`, `vector`, `class` objects, interfaces, etc.): the **reference** (handle) is copied. The object itself is not copied. Reference count is incremented.
- For pointers (`T*`): the pointer value is copied.

```xmcpp
void modify_int(int x) {
    x = 100;                 // only modifies the copy
}

void modify_string(string s) {
    s = "changed";           // only changes the local reference
}

void modify_object(Counter c) {
    c.add(10);               // modifies the shared object (reference copied)
}

void modify_via_pointer(int* p) {
    *p = 100;                // modifies the pointed-to value
}

void main() {
    int a = 1;
    modify_int(a);           // a remains 1

    string s = "hello";
    modify_string(s);        // s remains "hello"

    auto c = Counter(0);
    modify_object(c);        // c is modified (shared)

    modify_via_pointer(&a);  // a becomes 100
}
```

#### Summary

| Parameter Type     | What is Copied          | Effect on Original      |
|--------------------|-------------------------|-------------------------|
| Value type         | The value itself        | No effect               |
| Reference type     | The reference (handle)  | Shared object can be mutated |
| Pointer            | The pointer value       | Pointed-to data can be mutated |

- All user-visible variables and parameters are references to heap objects.
- Value types are boxed when they become variables or are passed to functions.
- Temporary pure computations may stay in registers, but anything that has a name or escapes is on the heap.

```xmcpp
void process(string s) {          // s is a heap reference
    auto x: i32 = 42;             // x is boxed on the heap
    println(s);
}
```

## 9. Concurrency Model

### 9.1 Fibers and Promise (Node.js style)

xmcpp has **no `spawn`**. Concurrency is expressed with **Promise**, following Node.js style.

```xmcpp
async string fetch_user(int id) {
    auto data = await http.get("/user/" + id);
    return data.body;
}

void main() {
    // Calling an async function returns a Promise
    auto p1: Promise<string> = fetch_user(1);
    auto p2: Promise<string> = fetch_user(2);

    // await a Promise
    auto user1 = await p1;
    auto user2 = await p2;

    println(user1);
    println(user2);
}
```

#### Promise

- `Promise<T>` is a built-in type.
- Calling an `async fn` returns a `Promise<T>`.
- A Promise represents a fiber that will eventually produce a value of type `T`.
- Promises are reference-counted heap objects.

#### await

- `await promise` suspends the current fiber until the Promise is resolved.
- When the Promise completes, the fiber resumes with the result.
- Syntax and behavior are intentionally close to Node.js.

#### async fn

- An `async fn` always returns a `Promise`.
- Inside an `async fn`, you can use `await`.

```xmcpp
async vector<string> load_all() {
    auto p1 = fetch_user(1);
    auto p2 = fetch_user(2);
    return { await p1, await p2 };
}
```

#### Creating a Promise manually (optional)

```xmcpp
auto p = Promise<i32>.resolve(42);
auto v = await p;   // 42
```

### 9.2 Runtime Thread Pool (Go-like)

### 9.2 Runtime Thread Pool (Go-like)

### 9.2 Runtime Thread Pool (Go-like)

Under the hood, the runtime uses a **thread pool** to execute fibers:

- At startup, the runtime queries the number of CPU cores.
- It creates **exactly one worker thread per logical core** (e.g. 8 cores → 8 threads).
- **At most N fibers run simultaneously**, where N is the number of worker threads.
- All other fibers are suspended and waiting to be scheduled.
- The scheduler multiplexes many fibers onto these fixed worker threads.

This is the same philosophy as Go: the number of OS threads is tied to CPU cores, and a large number of lightweight fibers are scheduled on top of them.

### 9.3 Async / Await and Promise

- `Promise<T>` is a first-class built-in type.
- `await` only suspends the current fiber, not the worker thread.
- Multiple fibers can wait on different Promises concurrently.
- The programming model is intentionally close to Node.js `async`/`await` + `Promise`.

### 9.4 Scheduling

- Fibers are cooperatively scheduled.
- A fiber yields at `await` points, explicit `yield`, or when the runtime performs blocking operations.
- The scheduler picks a ready fiber and runs it on an available worker thread.
- Because there are only as many worker threads as CPU cores, the maximum number of simultaneously executing fibers equals the core count.

### 9.4 Example

```xmcpp
module main;

import std.io;

void task(int n) {
    println("running task " + n);
}

void main() {
    for (int i = 0; i < 1000; i++) {
        auto p = task(i);
    }
}
```

## 10. Example Program

```xmcpp
module main;

import std.io;

void main() {
    auto name: string = "xmcpp";
    auto numbers: vector<int> = {1, 2, 3, 4, 5};

    println("Hello from " + name);

    for (auto n : numbers) {
        if (n % 2 == 0) {
            println(n);
        }
    }
}
```

## 11. Differences from C++

| Feature              | C++                  | xmcpp                     |
|----------------------|----------------------|---------------------------|
| Headers              | Yes (`#include`)     | No                        |
| Macros               | Yes                  | No                        |
| Modules              | C++20 (optional)     | Required & simple         |
| string / vector      | Library types        | Built-in                  |
| Templates            | Full power + complexity | Simplified generics   |
| Compilation model    | Multiple TUs + link  | Direct to LLVM IR         |
| Conditional compile  | Preprocessor         | Compiler flags            |

## 12. Roadmap (Suggested)

- v0.1: Core language + built-ins + LLVM backend
- v0.2: Better generics constraints, more standard collections
- v0.3: Interop with existing C libraries
- Future: Optional C++ compatibility mode (limited)

---

**Status**: Draft specification for discussion and implementation.
**Target**: Fast-to-compile, clean, LLVM-based systems language with C++ familiarity.
