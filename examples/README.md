# 示例程序

本目录包含入门示例，以及覆盖 `docs/syntactic-sugar.md` 全部语法糖的示例。

在仓库根目录先生成编译器：

```bash
go build -o dist/xmcpp ./compiler/cmd/xmcpp
```

## 入门

```bash
./dist/xmcpp run examples/hello.xmcpp
./dist/xmcpp run examples/fibonacci.xmcpp
./dist/xmcpp run examples/console.xmcpp
./dist/xmcpp run examples/sugar_demo.xmcpp
./dist/xmcpp run examples/import_demo/main.xmcpp
```

Node.js / V8 风格 `string` 示例见 `examples/string.xmcpp`，用于对照 `docs/language-spec.md` §4.4。Node.js `Buffer` 风格 `buffer` 示例见 `examples/buffer.xmcpp`，用于对照 `docs/language-spec.md` §4.5。

## 语法糖对照

| 编号 | 语法糖 | 示例 |
|------|--------|------|
| 2.1 | `auto` 类型推断 | `examples/sugar/2_1_auto.xmcpp` |
| 2.2 | 不支持 `:=` | `examples/sugar/2_2_no_colon_equals.xmcpp` |
| 2.3 | `const` | `examples/sugar/2_3_const.xmcpp` |
| 2.4 | 初始化列表 | `examples/sugar/2_4_init_list.xmcpp` |
| 2.5 | `if (auto n = expr)` | `examples/sugar/2_5_if_auto.xmcpp` |
| 2.6 | `if (x)` / `if (!x)` | `examples/sugar/2_6_nil_truthiness.xmcpp` |
| 2.7 | 类型别名 | `examples/sugar/2_7_type_alias.xmcpp` |
| 3.1 | 位置解构 | `examples/sugar/3_1_positional_destructure.xmcpp` |
| 3.2 | 对象解构 | `examples/sugar/3_2_object_destructure.xmcpp` |
| 3.3 | 多返回值 | `examples/sugar/3_3_multi_return.xmcpp` |
| 4.1 | 模板字符串 | `examples/sugar/4_1_template_string.xmcpp` |
| 4.2 | 范围表达式 | `examples/sugar/4_2_range.xmcpp` |
| 4.3 | 可选链 `?.` | `examples/sugar/4_3_optional_chain.xmcpp` |
| 4.4 | 空值合并 `??` | `examples/sugar/4_4_coalesce.xmcpp` |
| 4.5 | 扩展运算符 `...` | `examples/sugar/4_5_spread.xmcpp` |
| 4.6 | 字符串链式调用 | `examples/sugar/4_6_string_chain.xmcpp` |
| 4.7 | `T(value)` 转换 | `examples/sugar/4_7_convert.xmcpp` |
| 4.8 | `unknown` 的 `is` / `as` | `examples/sugar/4_8_unknown.xmcpp` |
| 4.9 | Lambda | `examples/sugar/4_9_lambda.xmcpp` |
| 4.10 | 指针简写 | `examples/sugar/4_10_pointer.xmcpp` |
| 4.11 | 函数引用 | `examples/sugar/4_11_func_ref.xmcpp` |
| 4.12 | 运算符重载 | `examples/sugar/4_12_operator.xmcpp` |
| 4.13 | `nil` | `examples/sugar/4_13_nil.xmcpp` |
| 5.1 | 范围 `for` | `examples/sugar/5_1_range_for.xmcpp` |
| 5.2 | 枚举遍历 | `examples/sugar/5_2_enum_for.xmcpp` |
| 5.3 | 块级 `break` | `examples/sugar/5_3_block_break.xmcpp` |
| 5.4 | `out` | `examples/sugar/5_4_out.xmcpp` |
| 5.5 | `defer` | `examples/sugar/5_5_defer.xmcpp` |
| 5.6 | 异常处理 | `examples/sugar/5_6_exceptions.xmcpp` |
| 5.7 | `go` / `chan` / `select` | `examples/sugar/5_7_goroutine.xmcpp` |
| 6.1 | 可变参数 | `examples/sugar/6_1_variadic.xmcpp` |
| 6.2 | 函数重载 | `examples/sugar/6_2_overload.xmcpp` |
| 6.3 | 默认虚函数 | `examples/sugar/6_3_virtual.xmcpp` |
| 6.4 | `impl:` 接口实现 | `examples/sugar/6_4_impl.xmcpp` |
| 6.5 | `init` 初始化块 | `examples/sugar/6_5_init.xmcpp` |
| 7.1 | 枚举 `.name()` | `examples/sugar/7_1_enum_name.xmcpp` |
| 7.2 | `nameof` | `examples/sugar/7_2_nameof.xmcpp` |
| 7.3 | 字段 tag | `examples/sugar/7_3_field_tags.xmcpp` |
| 7.4 | 装饰器 | `examples/sugar/7_4_decorators.xmcpp` |
| 7.5 | 反射 API | `examples/sugar/7_5_reflect.xmcpp` |
| 8.1 | 导入导出简写 | `examples/import_demo/main.xmcpp` |
| 8.2 | `#define` / `#const` / `#import` | `examples/sugar/8_2_switches.xmcpp` |
| 8.3 | 条件编译 | `examples/sugar/8_3_conditional.xmcpp` |
| 8.4 | `__LINE__` 等特殊值 | `examples/sugar/8_4_special_values.xmcpp` |
| 8.5 | 系统预定义 | `examples/sugar/8_5_system_defs.xmcpp` |

运行单个语法糖示例：

```bash
./dist/xmcpp run examples/sugar/2_1_auto.xmcpp
./dist/xmcpp run examples/sugar/8_3_conditional.xmcpp --feature=debug
./dist/xmcpp run examples/sugar/8_5_system_defs.xmcpp --debug
```

示例按 `docs/syntactic-sugar.md` 与 `docs/language-spec.md` 书写，并可编译运行。
