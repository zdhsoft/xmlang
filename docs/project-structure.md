# 工程目录结构

## 推荐项目布局

```
xmcpp/
├── README.md
├── go.mod                      # Go 模块定义
├── Makefile                    # 构建脚本（可选）
│
├── compiler/                   # Go 实现的编译器
│   ├── cmd/
│   │   └── xmcpp/
│   │       └── main.go         # 命令行入口
│   ├── lexer/
│   │   ├── lexer.go
│   │   └── token.go
│   ├── parser/
│   │   ├── parser.go
│   │   └── parser_test.go
│   ├── ast/
│   │   └── ast.go
│   ├── checker/
│   │   └── checker.go
│   ├── codegen/
│   │   └── llvm.go
│   ├── runtime/                # 运行时支持（C 或 IR）
│   │   └── runtime.c
│   └── driver/
│       └── driver.go
│
├── docs/                       # 文档
│   ├── requirements.md
│   ├── language-overview.md
│   ├── architecture.md
│   ├── project-structure.md
│   └── implementation-plan.md
│
├── examples/                   # 示例程序
│   ├── hello.xmcpp
│   ├── fibonacci.xmcpp
│   └── import_demo/
│       ├── main.xmcpp
│       └── math.xmcpp
│
├── src/                        # 未来用 xmcpp 写的代码（自举阶段）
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

[[targets]]
entry = "src/main.xmcpp"
output = "dist/myapp"

[[targets]]
entry = "src/server.xmcpp"
output = "dist/server"
```

## 编译命令规划

```bash
# 开发编译器
cd compiler && go build -o ../dist/xmcpp ./cmd/xmcpp

# 运行示例
./dist/xmcpp examples/hello.xmcpp

# 编译示例
./dist/xmcpp build examples/hello.xmcpp
```
