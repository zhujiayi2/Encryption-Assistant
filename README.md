# 文件加密助手 0.2.1

离线桌面客户端和命令行工具，可处理任意二进制文件。ZIP、7z、RAR 等压缩包按原样加密，无需解包。

新文件采用 Go 标准库的 AES-256-GCM 和系统随机生成的 256 位密钥。客户端使用 EAF v2 文件格式。

## 桌面客户端

1. Windows 运行 `Encryption Assistant.exe`。Linux 运行 `encryption-assistant`，需要桌面会话和系统 GTK 3 运行库。macOS 双击 `Encryption Assistant.app`，选择与芯片匹配的包。
2. 选择或生成密钥，点击加密或解密，选择输入文件和结果位置。成功后会在窗口中显示结果。
3. 保管好密钥文件。遗失密钥将无法通过本工具恢复文件。

客户端在自身进程中处理文件，使用系统原生窗口和文件选择器。运行时无需浏览器、服务器或互联网。Windows 和 macOS 包未使用发布者证书签名，macOS 包未公证。系统可能提示确认来源，组织管理策略也可能限制运行。

## 命令行

```sh
encryption-assistant keygen -out example.key
encryption-assistant encrypt -key example.key -in report.zip -out report.zip.eaf
encryption-assistant decrypt -key example.key -in report.zip.eaf -out report-restored.zip
```

根据平台使用 `./encryption-assistant` 或 `.\encryption-assistant.exe`。命令行需要目标目录支持硬链接（如 NTFS、ext4）。图形界面也使用同一路径发布结果。命令行保留原文件并拒绝覆盖已有目标，只有所有数据通过检查才发布结果。

两种入口都使用临时文件存放尚未发布的结果。解密的临时文件可能包含明文，进程被强制终止时可能残留。两个入口均使用输出目录。请在自己信任且有足够磁盘空间的机器上运行。文件长度、处理时的系统活动及下载文件名可能对本机软件可见。

## 构建与平台

需要 Go 1.26、Python 3.11 或以上及 Bash。原生接口通过固定版本的 purego 调用。

```sh
go test ./...
go build -o encryption-assistant .
bash scripts/package.sh
```

发布脚本生成 Windows x86-64、Linux x86-64、macOS Intel x86-64、macOS Apple Silicon arm64、源码 ZIP 和 SHA-256 清单。银河麒麟 V10 x86-64 使用 Linux 包，兼容性仍取决于目标机的 GTK 3 和系统运行环境。macOS 包中同时提供独立的命令行二进制。

## EAF v2 文件格式

- 固定 32 字节文件头，包含 8 字节标记 `EAFENC2\n`、16 字节随机盐和 8 字节小端原始长度。
- 从 32 字节随机主密钥和文件盐提取 HKDF-SHA-256 根密钥。用 ASCII 标签 `EAF2 AES-256-GCM` 和小端 64 位块序号扩展每块的 AES 密钥。
- 每块最多 1 MiB，AES-256-GCM 使用四字节零加小端 64 位块序号组成的 nonce。附加认证数据为完整文件头和块序号。每块密文后包含 16 字节认证标签，空文件也有一个认证标签。
- 额外体积为 32 字节文件头加每块 16 字节。0–1 MiB 增加 48 字节，100 MiB 增加 1,632 字节。
- 安全性依赖密钥保管和终端安全。加密文件保留原始长度，已解密的输出对有权限访问它的本机软件可见。
