# langlib：xmcpp 默认库源码

`langlib` 是 xmcpp 的默认库（标准库）源码树，地位对应 Go 的 `src/`。库本身只用 xmcpp 编写；实现时对照 Go 标准库源码，再转成 xmcpp。

- 用户代码通过 `import std.<name>` 引用
- 编译器把本目录解析为 `std.*` 的搜索根
- `import` / `export` 参考 Node.js；每个 `.xmcpp` 文件就是一个模块，不写 `module` 声明
- 构建时用到的模块与运行时一起静态链接进单一独立可执行文件
- xmcpp 没有 `int` / `uint` 类型；整数使用 `i8`/`i16`/`i32`/`i64`/`i128` 与对应无符号类型，布尔类型为 `bool`
- `string`、`buffer` 是语言内建基础类型，不是 `langlib` 中的库类型。`string` 对齐 Node.js / V8，`buffer` 对齐 Node.js `Buffer`

## 与系统对接（对照 Go）

Go 标准库不是直接“写控制台”，而是分层进入操作系统：

```
fmt.Println
  -> os.Stdout.Write
    -> syscall.Write
      -> 平台实现
```

各平台的最后一跳不同：

| 平台 | Go 的对接方式 | xmcpp 当前状态 |
|------|----------------|----------------|
| macOS | `syscall.write` -> `libSystem.B.dylib` 的 `write`/`read`/`isatty`/`exit` | 已实现 |
| Linux | `syscall.write` -> 原始内核 syscall | 预留同一接口 |
| Windows | `syscall.Write` -> `WriteFile`/`ReadFile`，标准流是 Handle | 预留同一接口 |

macOS 不把原始 SVC 号当作稳定 ABI，Go 也是走 `libSystem.B.dylib`。xmcpp 第一版按同样方式对接。

平台选择对照 Go 的 `*_darwin.go` / `*_linux.go` / `*_windows.go`，用 `__PLATFORM__` 条件编译：

- `internal/syscall.xmcpp`：平台无关入口
- `internal/syscall_unix.xmcpp`：macOS / Linux 共用 fd 0/1/2
- `internal/syscall_darwin.xmcpp`：macOS
- `internal/syscall_linux.xmcpp`：Linux 预留
- `internal/syscall_windows.xmcpp`：Windows 预留
- `compiler/runtime/syscall_*.c`：真正进入系统的薄层

## 目录

```
langlib/
├── std/                 # 对外模块：std.io、std.console、std.env、std.error、std.fs、std.math、std.string、std.collections、std.json
├── internal/            # 库内部模块：syscall、bufio、strconv、format、sys
└── README.md
```

## 已实现模块

| 模块 | 对照 Go | 内容 |
|------|---------|------|
| `std.io` | `fmt.Print` / `Println` / `Sprint` | `print`、`println`、`eprint`、`eprintln`、`sprint`、`sprintln`、读行 |
| `std.console` | `os.Stdin/Stdout/Stderr` | `Console`、`ConsoleFile`、标准流、终端检测、清屏 |
| `std.env` | `os.Args` / `os.Exit` | `args()`、`exit(code)` |
| `std.error` | 标准错误类型 | `Error impl: error`、`IoError impl: error`、`FileError impl: error` |
| `std.fs` | 文件操作 | `File`、`open`、`readFile`、`writeFile`、`exists`；失败抛出 `FileError`；`~File()` 自动关闭 |
| `std.math` | 常用数学函数 | `abs`、`min`、`max`、`sqrt`、`pow`、`sin`、`cos`、`tan`、`floor`、`ceil`、`round`、`PI` |
| `std.string` | 字符串辅助 | `is_blank`、`join`；Node.js `String` 方法属于内建 `string` |
| `std.collections` | 集合算法 | `sort`、`reverse`、`find`、`contains` |
| `std.json` | JSON | `to_json`、`from_json<T>`，按字段 tag `json` 序列化；`json:"-"` 忽略字段；`omitempty` 省略空值；支持 `vector`/`array` |
| `internal.syscall` | `syscall` | 按平台转发到 macOS / Linux / Windows |
| `internal.strconv` | `strconv.Itoa` / `FormatInt` | 整数转十进制字符串 |
| `internal.bufio` | `bufio.Reader.ReadString` | 缓冲读行 |
| `internal.sys` | `os.File.Write` 循环写完 | 短写重试、去掉行尾换行 |

`print` / `println` / `eprintln` 同时作为预置名字提供，现有示例无需先 `import std.io` 即可使用。

## 控制台规则

- Unix（macOS / Linux）标准流对应 fd 0/1/2
- Windows 预留 Handle 语义，标准流名称是 `CONIN$` / `CONOUT$` / `CONERR$`
- `print`：多个参数按顺序拼接输出，不额外插入空格
- `println`：多个参数按顺序拼接后追加换行，并刷新 stdout
- `eprintln`：写到标准错误
- `read_line`：读取一行并去掉行尾 `\n` / `\r\n`；EOF 且没有读到任何字节时返回空字符串
- `try_read_line`：EOF 时返回空的 `optional<string>`
- 标准流的 `close()` 为空操作，避免关闭进程仍需使用的 fd
- 写失败抛出 `IoError`

## 验证当前 macOS 对接层

```bash
clang -o /tmp/xm_darwin_syscall compiler/runtime/syscall_darwin.c compiler/runtime/syscall_darwin_test.c
/tmp/xm_darwin_syscall
```
