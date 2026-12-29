# langlib：xmcpp 默认库源码

`langlib` 是 xmcpp 的默认库（标准库）源码树，地位对应 Go 的 `src/`：

- 用户代码通过 `import std.<name>` 引用
- 编译器把本目录解析为 `std.*` 的搜索根
- `import` / `export` 参考 Node.js；每个 `.xmcpp` 文件就是一个模块，不写 `module` 声明
- 构建时用到的模块与运行时一起静态链接进单一独立可执行文件

当前第一版编译器尚未完成，因此：

1. `std/`、`internal/` 保存规范中的 xmcpp 默认库源码，供后续编译器直接编译
2. `native/` 用 Go 实现同一套控制台语义，作为当前可运行、可测试的运行时参考实现（对照 Go 的 `fmt` + `os.Stdout/Stdin/Stderr`）

## 目录

```
langlib/
├── std/                 # 对外模块：std.io、std.console、std.env、std.error
├── internal/            # 库内部模块：格式化与系统调用
├── native/              # 当前可运行的 Go 原生实现与测试
└── README.md
```

## 已实现模块

| 模块 | 对应 Go | 内容 |
|------|---------|------|
| `std.io` | `fmt` 的 Print/Println + 基本输入 | `print`、`println`、`eprint`、`eprintln`、`read_line`、`try_read_line` |
| `std.console` | `os.File` 标准流 + 控制台封装 | `Console`、`ConsoleFile`、`std_in`/`std_out`/`std_err`、终端检测、清屏 |
| `std.env` | `os.Args` / `os.Exit` | `args()`、`exit(code)` |
| `std.error` | 标准错误类型 | `Error`、`IoError` |

`print` / `println` / `eprintln` 同时作为预置名字提供，现有示例无需先 `import std.io` 即可使用。

## 控制台规则

参考 Go `fmt` 与 `os`：

- 标准流对应 fd 0/1/2：stdin、stdout、stderr
- `print`：多个参数按顺序拼接输出，不额外插入空格
- `println`：多个参数按顺序拼接后追加换行，并刷新 stdout
- `eprintln`：写到标准错误
- `read_line`：读取一行并去掉行尾 `\n` / `\r\n`；EOF 且没有读到任何字节时返回空字符串
- `try_read_line`：EOF 时返回空的 `optional<string>`
- 标准流的 `close()` 为空操作，避免关闭进程仍需使用的 fd
- 写失败抛出 `IoError`

## 运行当前原生实现

```bash
go test ./langlib/native
```
