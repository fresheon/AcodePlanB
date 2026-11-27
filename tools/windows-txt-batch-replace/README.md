# TXT 批量替换工具

双击运行 `TxtBatchReplace.exe`。这是适用于 Windows 10 及以上的 32 位独立程序，在 64 位 Windows 上也可以运行，无需安装额外运行环境。

1. 点击「打开原文 TXT…」，选择待处理的文本。
2. 点击「导入规则 TXT…」，选择规则文件。每行使用 `原字=新字`，例如 `⺅=人`。可以使用空行和以 `#` 开头的注释。原文与规则可来自不同目录，即使两者的文件名相同。
3. 点击「全部替换」，在保存对话框中确认结果文件。原文为 `a.txt` 时，建议的结果文件名为 `a_替换后.txt`。保存后会显示实际替换的字数。

每个原字符按其 Unicode 字符应用一次规则。程序支持 UTF-8（含或不含 BOM）及带 BOM 的 UTF-16（LE 或 BE），并保留原文编码和换行。对于 GBK 等其他编码，可以先在记事本中另存为 UTF-8。

## 构建

在此目录使用 Go 1.26 或更新版本。在 Windows PowerShell 中运行：

```powershell
$env:GOOS = "windows"
$env:GOARCH = "386"
$env:CGO_ENABLED = "0"
go build -trimpath -buildvcs=false -ldflags="-s -w -H=windowsgui" -o TxtBatchReplace.exe .
```
