// xmcpp 内建语言知识库：关键字、类型、内建函数、装饰器、编译指令与标准库接口。
// 供补全、悬停提示、签名帮助使用；也是语言规范的可执行版本。
'use strict';

const K = {
  KEYWORD: 'keyword',
  TYPE: 'type',
  FUNCTION: 'function',
  METHOD: 'method',
  FIELD: 'field',
  VARIABLE: 'variable',
  CONSTANT: 'constant',
  CLASS: 'class',
  STRUCT: 'struct',
  INTERFACE: 'interface',
  ENUM: 'enum',
  ENUM_MEMBER: 'enumMember',
  CONSTRUCTOR: 'constructor',
  MODULE: 'module',
  SNIPPET: 'snippet',
  OPERATOR: 'operator',
  MACRO: 'macro',
  DECORATOR: 'decorator',
  DIRECTIVE: 'directive',
  CONSTRAINT: 'constraint',
  TYPE_PARAM: 'typeParameter',
};

// ---------------------------------------------------------------------------
// 关键字
// ---------------------------------------------------------------------------

const KEYWORDS = [
  { label: 'import', detail: '导入模块', documentation: '导入其他模块。`import mod;` 直接引入导出符号，`import mod as m;` 使用别名，`import { a, b } from mod;` 选择性导入。' },
  { label: 'export', detail: '导出声明', documentation: '将函数、类、结构体、接口、枚举、类型别名或常量导出给其他模块。' },
  { label: 'as', detail: '别名 / 类型断言辅助', documentation: '用于 `import ... as alias;` 与 `import { name as alias } from ...;`。' },
  { label: 'from', detail: '选择性导入来源', documentation: '`import { add, sub } from math;` 中指定模块。' },
  { label: 'struct', detail: '结构体', documentation: 'struct 的数据成员和方法全部 public，可有构造函数、init 和模板；方法非虚，不支持派生、析构和 `impl:`。未声明构造函数时使用聚合初始化 `Point{1.0, 2.0}`。' },
  { label: 'class', detail: '类', documentation: 'class 包含数据成员和成员函数，默认 private，支持构造函数、析构函数、init、单继承；接口用 `impl:` 实现，例如 `class Circle impl: Drawable`。' },
  { label: 'interface', detail: '接口', documentation: '接口只声明方法签名，供编译器检查实现方是否提供匹配方法；类用 `impl:` 实现接口，接口类型可用于变量、参数、返回值和字段。' },
  { label: 'enum', detail: '枚举', documentation: '枚举成员是编译期常量，默认底层类型 i32，可用 `Color.Red` 访问。' },
  { label: 'type', detail: '类型别名', documentation: '`type UserId = i64;` 为已有类型定义别名。' },
  { label: 'const', detail: '常量', documentation: '语言级常量，必须在声明时初始化且不可修改；例如 `const i32 N = 10;`。' },
  { label: 'auto', detail: '类型推断', documentation: '`auto x = expr;` 由右侧表达式推断类型，可同时显式标注：`auto x: i32 = 42;`。' },
  { label: 'void', detail: '无返回值类型', documentation: '用于没有返回值的函数，例如 `void main()`。' },
  { label: 'static', detail: '静态成员', documentation: '静态字段/方法属于类型而不是实例，静态方法没有 this。' },
  { label: 'public', detail: '公开访问权限', documentation: '在类中声明公开成员区段：`public:`。' },
  { label: 'protected', detail: '保护访问权限', documentation: '只在类和派生类中可访问：`protected:`。' },
  { label: 'private', detail: '私有访问权限', documentation: '只在类内部可访问，类默认访问级别：`private:`。' },
  { label: 'override', detail: '重写基类方法', documentation: '成员函数默认是虚函数，override 可选但推荐写出。' },
  { label: 'virtual', detail: '虚函数标记', documentation: '成员函数默认即虚函数，可省略 virtual。' },
  { label: 'final', detail: '禁止继承 / 重写', documentation: '标记在类上禁止被继承，标记在方法上禁止被派生类重写。' },
  { label: 'impl', detail: '实现接口', documentation: '类用 `impl:` 列出要实现的接口，例如 `class Circle impl: Drawable, Printable` 或 `class a : Base impl: IColor`。' },
  { label: 'init', detail: '初始化块', documentation: '`init { ... }` 在字段初始化之后、构造函数体之前执行；class 和 struct 都可声明。' },
  { label: 'operator', detail: '运算符重载', documentation: '定义运算符重载方法，例如 `Vec2 operator+(Vec2 other) { ... }`。' },
  { label: 'where', detail: '泛型约束子句', documentation: '例如 `T max<T>(T a, T b) where T: Comparable { ... }`。' },
  { label: 'extern', detail: '外部声明', documentation: '声明由外部提供的函数或符号。' },
  { label: 'go', detail: '启动 goroutine', documentation: '`go f(...)` 启动新的 goroutine。任意普通函数、方法和立即调用的 lambda 都可以这样启动。' },
  { label: 'select', detail: '多路等待 channel', documentation: '`select { case ...: ...; default: ... }` 等待多个 channel 操作，规则与 Go 相同。' },
  { label: 'reflect', detail: '反射内建', documentation: '`reflect(type_or_value)` 返回 TypeInfo，可读取类型、字段、方法和元数据。' },
  { label: 'nameof', detail: '名称内建', documentation: '`nameof(identifier)` 在编译期返回标识符名称字符串。' },
  { label: 'this', detail: '当前对象指针', documentation: '成员函数中指向当前对象（`this->field`，函数内可省略 `this->`）。' },
  { label: 'super', detail: '基类引用', documentation: '用于调用基类实现，例如 `super.method(...)`。' },
  { label: 'true', detail: '布尔真', documentation: 'bool 字面量 true。' },
  { label: 'false', detail: '布尔假', documentation: 'bool 字面量 false。' },
  { label: 'nil', detail: '空引用', documentation: '引用类型的空值/零值，可赋值给 string、buffer、vector、map、类对象、optional、指针等。' },
  // 控制流
  { label: 'if', detail: '条件语句', documentation: '`if (cond) { ... }`；数值不能隐式转 bool，`if (auto n = expr)` 可声明并判断变量。' },
  { label: 'else', detail: '否则分支', documentation: '与 if 搭配：`else { ... }` 或 `else if (...) { ... }`。' },
  { label: 'while', detail: '当型循环', documentation: '`while (cond) { ... }`。' },
  { label: 'do', detail: '直到型循环', documentation: '`do { ... } while (cond);`。' },
  { label: 'for', detail: '循环', documentation: '传统循环 `for (init; cond; step)` 或范围循环 `for (auto x : container)`。' },
  { label: 'switch', detail: '分支选择', documentation: '`switch (expr) { case ...: ...; default: ... }`，支持整数和枚举，不会隐式贯穿。' },
  { label: 'case', detail: 'switch 分支', documentation: 'case 标签必须是编译期常量，例如 `case Color.Red:`。' },
  { label: 'default', detail: 'switch 默认分支', documentation: '`default:` 匹配其余情况。' },
  { label: 'break', detail: '跳出循环 / switch / 块', documentation: '退出最近循环、switch 或普通 `{}` 语句块。' },
  { label: 'continue', detail: '继续下一次循环', documentation: '只能在循环中使用。' },
  { label: 'out', detail: '跳出语句块', documentation: '`out;` 退出最近语句块，`out label;` 退出指定标签块。' },
  { label: 'return', detail: '返回', documentation: '`return;` 或 `return expr;`，多返回值使用 `return [a, b];`。' },
  { label: 'defer', detail: '延迟执行', documentation: '`defer expr;` 在当前语句块退出时按 LIFO 顺序执行，return/break/异常时仍执行。' },
  { label: 'try', detail: '异常处理', documentation: '`try { ... } catch (Type e) { ... } finally { ... }`。' },
  { label: 'catch', detail: '捕获异常', documentation: '`catch (MyError e)`、`catch (error e)` 或兜底 `catch (...)`（必须最后）。' },
  { label: 'finally', detail: '收尾执行', documentation: '无论正常结束、return 还是异常都会执行。' },
  { label: 'throw', detail: '抛出异常', documentation: '`throw expr;` 抛出任意引用类型；catch 中 `throw;` 重新抛出当前异常。' },
];

const TYPE_ITEMS = [
  { label: 'void', detail: '空类型', documentation: '无返回值类型。' },
  { label: 'bool', detail: '布尔类型', documentation: '值为 `true` / `false`，不能与整数隐式转换。' },
  { label: 'i8', detail: '8 位有符号整数', documentation: '8 位有符号整数。' },
  { label: 'i16', detail: '16 位有符号整数', documentation: '16 位有符号整数。' },
  { label: 'i32', detail: '32 位有符号整数（默认）', documentation: '默认整数类型，整数字面量默认是 i32。' },
  { label: 'i64', detail: '64 位有符号整数', documentation: '64 位有符号整数。' },
  { label: 'i128', detail: '128 位有符号整数', documentation: '128 位有符号整数。' },
  { label: 'u8', detail: '8 位无符号整数', documentation: '8 位无符号整数。' },
  { label: 'u16', detail: '16 位无符号整数', documentation: '16 位无符号整数。' },
  { label: 'u32', detail: '32 位无符号整数', documentation: '32 位无符号整数（字面量后缀 `u`）。' },
  { label: 'u64', detail: '64 位无符号整数', documentation: '64 位无符号整数。' },
  { label: 'u128', detail: '128 位无符号整数', documentation: '128 位无符号整数。' },
  { label: 'byte', detail: '8 位无符号字节', documentation: '用于二进制数据、文件与网络 I/O。' },
  { label: 'char', detail: '32 位 Unicode 码点', documentation: '字符类型，例如 `\'A\'`、`\'中\'`。' },
  { label: 'f64', detail: '64 位浮点数', documentation: 'IEEE-754 双精度浮点，语言中唯一的浮点类型。' },
  { label: 'decimal', detail: '任意精度十进制数', documentation: '精确十进制运算，构造方式 `decimal("0.1")`。' },
  { label: 'string', detail: '内建不可变字符串', documentation: '与 `i32` 同类的内建基础类型。UTF-16 代码单元、V8 风格堆布局，API 对齐 Node.js `String`。支持模板字符串 `` `Hello ${name}` ``。示例：`string s = "hello";`', snippet: 'string ${1:name} = ${2:""};' },
  { label: 'buffer', detail: '内建可变字节缓冲', documentation: '与 `i32`、`string` 同类的内建基础类型。可变定长字节序列，布局与 API 对齐 Node.js `Buffer`。示例：`buffer buf = buffer.from("hello");`', snippet: 'buffer ${1:buf} = buffer.from(${2:""});' },
  { label: 'array', detail: '定长数组 array<T, N>', documentation: '固定长度数组，长度是类型的一部分：`array<i32, 4> a = {1, 2, 3, 4};`。', snippet: 'array<${1:i32}, ${2:4}> ${3:arr} = {${0}};' },
  { label: 'vector', detail: '动态数组 vector<T>', documentation: '运行时可增长的数组：`vector<i32> v = {1, 2, 3};`，支持 push/pop/size/map/filter 等。', snippet: 'vector<${1:i32}> ${2:v} = {${0}};' },
  { label: 'map', detail: '哈希表 map<K, V>', documentation: '`map<string, i32> m{{"a", 1}};`，支持 get/insert/contains/remove/size 等。', snippet: 'map<${1:string}, ${2:i32}> ${3:m}{};' },
  { label: 'set', detail: '哈希集合 set<T>', documentation: '`set<i32> s{1, 2, 3};`，支持 insert/contains/remove/size 等。', snippet: 'set<${1:i32}> ${2:s}{};' },
  { label: 'optional', detail: '可选值 optional<T>', documentation: '持有 T 或为空，支持 `has_value()`、`value()`、`value_or(default)`、`??`，条件中为真当且仅当有值。', snippet: 'optional<${1:i32}> ${2:opt} = nil;' },
  { label: 'unknown', detail: '动态类型', documentation: '可持有任意值，通过 `x.is<T>()` 和 `x.as<T>()` 安全使用。' },
  { label: 'chan', detail: '通道 chan<T>', documentation: 'Go 风格通道。`make(chan<T>)` 无缓冲，`make(chan<T>, n)` 有缓冲；`ch <- v` 发送，`<-ch` 接收，`close(ch)` 关闭。', snippet: 'chan<${1:i32}>' },
  { label: 'error', detail: '内建错误接口', documentation: '内建接口，要求 `impl: error` 并实现匹配的 `i32 code()` 与 `string message()`；`Error("message")` 是标准错误构造。' },
];

const CONSTRAINTS = [
  { label: 'Equatable', detail: '泛型约束：支持 == 和 !=', documentation: '`where T: Equatable` 要求类型支持相等比较。' },
  { label: 'Comparable', detail: '泛型约束：支持比较运算', documentation: '`where T: Comparable` 要求支持 ==、!=、<、<=、>、>=。' },
  { label: 'Hashable', detail: '泛型约束：可作 map/set 键', documentation: '`where K: Hashable` 要求可哈希且可比较。' },
  { label: 'Numeric', detail: '泛型约束：支持数值运算', documentation: '`where T: Numeric` 要求支持 + - * / %、一元 - 和比较。' },
];

// ---------------------------------------------------------------------------
// 内建函数与预定义常量
// ---------------------------------------------------------------------------

const BUILTIN_FUNCTIONS = [
  {
    name: 'print', kind: K.FUNCTION, signature: 'void print(...args)', detail: '打印到标准输出（不换行）', prelude: true,
    documentation: '将多个参数按顺序拼接后输出到 stdout，不追加换行。多个参数之间不额外插入空格。',
    returnType: 'void', params: [{ name: 'args', type: 'unknown', variadic: true }],
  },
  {
    name: 'println', kind: K.FUNCTION, signature: 'void println(...args)', detail: '打印到标准输出并换行', prelude: true,
    documentation: '将多个参数按顺序拼接后输出到 stdout，追加换行并刷新。',
    returnType: 'void', params: [{ name: 'args', type: 'unknown', variadic: true }],
  },
  {
    name: 'eprintln', kind: K.FUNCTION, signature: 'void eprintln(...args)', detail: '输出到标准错误并换行', prelude: true,
    documentation: '将参数输出到 stderr，追加换行并刷新。',
    returnType: 'void', params: [{ name: 'args', type: 'unknown', variadic: true }],
  },
  {
    name: 'reflect', kind: K.FUNCTION, signature: 'TypeInfo reflect(type_or_value)', detail: '获取类型或值的反射信息', builtin: true,
    documentation: '返回 TypeInfo，可查询名称、类别、字段、方法、枚举成员、装饰器和 tag。例如 `auto info = reflect(User);`。',
    returnType: 'TypeInfo', params: [{ name: 'type_or_value', type: 'unknown' }],
  },
  {
    name: 'nameof', kind: K.FUNCTION, signature: 'string nameof(identifier)', detail: '编译期获取标识符名称', builtin: true,
    documentation: '在编译期返回常量、变量、函数、类型或字段的名称字符串，不计算参数值。',
    returnType: 'string', params: [{ name: 'identifier', type: 'unknown' }],
  },
  {
    name: 'make', kind: K.FUNCTION, signature: 'chan<T> make(chan<T>) / chan<T> make(chan<T>, i32 n)', detail: '创建 channel', builtin: true,
    documentation: '`make(chan<T>)` 创建无缓冲 channel；`make(chan<T>, n)` 创建容量为 n 的有缓冲 channel。',
    returnType: 'chan<T>', params: [{ name: 'chantype', type: 'chan<T>' }, { name: 'n', type: 'i32' }],
  },
  {
    name: 'close', kind: K.FUNCTION, signature: 'void close(chan<T> ch)', detail: '关闭 channel', builtin: true,
    documentation: '关闭 channel。关闭后仍可接收剩余值；再发送是运行时错误。',
    returnType: 'void', params: [{ name: 'ch', type: 'chan<T>' }],
  },
  {
    name: 'feature', kind: K.FUNCTION, signature: 'bool feature(string name)', detail: '检查编译特性开关', builtin: true,
    documentation: '编译期内建函数，对应 `--feature=<name>` 启用时返回 true，否则返回 false。',
    returnType: 'bool', params: [{ name: 'name', type: 'string' }],
  },
];

const PREDEFINED_CONSTANTS = [
  { label: '__XMCPP__', detail: '始终定义为 1', documentation: '标识 xmcpp 编译器的系统级预定义常量，始终为 1，用户不可覆盖。' },
  { label: '__VERSION__', detail: '编译器版本（100 = 1.0.0）', documentation: 'xmcpp 编译器版本，100 表示 1.0.0。' },
  { label: '__DEBUG__', detail: '调试构建时定义', documentation: '在调试构建中定义。' },
  { label: '__PLATFORM__', detail: '目标平台字符串', documentation: '目标平台，如 "macos"、"linux"、"windows"；可用于 `#if` 字符串比较。' },
  { label: '__ARCH__', detail: '目标架构字符串', documentation: '目标 CPU 架构，如 "x86_64"、"aarch64"。' },
  { label: '__LINE__', detail: '当前源文件行号（i32）', documentation: '编译期替换为当前行号，类型 i32。' },
  { label: '__FUNC__', detail: '当前函数名（string）', documentation: '编译期替换为当前函数名；泛型函数带具体类型参数，如 process<i32>。' },
  { label: '__CLASS__', detail: '当前类名（string）', documentation: '成员函数中替换为当前类名；非成员函数中为空字符串。' },
  { label: '__FILE__', detail: '当前源文件名（string）', documentation: '编译期替换为当前源文件名。' },
];

const DECORATORS = [
  { name: 'deprecated', detail: '标记已废弃', documentation: '使用被标记的声明时发出告警。', args: '' },
  { name: 'inline', detail: '内联提示', documentation: '提示编译器优先内联该函数。', args: '' },
  { name: 'serializable', detail: '启用反射序列化', documentation: '启用基于反射的序列化（如 std.json）。', args: '' },
  { name: 'required', detail: '反序列化必填字段', documentation: '标记字段在反序列化时必须提供。', args: '' },
  { name: 'default', detail: '字段默认值', documentation: '为反序列化字段指定默认值，例如 `@default(8080)`。', args: 'value' },
];

const DIRECTIVES = [
  { label: '#define', detail: '定义编译开关（可覆盖）', documentation: '`#define NAME` 等价于 `#define NAME 1`；`#define NAME value` 支持整数、字符串或 true/false。后定义覆盖先定义。' },
  { label: '#const', detail: '定义不可覆盖的编译期常量', documentation: '`#const NAME value` 定义的常量唯一且不可被 #define 或其他 #const 覆盖。' },
  { label: '#import', detail: '导入 .def 定义文件', documentation: '`#import "config.def"` 引入编译开关定义文件，搜索当前目录和包含路径。' },
  { label: '#ifdef', detail: '条件编译：已定义', documentation: '`#ifdef NAME` 当 NAME 已定义时保留代码块。' },
  { label: '#ifndef', detail: '条件编译：未定义', documentation: '`#ifndef NAME` 当 NAME 未定义时保留代码块。' },
  { label: '#if', detail: '条件编译：表达式', documentation: '`#if VERSION >= 2 && defined(ENABLE_LOG)` 按编译期表达式求值。' },
  { label: '#elif', detail: '条件编译：否则如果', documentation: '配合 #if/#ifdef/#ifndef 使用。' },
  { label: '#else', detail: '条件编译：否则', documentation: '配合 #if/#ifdef/#ifndef 使用。' },
  { label: '#endif', detail: '条件编译：结束', documentation: '结束条件编译块。' },
];

// ---------------------------------------------------------------------------
// 内建类型方法
// ---------------------------------------------------------------------------

const m = (name, signature, returnType, documentation, params = [], extra = {}) => ({
  name, kind: K.METHOD, signature, returnType, documentation, params, ...extra,
});

const BUILTIN_METHODS = {
  string: [
    m('length', 'i32 length()', 'i32', '返回 UTF-16 代码单元数量，对齐 Node.js `String.length`。'),
    m('at', 'string at(i32 index)', 'string', '返回指定下标的单代码单元字符串；负下标从末尾计数，越界为运行时错误。', [{ name: 'index', type: 'i32' }]),
    m('char_at', 'string char_at(i32 index)', 'string', '返回指定下标的单代码单元字符串；越界返回空字符串。', [{ name: 'index', type: 'i32' }]),
    m('char_code_at', 'i32 char_code_at(i32 index)', 'i32', '返回指定下标的 UTF-16 代码单元；越界为运行时错误。', [{ name: 'index', type: 'i32' }]),
    m('code_point_at', 'i32 code_point_at(i32 index)', 'i32', '返回从该 UTF-16 下标开始的 Unicode 码点；越界为运行时错误。', [{ name: 'index', type: 'i32' }]),
    m('concat', 'string concat(...parts)', 'string', '拼接字符串并返回新字符串。', [{ name: 'parts', type: 'string', variadic: true }]),
    m('includes', 'bool includes(string search, i32 position = 0)', 'bool', '判断是否包含 search，可从 position 开始。', [{ name: 'search', type: 'string' }, { name: 'position', type: 'i32' }]),
    m('starts_with', 'bool starts_with(string search, i32 position = 0)', 'bool', '判断是否以 search 开头。', [{ name: 'search', type: 'string' }, { name: 'position', type: 'i32' }]),
    m('ends_with', 'bool ends_with(string search, i32 end_position = length())', 'bool', '判断是否以 search 结尾。', [{ name: 'search', type: 'string' }, { name: 'end_position', type: 'i32' }]),
    m('index_of', 'i32 index_of(string search, i32 from_index = 0)', 'i32', '返回 search 首次出现的 UTF-16 下标，未找到返回 -1。', [{ name: 'search', type: 'string' }, { name: 'from_index', type: 'i32' }]),
    m('last_index_of', 'i32 last_index_of(string search, i32 from_index = length())', 'i32', '返回 search 最后一次出现的 UTF-16 下标，未找到返回 -1。', [{ name: 'search', type: 'string' }, { name: 'from_index', type: 'i32' }]),
    m('locale_compare', 'i32 locale_compare(string other)', 'i32', '按默认 locale 比较字符串。', [{ name: 'other', type: 'string' }]),
    m('normalize', 'string normalize(string form = "NFC")', 'string', '返回 Unicode 规范化形式。', [{ name: 'form', type: 'string' }]),
    m('pad_start', 'string pad_start(i32 target_length, string pad = " ")', 'string', '在开头填充到目标长度。', [{ name: 'target_length', type: 'i32' }, { name: 'pad', type: 'string' }]),
    m('pad_end', 'string pad_end(i32 target_length, string pad = " ")', 'string', '在末尾填充到目标长度。', [{ name: 'target_length', type: 'i32' }, { name: 'pad', type: 'string' }]),
    m('repeat', 'string repeat(i32 count)', 'string', '重复字符串 count 次。', [{ name: 'count', type: 'i32' }]),
    m('replace', 'string replace(string search, string replacement)', 'string', '替换第一处匹配。', [{ name: 'search', type: 'string' }, { name: 'replacement', type: 'string' }]),
    m('replace_all', 'string replace_all(string search, string replacement)', 'string', '替换全部匹配。', [{ name: 'search', type: 'string' }, { name: 'replacement', type: 'string' }]),
    m('slice', 'string slice(i32 start = 0, i32 end = length())', 'string', '截取子串；负下标从末尾计数。', [{ name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('substring', 'string substring(i32 start, i32 end = length())', 'string', '截取子串；负下标钳制为 0，start > end 时交换参数。', [{ name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('split', 'vector<string> split(string sep, i32 limit = -1)', 'vector<string>', '按分隔符拆分；空分隔符按 UTF-16 代码单元拆分。', [{ name: 'sep', type: 'string' }, { name: 'limit', type: 'i32' }]),
    m('to_lower_case', 'string to_lower_case()', 'string', '转换为小写。'),
    m('to_upper_case', 'string to_upper_case()', 'string', '转换为大写。'),
    m('to_locale_lower_case', 'string to_locale_lower_case()', 'string', '按默认 locale 转换为小写。'),
    m('to_locale_upper_case', 'string to_locale_upper_case()', 'string', '按默认 locale 转换为大写。'),
    m('trim', 'string trim()', 'string', '去掉首尾 ECMAScript 空白。'),
    m('trim_start', 'string trim_start()', 'string', '去掉开头空白。'),
    m('trim_end', 'string trim_end()', 'string', '去掉末尾空白。'),
    m('is_well_formed', 'bool is_well_formed()', 'bool', '判断是否不含孤立代理项。'),
    m('to_well_formed', 'string to_well_formed()', 'string', '把孤立代理项替换为 U+FFFD。'),
    m('to_string', 'string to_string()', 'string', '返回字符串本身。'),
    m('value_of', 'string value_of()', 'string', '返回字符串本身。'),
  ],
  buffer: [
    m('length', 'i32 length()', 'i32', '返回字节数，对齐 Node.js `Buffer.length`。'),
    m('byte_length', 'i32 byte_length()', 'i32', '返回字节数，与 `length()` 相同。'),
    m('byte_offset', 'i32 byte_offset()', 'i32', '返回该视图在 backing store 中的起始偏移。'),
    m('at', 'byte at(i32 index)', 'byte', '返回指定下标的字节；负下标从末尾计数，越界为运行时错误。', [{ name: 'index', type: 'i32' }]),
    m('set', 'void set(buffer src, i32 offset = 0)', 'void', '从 offset 起写入另一个 buffer 的字节。', [{ name: 'src', type: 'buffer' }, { name: 'offset', type: 'i32' }]),
    m('compare', 'i32 compare(buffer target)', 'i32', '按无符号字节字典序比较，返回 -1、0 或 1。', [{ name: 'target', type: 'buffer' }]),
    m('copy', 'i32 copy(buffer target, i32 target_start = 0, i32 source_start = 0, i32 source_end = length())', 'i32', '复制字节到 target，返回写入字节数。', [{ name: 'target', type: 'buffer' }, { name: 'target_start', type: 'i32' }, { name: 'source_start', type: 'i32' }, { name: 'source_end', type: 'i32' }]),
    m('equals', 'bool equals(buffer other)', 'bool', '按字节判断是否相等。', [{ name: 'other', type: 'buffer' }]),
    m('fill', 'buffer fill(i32 value, i32 offset = 0, i32 end = length())', 'buffer', '用给定值填充区间，返回自身。', [{ name: 'value', type: 'i32' }, { name: 'offset', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('includes', 'bool includes(unknown value, i32 start = 0, i32 end = length(), string encoding = "utf8")', 'bool', '判断是否包含给定字节、字符串或 buffer。', [{ name: 'value', type: 'unknown' }, { name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }, { name: 'encoding', type: 'string' }]),
    m('index_of', 'i32 index_of(unknown value, i32 start = 0, i32 end = length(), string encoding = "utf8")', 'i32', '返回首次出现的字节下标，未找到返回 -1。', [{ name: 'value', type: 'unknown' }, { name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }, { name: 'encoding', type: 'string' }]),
    m('last_index_of', 'i32 last_index_of(unknown value, i32 start = length() - 1, i32 end = length(), string encoding = "utf8")', 'i32', '返回最后一次出现的字节下标，未找到返回 -1。', [{ name: 'value', type: 'unknown' }, { name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }, { name: 'encoding', type: 'string' }]),
    m('subarray', 'buffer subarray(i32 start = 0, i32 end = length())', 'buffer', '返回共享内存的子视图；负下标从末尾计数。', [{ name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('reverse', 'buffer reverse()', 'buffer', '原地反转字节并返回自身。'),
    m('swap16', 'buffer swap16()', 'buffer', '按 16 位交换字节序；长度不是 2 的倍数时为运行时错误。'),
    m('swap32', 'buffer swap32()', 'buffer', '按 32 位交换字节序；长度不是 4 的倍数时为运行时错误。'),
    m('swap64', 'buffer swap64()', 'buffer', '按 64 位交换字节序；长度不是 8 的倍数时为运行时错误。'),
    m('to_string', 'string to_string(string encoding = "utf8", i32 start = 0, i32 end = length())', 'string', '按编码把字节解码为字符串。', [{ name: 'encoding', type: 'string' }, { name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('to_json', 'string to_json()', 'string', '返回 `{"type":"Buffer","data":[...]}`。'),
    m('write', 'i32 write(string text, i32 offset = 0, i32 length = -1, string encoding = "utf8")', 'i32', '按编码写入字符串，返回写入字节数。', [{ name: 'text', type: 'string' }, { name: 'offset', type: 'i32' }, { name: 'length', type: 'i32' }, { name: 'encoding', type: 'string' }]),
    m('utf8_slice', 'string utf8_slice(i32 start = 0, i32 end = length())', 'string', '按 utf8 解码区间。', [{ name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('hex_slice', 'string hex_slice(i32 start = 0, i32 end = length())', 'string', '把区间编码为 hex 字符串。', [{ name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('latin1_slice', 'string latin1_slice(i32 start = 0, i32 end = length())', 'string', '按 latin1 解码区间。', [{ name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('ascii_slice', 'string ascii_slice(i32 start = 0, i32 end = length())', 'string', '按 ascii 解码区间。', [{ name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('base64_slice', 'string base64_slice(i32 start = 0, i32 end = length())', 'string', '把区间编码为 base64。', [{ name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('base64url_slice', 'string base64url_slice(i32 start = 0, i32 end = length())', 'string', '把区间编码为 base64url。', [{ name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('ucs2_slice', 'string ucs2_slice(i32 start = 0, i32 end = length())', 'string', '按 utf16le 解码区间。', [{ name: 'start', type: 'i32' }, { name: 'end', type: 'i32' }]),
    m('utf8_write', 'i32 utf8_write(string text, i32 offset = 0, i32 length = -1)', 'i32', '按 utf8 写入。', [{ name: 'text', type: 'string' }, { name: 'offset', type: 'i32' }, { name: 'length', type: 'i32' }]),
    m('hex_write', 'i32 hex_write(string text, i32 offset = 0, i32 length = -1)', 'i32', '按 hex 写入。', [{ name: 'text', type: 'string' }, { name: 'offset', type: 'i32' }, { name: 'length', type: 'i32' }]),
    m('latin1_write', 'i32 latin1_write(string text, i32 offset = 0, i32 length = -1)', 'i32', '按 latin1 写入。', [{ name: 'text', type: 'string' }, { name: 'offset', type: 'i32' }, { name: 'length', type: 'i32' }]),
    m('ascii_write', 'i32 ascii_write(string text, i32 offset = 0, i32 length = -1)', 'i32', '按 ascii 写入。', [{ name: 'text', type: 'string' }, { name: 'offset', type: 'i32' }, { name: 'length', type: 'i32' }]),
    m('base64_write', 'i32 base64_write(string text, i32 offset = 0, i32 length = -1)', 'i32', '按 base64 写入。', [{ name: 'text', type: 'string' }, { name: 'offset', type: 'i32' }, { name: 'length', type: 'i32' }]),
    m('base64url_write', 'i32 base64url_write(string text, i32 offset = 0, i32 length = -1)', 'i32', '按 base64url 写入。', [{ name: 'text', type: 'string' }, { name: 'offset', type: 'i32' }, { name: 'length', type: 'i32' }]),
    m('ucs2_write', 'i32 ucs2_write(string text, i32 offset = 0, i32 length = -1)', 'i32', '按 utf16le 写入。', [{ name: 'text', type: 'string' }, { name: 'offset', type: 'i32' }, { name: 'length', type: 'i32' }]),
    m('read_uint8', 'i32 read_uint8(i32 offset = 0)', 'i32', '读取无符号 8 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_int8', 'i32 read_int8(i32 offset = 0)', 'i32', '读取有符号 8 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_uint16_le', 'i32 read_uint16_le(i32 offset = 0)', 'i32', '按小端读取无符号 16 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_uint16_be', 'i32 read_uint16_be(i32 offset = 0)', 'i32', '按大端读取无符号 16 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_int16_le', 'i32 read_int16_le(i32 offset = 0)', 'i32', '按小端读取有符号 16 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_int16_be', 'i32 read_int16_be(i32 offset = 0)', 'i32', '按大端读取有符号 16 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_uint32_le', 'u32 read_uint32_le(i32 offset = 0)', 'u32', '按小端读取无符号 32 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_uint32_be', 'u32 read_uint32_be(i32 offset = 0)', 'u32', '按大端读取无符号 32 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_int32_le', 'i32 read_int32_le(i32 offset = 0)', 'i32', '按小端读取有符号 32 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_int32_be', 'i32 read_int32_be(i32 offset = 0)', 'i32', '按大端读取有符号 32 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_int64_le', 'i64 read_int64_le(i32 offset = 0)', 'i64', '按小端读取有符号 64 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_int64_be', 'i64 read_int64_be(i32 offset = 0)', 'i64', '按大端读取有符号 64 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_uint64_le', 'u64 read_uint64_le(i32 offset = 0)', 'u64', '按小端读取无符号 64 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_uint64_be', 'u64 read_uint64_be(i32 offset = 0)', 'u64', '按大端读取无符号 64 位整数。', [{ name: 'offset', type: 'i32' }]),
    m('read_float_le', 'f64 read_float_le(i32 offset = 0)', 'f64', '按小端读取 IEEE-754 binary32，并提升为 f64。', [{ name: 'offset', type: 'i32' }]),
    m('read_float_be', 'f64 read_float_be(i32 offset = 0)', 'f64', '按大端读取 IEEE-754 binary32，并提升为 f64。', [{ name: 'offset', type: 'i32' }]),
    m('read_double_le', 'f64 read_double_le(i32 offset = 0)', 'f64', '按小端读取 IEEE-754 binary64。', [{ name: 'offset', type: 'i32' }]),
    m('read_double_be', 'f64 read_double_be(i32 offset = 0)', 'f64', '按大端读取 IEEE-754 binary64。', [{ name: 'offset', type: 'i32' }]),
    m('write_uint8', 'i32 write_uint8(i32 value, i32 offset = 0)', 'i32', '写入无符号 8 位整数，返回下一个偏移。', [{ name: 'value', type: 'i32' }, { name: 'offset', type: 'i32' }]),
    m('write_int8', 'i32 write_int8(i32 value, i32 offset = 0)', 'i32', '写入有符号 8 位整数，返回下一个偏移。', [{ name: 'value', type: 'i32' }, { name: 'offset', type: 'i32' }]),
    m('write_uint16_le', 'i32 write_uint16_le(i32 value, i32 offset = 0)', 'i32', '按小端写入无符号 16 位整数。', [{ name: 'value', type: 'i32' }, { name: 'offset', type: 'i32' }]),
    m('write_uint16_be', 'i32 write_uint16_be(i32 value, i32 offset = 0)', 'i32', '按大端写入无符号 16 位整数。', [{ name: 'value', type: 'i32' }, { name: 'offset', type: 'i32' }]),
    m('write_int16_le', 'i32 write_int16_le(i32 value, i32 offset = 0)', 'i32', '按小端写入有符号 16 位整数。', [{ name: 'value', type: 'i32' }, { name: 'offset', type: 'i32' }]),
    m('write_int16_be', 'i32 write_int16_be(i32 value, i32 offset = 0)', 'i32', '按大端写入有符号 16 位整数。', [{ name: 'value', type: 'i32' }, { name: 'offset', type: 'i32' }]),
    m('write_uint32_le', 'i32 write_uint32_le(u32 value, i32 offset = 0)', 'i32', '按小端写入无符号 32 位整数。', [{ name: 'value', type: 'u32' }, { name: 'offset', type: 'i32' }]),
    m('write_uint32_be', 'i32 write_uint32_be(u32 value, i32 offset = 0)', 'i32', '按大端写入无符号 32 位整数。', [{ name: 'value', type: 'u32' }, { name: 'offset', type: 'i32' }]),
    m('write_int32_le', 'i32 write_int32_le(i32 value, i32 offset = 0)', 'i32', '按小端写入有符号 32 位整数。', [{ name: 'value', type: 'i32' }, { name: 'offset', type: 'i32' }]),
    m('write_int32_be', 'i32 write_int32_be(i32 value, i32 offset = 0)', 'i32', '按大端写入有符号 32 位整数。', [{ name: 'value', type: 'i32' }, { name: 'offset', type: 'i32' }]),
    m('write_int64_le', 'i32 write_int64_le(i64 value, i32 offset = 0)', 'i32', '按小端写入有符号 64 位整数。', [{ name: 'value', type: 'i64' }, { name: 'offset', type: 'i32' }]),
    m('write_int64_be', 'i32 write_int64_be(i64 value, i32 offset = 0)', 'i32', '按大端写入有符号 64 位整数。', [{ name: 'value', type: 'i64' }, { name: 'offset', type: 'i32' }]),
    m('write_uint64_le', 'i32 write_uint64_le(u64 value, i32 offset = 0)', 'i32', '按小端写入无符号 64 位整数。', [{ name: 'value', type: 'u64' }, { name: 'offset', type: 'i32' }]),
    m('write_uint64_be', 'i32 write_uint64_be(u64 value, i32 offset = 0)', 'i32', '按大端写入无符号 64 位整数。', [{ name: 'value', type: 'u64' }, { name: 'offset', type: 'i32' }]),
    m('write_float_le', 'i32 write_float_le(f64 value, i32 offset = 0)', 'i32', '按小端写入 IEEE-754 binary32。', [{ name: 'value', type: 'f64' }, { name: 'offset', type: 'i32' }]),
    m('write_float_be', 'i32 write_float_be(f64 value, i32 offset = 0)', 'i32', '按大端写入 IEEE-754 binary32。', [{ name: 'value', type: 'f64' }, { name: 'offset', type: 'i32' }]),
    m('write_double_le', 'i32 write_double_le(f64 value, i32 offset = 0)', 'i32', '按小端写入 IEEE-754 binary64。', [{ name: 'value', type: 'f64' }, { name: 'offset', type: 'i32' }]),
    m('write_double_be', 'i32 write_double_be(f64 value, i32 offset = 0)', 'i32', '按大端写入 IEEE-754 binary64。', [{ name: 'value', type: 'f64' }, { name: 'offset', type: 'i32' }]),
  ],
  vector: [
    m('push', 'void push(T v)', 'void', '在末尾追加元素。', [{ name: 'v', type: 'T' }]),
    m('pop', 'T pop()', 'T', '移除并返回末尾元素；空 vector 上调用是运行时错误。'),
    m('size', 'i32 size()', 'i32', '返回元素个数。'),
    m('resize', 'void resize(i32 n)', 'void', '调整大小到 n。', [{ name: 'n', type: 'i32' }]),
    m('clear', 'void clear()', 'void', '清空所有元素。'),
    m('contains', 'bool contains(T v)', 'bool', '判断是否包含元素 v。', [{ name: 'v', type: 'T' }]),
    m('map', 'vector<U> map(U fn(T))', 'vector<U>', '对每个元素应用函数，返回结果组成的新 vector。', [{ name: 'fn', type: '(T) -> U' }]),
    m('filter', 'vector<T> filter(bool fn(T))', 'vector<T>', '保留使函数返回 true 的元素。', [{ name: 'fn', type: '(T) -> bool' }]),
    m('for_each', 'void for_each(void fn(T))', 'void', '对每个元素依次执行函数。', [{ name: 'fn', type: '(T) -> void' }]),
    m('clone', 'vector<T> clone()', 'vector<T>', '浅拷贝容器结构。'),
  ],
  array: [
    m('clone', 'array<T, N> clone()', 'array<T, N>', '浅拷贝数组。'),
  ],
  map: [
    m('get', 'optional<V> get(K key)', 'optional<V>', '按键查询，不存在时返回空 optional；比 `m[key]` 更安全。', [{ name: 'key', type: 'K' }]),
    m('insert', 'void insert(K key, V value)', 'void', '插入或更新键值对。', [{ name: 'key', type: 'K' }, { name: 'value', type: 'V' }]),
    m('contains', 'bool contains(K key)', 'bool', '判断是否包含指定键。', [{ name: 'key', type: 'K' }]),
    m('remove', 'void remove(K key)', 'void', '删除指定键。', [{ name: 'key', type: 'K' }]),
    m('size', 'i32 size()', 'i32', '返回键值对数量。'),
    m('clear', 'void clear()', 'void', '清空 map。'),
    m('clone', 'map<K, V> clone()', 'map<K, V>', '浅拷贝 map。'),
  ],
  set: [
    m('insert', 'void insert(T v)', 'void', '插入元素。', [{ name: 'v', type: 'T' }]),
    m('contains', 'bool contains(T v)', 'bool', '判断是否包含元素。', [{ name: 'v', type: 'T' }]),
    m('remove', 'void remove(T v)', 'void', '删除元素。', [{ name: 'v', type: 'T' }]),
    m('size', 'i32 size()', 'i32', '返回元素个数。'),
    m('clear', 'void clear()', 'void', '清空集合。'),
    m('clone', 'set<T> clone()', 'set<T>', '浅拷贝集合。'),
  ],
  optional: [
    m('has_value', 'bool has_value()', 'bool', '是否有值。'),
    m('value', 'T value()', 'T', '返回内部值；为空时是运行时错误。'),
    m('value_or', 'T value_or(T default)', 'T', '有值时返回内部值，否则返回 default。', [{ name: 'default', type: 'T' }]),
  ],
  unknown: [
    m('is', 'bool is<T>()', 'bool', '检查值的动态类型是否为 T。'),
    m('as', 'optional<T> as<T>()', 'optional<T>', '尝试按类型 T 取出值，类型不匹配时返回空 optional。'),
  ],
  error: [
    m('code', 'i32 code()', 'i32', '返回错误码。'),
    m('message', 'string message()', 'string', '返回错误消息。'),
  ],
  chan: [
    m('size', 'i32 size()', 'i32', '当前缓冲中的元素个数，对应 Go 的 `len(ch)`。'),
    m('cap', 'i32 cap()', 'i32', '缓冲容量，对应 Go 的 `cap(ch)`。'),
  ],
  // 反射类型
  TypeInfo: [
    m('name', 'string name()', 'string', '类型名称。'),
    m('kind', 'string kind()', 'string', '类型类别："struct" | "class" | "interface" | "enum" | "builtin"。'),
    m('is_struct', 'bool is_struct()', 'bool', '是否为 struct。'),
    m('is_class', 'bool is_class()', 'bool', '是否为 class。'),
    m('is_interface', 'bool is_interface()', 'bool', '是否为 interface。'),
    m('is_enum', 'bool is_enum()', 'bool', '是否为 enum。'),
    m('is_builtin', 'bool is_builtin()', 'bool', '是否为基础内置类型。'),
    m('field_count', 'i32 field_count()', 'i32', '字段数量。'),
    m('fields', 'vector<FieldInfo> fields()', 'vector<FieldInfo>', '所有字段信息。'),
    m('field', 'FieldInfo field(string name)', 'FieldInfo', '按名称获取字段信息，缺失返回 nil。', [{ name: 'name', type: 'string' }]),
    m('methods', 'vector<MethodInfo> methods()', 'vector<MethodInfo>', '所有方法信息。'),
    m('method', 'MethodInfo method(string name)', 'MethodInfo', '按名称获取方法信息，缺失返回 nil。', [{ name: 'name', type: 'string' }]),
    m('members', 'vector<MemberInfo> members()', 'vector<MemberInfo>', '枚举成员信息。'),
    m('call', 'unknown call(string name, ...args)', 'unknown', '按名称调用方法。', [{ name: 'name', type: 'string' }, { name: 'args', type: 'unknown', variadic: true }]),
    m('has_decorator', 'bool has_decorator(string name)', 'bool', '是否带有指定装饰器。', [{ name: 'name', type: 'string' }]),
    m('get_decorator', 'optional<vector<unknown>> get_decorator(string name)', 'optional<vector<unknown>>', '获取装饰器参数列表。', [{ name: 'name', type: 'string' }]),
  ],
  FieldInfo: [
    m('name', 'string name()', 'string', '字段名。'),
    m('type', 'TypeInfo type()', 'TypeInfo', '字段类型信息。'),
    m('get', 'T get<T>()', 'T', '读取字段值。'),
    m('set', 'void set(T value)', 'void', '写入字段值。', [{ name: 'value', type: 'T' }]),
    m('tag', 'string tag(string key)', 'string', '读取字段 tag，缺失返回 nil。', [{ name: 'key', type: 'string' }]),
  ],
  MethodInfo: [
    m('name', 'string name()', 'string', '方法名。'),
  ],
  MemberInfo: [
    m('name', 'string name()', 'string', '枚举成员名。'),
    m('value', 'unknown value()', 'unknown', '枚举成员值。'),
  ],
  // map 迭代条目
  entry: [
    { name: 'key', kind: K.FIELD, signature: 'K key', returnType: 'K', detail: '键', documentation: 'map 迭代条目的键。' },
    { name: 'value', kind: K.FIELD, signature: 'V value', returnType: 'V', detail: '值', documentation: 'map 迭代条目的值。' },
  ],
};

// 枚举类型/枚举值共享的方法
const ENUM_METHODS = [
  m('name', 'string name()', 'string', '返回枚举成员名或枚举类型名。'),
];

// 类型上的静态方法（类型名后点号访问）
const STATIC_METHODS = {
  string: [
    m('from_char_code', 'string from_char_code(...codes)', 'string', '按 UTF-16 代码单元构造字符串，对齐 Node.js `String.fromCharCode`。', [{ name: 'codes', type: 'i32', variadic: true }], { static: true }),
    m('from_code_point', 'string from_code_point(...points)', 'string', '按 Unicode 码点构造字符串，对齐 Node.js `String.fromCodePoint`。', [{ name: 'points', type: 'i32', variadic: true }], { static: true }),
    m('raw', 'string raw(vector<string> parts, ...subs)', 'string', '按原始片段与替换值拼接，对应 Node.js `String.raw`。', [{ name: 'parts', type: 'vector<string>' }, { name: 'subs', type: 'unknown', variadic: true }], { static: true }),
  ],
  buffer: [
    m('alloc', 'buffer alloc(i32 size, i32 fill = 0)', 'buffer', '分配填零的 buffer，对齐 Node.js `Buffer.alloc`。', [{ name: 'size', type: 'i32' }, { name: 'fill', type: 'i32' }], { static: true }),
    m('alloc_unsafe', 'buffer alloc_unsafe(i32 size, i32 alignment = 0)', 'buffer', '分配未初始化的 buffer；小对象可能来自内部池。', [{ name: 'size', type: 'i32' }, { name: 'alignment', type: 'i32' }], { static: true }),
    m('alloc_unsafe_slow', 'buffer alloc_unsafe_slow(i32 size, i32 alignment = 0)', 'buffer', '分配未初始化且不入池的 buffer。', [{ name: 'size', type: 'i32' }, { name: 'alignment', type: 'i32' }], { static: true }),
    m('from', 'buffer from(string text, string encoding = "utf8")', 'buffer', '按编码从字符串或字节序列创建 buffer。', [{ name: 'text', type: 'string' }, { name: 'encoding', type: 'string' }], { static: true }),
    m('concat', 'buffer concat(vector<buffer> list, i32 total_length = -1)', 'buffer', '拼接多个 buffer。', [{ name: 'list', type: 'vector<buffer>' }, { name: 'total_length', type: 'i32' }], { static: true }),
    m('compare', 'i32 compare(buffer a, buffer b)', 'i32', '比较两个 buffer，返回 -1、0 或 1。', [{ name: 'a', type: 'buffer' }, { name: 'b', type: 'buffer' }], { static: true }),
    m('byte_length', 'i32 byte_length(string text, string encoding = "utf8")', 'i32', '返回字符串按编码后的字节数。', [{ name: 'text', type: 'string' }, { name: 'encoding', type: 'string' }], { static: true }),
    m('string_length', 'i32 string_length(buffer buf, string encoding = "utf8")', 'i32', '返回按编码解码后的 UTF-16 代码单元数。', [{ name: 'buf', type: 'buffer' }, { name: 'encoding', type: 'string' }], { static: true }),
    m('copy_bytes_from', 'buffer copy_bytes_from(buffer view, i32 offset = 0, i32 length = -1)', 'buffer', '从视图复制字节，对齐 Node.js `Buffer.copyBytesFrom`。', [{ name: 'view', type: 'buffer' }, { name: 'offset', type: 'i32' }, { name: 'length', type: 'i32' }], { static: true }),
    m('is_buffer', 'bool is_buffer(unknown value)', 'bool', '判断值是否为 buffer。', [{ name: 'value', type: 'unknown' }], { static: true }),
    m('is_encoding', 'bool is_encoding(string encoding)', 'bool', '判断是否为支持的编码名。', [{ name: 'encoding', type: 'string' }], { static: true }),
    m('is_ascii', 'bool is_ascii(buffer buf)', 'bool', '判断是否全为 ASCII 字节。', [{ name: 'buf', type: 'buffer' }], { static: true }),
    m('is_utf8', 'bool is_utf8(buffer buf)', 'bool', '判断是否为合法 UTF-8。', [{ name: 'buf', type: 'buffer' }], { static: true }),
    m('is_latin1', 'bool is_latin1(string text)', 'bool', '判断字符串是否可无损按 latin1 编码。', [{ name: 'text', type: 'string' }], { static: true }),
    m('atob', 'string atob(string data)', 'string', '解码 base64 字符串，对齐 Node.js `buffer.atob`。', [{ name: 'data', type: 'string' }], { static: true }),
    m('btoa', 'string btoa(string data)', 'string', '编码为 base64 字符串，对齐 Node.js `buffer.btoa`。', [{ name: 'data', type: 'string' }], { static: true }),
    m('transcode', 'buffer transcode(buffer source, string from_enc, string to_enc)', 'buffer', '在支持的字符编码之间转码。', [{ name: 'source', type: 'buffer' }, { name: 'from_enc', type: 'string' }, { name: 'to_enc', type: 'string' }], { static: true }),
  ],
};

// ---------------------------------------------------------------------------
// 标准库（当前 langlib 已实现的模块）
// ---------------------------------------------------------------------------

const fn = (name, signature, returnType, documentation, params = [], extra = {}) => ({
  name, kind: K.FUNCTION, signature, returnType, documentation, params, ...extra,
});

const STD_MODULES = {
  'std.io': {
    name: 'std.io',
    detail: '标准输入输出（print / println / read_line 等）',
    documentation: '对照 Go fmt 与控制台读取；`print` / `println` / `eprintln` 也作为预置名字无需导入即可使用。',
    exports: [
      fn('print', 'void print(...args)', 'void', '多个参数按顺序拼接输出到 stdout，不追加换行。', [{ name: 'args', type: 'unknown', variadic: true }]),
      fn('println', 'void println(...args)', 'void', '多个参数按顺序拼接输出到 stdout，追加换行并刷新。', [{ name: 'args', type: 'unknown', variadic: true }]),
      fn('eprint', 'void eprint(...args)', 'void', '输出到 stderr，不追加换行。', [{ name: 'args', type: 'unknown', variadic: true }]),
      fn('eprintln', 'void eprintln(...args)', 'void', '输出到 stderr，追加换行并刷新。', [{ name: 'args', type: 'unknown', variadic: true }]),
      fn('sprint', 'string sprint(...args)', 'string', '拼接参数为字符串返回。', [{ name: 'args', type: 'unknown', variadic: true }]),
      fn('sprintln', 'string sprintln(...args)', 'string', '拼接参数为字符串并追加换行返回。', [{ name: 'args', type: 'unknown', variadic: true }]),
      fn('read_line', 'string read_line()', 'string', '从标准输入读取一行并去掉行尾换行。'),
      fn('try_read_line', 'optional<string> try_read_line()', 'optional<string>', '读取一行；EOF 且无数据时返回空 optional。'),
      fn('prompt', 'string prompt(string message)', 'string', '输出提示后读取一行。', [{ name: 'message', type: 'string' }]),
    ],
  },
  'std.console': {
    name: 'std.console',
    detail: '控制台与标准流（Console / ConsoleFile）',
    documentation: '提供 `console()`、`std_in()` / `std_out()` / `std_err()`、TTY 检测与清屏。',
    exports: [
      fn('console', 'Console console()', 'Console', '创建 Console 对象，用于标准流读写。'),
      fn('std_in', 'ConsoleFile std_in()', 'ConsoleFile', '标准输入流（fd 0）。'),
      fn('std_out', 'ConsoleFile std_out()', 'ConsoleFile', '标准输出流（fd 1）。'),
      fn('std_err', 'ConsoleFile std_err()', 'ConsoleFile', '标准错误流（fd 2）。'),
      {
        name: 'Console', kind: K.CLASS, signature: 'class Console', detail: '控制台读写对象',
        documentation: '封装标准流打印、读行、TTY 检测与清屏。通常通过 `console()` 获取。',
        constructors: [{ name: 'Console', kind: K.CONSTRUCTOR, signature: 'Console()', documentation: '创建控制台对象。', params: [] }],
        members: [
          m('print', 'void print(...args)', 'void', '输出到 stdout，不换行。', [{ name: 'args', type: 'unknown', variadic: true }]),
          m('println', 'void println(...args)', 'void', '输出到 stdout 并换行刷新。', [{ name: 'args', type: 'unknown', variadic: true }]),
          m('eprint', 'void eprint(...args)', 'void', '输出到 stderr，不换行。', [{ name: 'args', type: 'unknown', variadic: true }]),
          m('eprintln', 'void eprintln(...args)', 'void', '输出到 stderr 并换行刷新。', [{ name: 'args', type: 'unknown', variadic: true }]),
          m('read_line', 'string read_line()', 'string', '从标准输入读取一行。'),
          m('try_read_line', 'optional<string> try_read_line()', 'optional<string>', '读取一行，EOF 返回空 optional。'),
          m('prompt', 'string prompt(string message)', 'string', '输出提示并读取一行。', [{ name: 'message', type: 'string' }]),
          m('stdin_is_tty', 'bool stdin_is_tty()', 'bool', '标准输入是否为终端。'),
          m('stdout_is_tty', 'bool stdout_is_tty()', 'bool', '标准输出是否为终端。'),
          m('stderr_is_tty', 'bool stderr_is_tty()', 'bool', '标准错误是否为终端。'),
          m('clear', 'void clear()', 'void', '终端时清屏。'),
        ],
      },
      {
        name: 'ConsoleFile', kind: K.CLASS, signature: 'class ConsoleFile', detail: '标准流文件对象',
        documentation: '包装底层 fd 与控制台缓冲读取，标准流关闭为空操作。',
        constructors: [{ name: 'ConsoleFile', kind: K.CONSTRUCTOR, signature: 'ConsoleFile(i32 fd, string name)', documentation: '按文件描述符创建 ConsoleFile。', params: [{ name: 'fd', type: 'i32' }, { name: 'name', type: 'string' }] }],
        members: [
          m('filename', 'string filename()', 'string', '流名称。'),
          m('fileno', 'i32 fileno()', 'i32', '文件描述符。'),
          m('write', 'i32 write(string data)', 'i32', '写入字符串，返回写入字节数。', [{ name: 'data', type: 'string' }]),
          m('write_line', 'void write_line(string data)', 'void', '写入一行并刷新。', [{ name: 'data', type: 'string' }]),
          m('read_line', 'string read_line()', 'string', '读取一行。'),
          m('try_read_line', 'optional<string> try_read_line()', 'optional<string>', '读取一行，EOF 返回空 optional。'),
          m('is_tty', 'bool is_tty()', 'bool', '是否连接到终端。'),
          m('flush', 'void flush()', 'void', '刷新输出。'),
          m('close', 'void close()', 'void', '关闭流；标准流上为空操作。'),
        ],
      },
    ],
  },
  'std.env': {
    name: 'std.env',
    detail: '进程环境（args / exit）',
    documentation: '对照 Go 的 os.Args / os.Exit。',
    exports: [
      fn('args', 'vector<string> args()', 'vector<string>', '返回命令行参数列表。'),
      fn('exit', 'void exit(i32 code)', 'void', '以指定退出码结束进程。', [{ name: 'code', type: 'i32' }]),
    ],
  },
  'std.error': {
    name: 'std.error',
    detail: '标准错误类型（Error / IoError）',
    documentation: '实现内建 error 接口的标准错误类。',
    exports: [
      {
        name: 'Error', kind: K.CLASS, signature: 'class Error impl: error', detail: '标准错误类型',
        documentation: '标准错误类型，实现 error 接口。构造：`Error("message")`。',
        constructors: [{ name: 'Error', kind: K.CONSTRUCTOR, signature: 'Error(string message)', documentation: '创建带消息的错误。', params: [{ name: 'message', type: 'string' }] }],
        members: [
          m('code', 'i32 code()', 'i32', '错误码，默认 0。'),
          m('message', 'string message()', 'string', '错误消息。'),
          m('to_string', 'string to_string()', 'string', '转换为字符串（错误消息）。'),
        ],
      },
      {
        name: 'IoError', kind: K.CLASS, signature: 'class IoError impl: error', detail: 'I/O 错误类型',
        documentation: '输入输出错误，带错误码与消息。构造：`IoError(code, "message")`。',
        constructors: [{ name: 'IoError', kind: K.CONSTRUCTOR, signature: 'IoError(i32 code, string message)', documentation: '按错误码与消息创建 I/O 错误。', params: [{ name: 'code', type: 'i32' }, { name: 'message', type: 'string' }] }],
        members: [
          m('code', 'i32 code()', 'i32', '错误码。'),
          m('message', 'string message()', 'string', '错误消息。'),
          m('to_string', 'string to_string()', 'string', '转换为字符串（错误消息）。'),
        ],
      },
    ],
  },
};

// 所有对象汇总查找表
const KEYWORD_MAP = new Map(KEYWORDS.map((k) => [k.label, { ...k, kind: K.KEYWORD }]));
const TYPE_MAP = new Map(TYPE_ITEMS.map((t) => [t.label, { ...t, kind: K.TYPE }]));
const CONSTRAINT_MAP = new Map(CONSTRAINTS.map((c) => [c.label, { ...c, kind: K.CONSTRAINT }]));
const BUILTIN_FUNCTION_MAP = new Map(BUILTIN_FUNCTIONS.map((f) => [f.name, f]));
const PREDEFINED_MAP = new Map(PREDEFINED_CONSTANTS.map((c) => [c.label, { ...c, kind: K.CONSTANT }]));
const DECORATOR_MAP = new Map(DECORATORS.map((d) => [d.name, { ...d, label: d.name, kind: K.DECORATOR }]));
const DIRECTIVE_MAP = new Map(DIRECTIVES.map((d) => [d.label, { ...d, kind: K.DIRECTIVE }]));

function getStdModule(spec) {
  return STD_MODULES[spec] || null;
}

function listStdModules() {
  return Object.values(STD_MODULES);
}

// 返回类型为 T 的变量可调用的方法；anchor 是完整类型字符串，如 vector<i32>
function getBuiltinMethods(typeName) {
  return BUILTIN_METHODS[typeName] || [];
}

module.exports = {
  K,
  KEYWORDS,
  TYPE_ITEMS,
  CONSTRAINTS,
  BUILTIN_FUNCTIONS,
  PREDEFINED_CONSTANTS,
  DECORATORS,
  DIRECTIVES,
  BUILTIN_METHODS,
  ENUM_METHODS,
  STATIC_METHODS,
  STD_MODULES,
  KEYWORD_MAP,
  TYPE_MAP,
  CONSTRAINT_MAP,
  BUILTIN_FUNCTION_MAP,
  PREDEFINED_MAP,
  DECORATOR_MAP,
  DIRECTIVE_MAP,
  getStdModule,
  listStdModules,
  getBuiltinMethods,
};
