# 入门

> 本指南参照 Go 项目文档风格：任务导向、示例先行、简洁实用。
> 中英文版本按文件名一一对应，总览见[索引](../README.md)。
> 所有示例代码均有已验证来源；深度参考见实现手册
> （[docs/manual/](../../manual/README.md)，参照官方 Lua 5.4 文档结构整理）。

## golua54 是什么

golua54 是**纯 Go** 实现的 Lua 5.4（基准版本 Lua 5.4.9）：无 CGO、无内嵌 C，
运行时不依赖任何现存 Lua 解释器。两种用法：

- **独立使用**：`lua` 解释器与 `luac` 编译器 CLI，命令行与选项和官方一致。
- **嵌入使用**：作为 Go 库——`github.com/huism/golua54/lua` 包提供宿主嵌入 API。

## 构建

需要 Go ≥ 1.25（见 `go.mod`）：

```bash
git clone <repo> && cd lua-go
CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac   # 二进制输出到 ./
```

## 运行 Lua

```bash
./lua script.lua            # 执行脚本文件
./lua -e 'print(1+1)'       # 执行代码字符串
./lua                       # TTY 下进入 REPL（等价 ./lua -i）
./lua -                     # 执行 stdin
```

选项集与官方 `lua.c` 一致：`-e stat`、`-i`、`-l mod`、`-l name=mod`、
`-v`、`-E`、`-W`、`--`、`-`。golua54 特有扩展：`--sandbox`（安装
curated 严格姿态——能力裁剪，见 [SECURITY.md](../../../SECURITY.md)）。

## 编译与反汇编

```bash
./luac script.lua            # 编译为字节码（默认输出 luac.out）
./luac -l -l script.lua      # 完整反汇编列表（函数头 + 逐指令）
./luac -s script.lua         # 剥离调试信息
./luac -p script.lua         # 只做语法检查，不产出
```

字节码与官方 5.4 luac 互操作（逐字节核验，CLI-003 记录，
见[兼容矩阵](../../compatibility/README.md)）。

## 第一个嵌入程序

下面片段补全自 README Quick start（核心代码已在当前树实测可运行）：

```go
package main

import (
	"fmt"
	"log"

	"github.com/huism/golua54/lua"
)

func main() {
	L := lua.NewState()
	defer L.Close()
	if err := L.OpenLibs(); err != nil {
		log.Fatal(err)
	}
	if err := L.DoString(`function add(a,b) return a+b end`); err != nil {
		log.Fatal(err)
	}
	result, err := L.Call("add", lua.Int(10), lua.Int(20))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result[0].Int()) // 30
}
```

## 下一步

- [嵌入解释器](embedding.md)——State 生命周期、标准库、执行入口、并发模型。
- [Go ↔ Lua 交互](interop.md)——Value 转换、原生函数、userdata。
- [协程](coroutines.md)——Lua 侧八函数与 Go 侧句柄。
- [资源限制与安全](safety.md)——Limits 十字段、Capabilities 五字段、取消。
- [工具与调试](tools-debugging.md)——luac、字节码加载、运行时钩子。
- 可运行示例（九族，CI go run 自验证）：`go run ./examples/embedding` 等，
  索引见 [examples/](../../../examples/README.md)。