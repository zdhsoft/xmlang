# 快速开始

当前仓库已经包含可用的 Go 编译器、默认库 `langlib/` 和示例程序。完整说明见根目录 [`README.md`](README.md)。

## 1. 环境

- Go 1.22 及以上
- Clang / LLVM（macOS 推荐 Homebrew LLVM）

## 2. 生成编译器

在仓库根目录执行：

```bash
go build ./compiler/...
go build -o dist/xmcpp ./compiler/cmd/xmcpp
./dist/xmcpp --version
```

## 3. 运行示例

```bash
./dist/xmcpp examples/hello.xmcpp
./dist/xmcpp run examples/hello.xmcpp
./dist/xmcpp build examples/hello.xmcpp
./dist/xmcpp check examples/hello.xmcpp
```

## 4. 文档

- [`docs/language-spec.md`](docs/language-spec.md) — 语言规范
- [`docs/requirements.md`](docs/requirements.md) — 需求
- [`docs/syntactic-sugar.md`](docs/syntactic-sugar.md) — 语法糖
- [`docs/architecture.md`](docs/architecture.md) — 编译器架构
- [`docs/implementation-plan.md`](docs/implementation-plan.md) — 实现计划
- [`langlib/README.md`](langlib/README.md) — 默认库
