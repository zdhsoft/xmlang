# xmcpp 语言特性概览

> 详细规范见 `xmcpp-spec-v0.1.md`，完整需求见 `requirements.md`

## 核心设计

| 特性 | 说明 |
|------|------|
| 无头文件 | 使用 `import` / `export` |
| 无通用宏 | 仅保留 `#define` / `#const` 用于编译开关 |
| 内建类型 | `string`、`vector`、`map`、`decimal`、`error` 等 |
| 内存模型 | 全堆分配 + 引用计数 |
| 并发 | 纤程 + `Promise` / `await` |
| 输出 | LLVM IR |
| 执行方式 | 直接运行 / 编译 / REPL |

## 模块

```xmcpp
import math;
import math as m;
import { add, sub } from math;
import { add as addNum } from math;

export int add(int a, int b) {
    return a + b;
}
```

## 基本类型

- 整数：`i8` `i16` `i32` `i64` `i128` + 无符号版本
- `f64`（仅 64 位浮点）
- `decimal`（高精度十进制）
- `string`（不可变 + Copy-on-Write）
- `byte`、`char`（32 位 Unicode）
- `bool`、`nil`

## 函数

```xmcpp
int add(int a, int b) {
    return a + b;
}

void main() {
    auto result = add(1, 2);
    println(result);
}
```

## 类与结构体

```xmcpp
struct Point {
    f64 x;
    f64 y;
};

class Counter {
public:
    Counter(int v) : value(v) {}
    int get() { return value; }
    void add(int n) { value += n; }
private:
    int value;
};
```

- `struct`：只有数据成员
- `class`：有方法和数据，成员函数默认虚函数
- 支持接口、访问控制

## 并发

```xmcpp
async string fetch(string url) {
    auto data = await http.get(url);
    return data.body;
}

void main() {
    auto p = fetch("https://example.com");
    auto result = await p;
    println(result);
}
```

## 错误处理

```xmcpp
interface error {
    int code();
    string message();
};

try {
    risky();
} catch (error e) {
    println(e.message());
}
```

## 编译开关

```xmcpp
#define DEBUG
#const VERSION 1

#ifdef DEBUG
    println("debug");
#endif
```

支持 `.def` 文件和 `#import`。

## 其他特性

- 枚举（可遍历、可获取名称）
- 反射
- 装饰器 `@name`
- Go 风格字段 tag `` `json:"name"` ``
- lambda
- 函数引用
- 运算符重载
- `defer`
- 语法糖：解构、多返回值、可选链、`out` 跳出块等
