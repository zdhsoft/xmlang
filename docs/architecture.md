# xmcpp 编译器架构

第一版使用 **Go** 实现。

## 整体流程

```
源文件 (.xmcpp)
    ↓
Lexer（词法分析）
    ↓
Parser（语法分析）→ AST
    ↓
Type Checker（类型检查 + 名称解析）
    ↓
Code Generator（生成 LLVM IR）
    ↓
LLVM 工具链（llc / clang）→ 可执行文件
```

直接执行模式：
```
源文件 → Lexer → Parser → Checker → Codegen → 内存中 JIT 或临时文件执行
```

## 主要模块

### 1. Lexer
- 负责把源码切成 Token
- 处理关键字、标识符、字面量、运算符
- 支持模板字符串 `` `...${}...` ``
- 处理 `#define` / `#import` / `#const`（预处理阶段）

### 2. Parser
- 递归下降或 Pratt Parser
- 生成 AST
- 支持：
  - 函数、类、结构体、接口、枚举
  - import / export
  - 泛型
  - lambda
  - try/catch
  - async/await

### 3. AST
建议节点类型：
- `File` / `Module`
- `FuncDecl` / `ClassDecl` / `StructDecl` / `InterfaceDecl` / `EnumDecl`
- `VarDecl` / `ConstDecl`
- `CallExpr` / `BinaryExpr` / `UnaryExpr`
- `IfStmt` / `ForStmt` / `BlockStmt`
- `ImportDecl` / `ExportDecl`
- `TryStmt` / `CatchClause`
- `AwaitExpr` / `Promise`

### 4. Type Checker
- 名称解析
- 类型推导（`auto`）
- 泛型实例化收集
- 重载决议
- 访问控制检查
- 引用计数相关语义检查（可选早期简化）

### 5. Code Generator
- 遍历 AST 生成 LLVM IR
- 处理：
  - 基本类型映射
  - 引用类型（fat pointer + refcount）
  - 函数调用
  - 控制流
  - 内建函数（`println` 等）

### 6. Runtime（运行时）
需要用 C 或 LLVM IR 实现的基础运行时：
- 引用计数操作（retain / release）
- `string` 实现
- `vector` / `map` 基础实现
- `println`
- 纤程调度器（后期）
- Promise 实现（后期）

### 7. Driver（命令行）
```
xmcpp <file>              # 直接执行
xmcpp run <file>
xmcpp build <file>...     # 编译
xmcpp repl                # 交互模式
```

## 第一版范围（MVP）

优先实现：
1. Lexer + Parser（基本语法）
2. 简单类型检查
3. 生成能调用 `println` 的 LLVM IR
4. `void main()` 入口
5. 直接执行一个 hello world

暂不实现：
- 完整泛型
- 并发运行时
- 反射
- REPL 完整功能（可先做简单版）

## 技术选型

| 组件 | 选择 | 理由 |
|------|------|------|
| 实现语言 | Go | 开发快，适合第一版 |
| LLVM 绑定 | `tinygo.org/x/go-llvm` 或调用 `llc` | 简单可靠 |
| 测试 | Go testing | 标准 |

## 后续自举路径

1. Go 编译器能编译足够多的 xmcpp 代码
2. 用 xmcpp 重写 Lexer / Parser / Checker
3. 逐步替换 Go 实现
4. 最终实现自举
