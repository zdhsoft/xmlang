# 工程目录结构

## 推荐项目布局

```
xmlang/
├── README.md
├── go.mod                      # Go 模块定义
├── Makefile                    # 构建脚本（可选）
│
├── compiler/                   # Go 实现的编译器
│   ├── cmd/
│   │   └── xmcpp/
│   │       └── main.go         # 命令行入口
│   ├── preprocess/             # 编译开关处理（#define/#const/#import/#if*）
│   ├── lexer/
│   │   ├── lexer.go
│   │   └── token.go
│   ├── parser/
│   │   ├── parser.go
│   │   └── parser_test.go
│   ├── ast/
│   │   └── ast.go
│   ├── desugar/                # 语法糖降级
│   ├── checker/
│   │   └── checker.go
│   ├── monomorph/              # 泛型实例化/单态化
│   ├── codegen/
│   │   └── llvm.go
│   ├── runtime/                # 平台对接薄层：darwin 已实现，linux/windows 预留
│   │   ├── runtime.h
│   │   ├── syscall_darwin.c
│   │   ├── syscall_linux.c
│   │   └── syscall_windows.c
│   └── driver/
│       └── driver.go
│
├── docs/                       # 文档
│   ├── language-spec.md
│   ├── requirements.md
│   ├── syntactic-sugar.md
│   ├── language-overview.md
│   ├── architecture.md
│   ├── implementation-plan.md
│   └── project-structure.md
│
├── examples/                   # 示例程序
│   ├── hello.xmcpp
│   ├── fibonacci.xmcpp
│   ├── string.xmcpp
│   ├── buffer.xmcpp
│   ├── sugar_demo.xmcpp
│   └── import_demo/
│       ├── main.xmcpp
│       └── math.xmcpp
│
├── src/                        # 未来用 xmcpp 写的代码（自举阶段）
├── langlib/                    # 默认库源码（std.*），对应 Go 的 src/，全部用 xmcpp 实现
│   ├── std/                    # 对外标准库模块
│   └── internal/               # 含 syscall_darwin / linux / windows 平台分流
├── lib/                        # 第三方包
└── dist/                       # 编译输出
```

## 用户项目布局（xmcpp 程序）

```
myapp/
├── src/
│   ├── main.xmcpp
│   ├── server.xmcpp
│   └── utils.xmcpp
├── lib/                        # 依赖
├── dist/                       # 输出
├── config.def                  # 编译开关
└── xmcpp.toml                  # 工程配置
```

## xmcpp.toml 示例

```toml
[project]
name = "myapp"
version = "0.1.0"
# 默认单入口（可选）；多入口时使用 [[targets]]
entry = "src/main.xmcpp"

[[targets]]
entry = "src/main.xmcpp"
output = "dist/myapp"

[[targets]]
entry = "src/server.xmcpp"
output = "dist/server"
```

> 规则：`[[targets]]` 优先于 `[project].entry`；命令行指定入口时覆盖配置。未指定入口且存在多个 `main` 时报错。

## 编译命令规划

```bash
# 开发编译器
cd compiler && go build -o ../dist/xmcpp ./cmd/xmcpp

# 运行示例
./dist/xmcpp examples/hello.xmcpp

# 编译示例（默认输出到 dist/）
./dist/xmcpp build examples/hello.xmcpp

# 指定输出与编译开关
./dist/xmcpp build examples/hello.xmcpp -o dist/hello -D DEBUG --feature=logging
```

> `xmcpp build` 为每个入口生成一个单一独立可执行文件（类似 Go 的 `go build`）：运行时、用到的标准库与反射元数据静态内嵌，除操作系统基础系统库外不依赖任何额外运行时或动态库，可直接拷贝到同平台机器运行。
