# Encryption Assistant · 文件加密助手

离线文件加密、解密与完整性验证。原生图形界面与命令行使用 EAF v2 文件格式。桌面文件操作支持进度显示和取消。

| 平台 | 架构 | 发布格式 |
|---|---|---|
| Windows | x86-64、ARM64 | ZIP，图形界面与命令行 |
| macOS 13+ | Intel、Apple Silicon | ZIP，应用包与命令行 |
| Linux | x86-64、ARM64 | ZIP、DEB，GTK 3 图形界面与命令行 |
| Linux | LoongArch64 | ZIP，仅命令行 |

[发行版本](https://github.com/zhujiayi2/Encryption-Assistant/releases) · [版本记录](CHANGELOG.md) · [安全模型](SECURITY.md) · [管理策略](MANAGEMENT.md) · [审计整改](AUDIT-REMEDIATION.md) · [测试向量](FORMAT-VECTORS.md)

## 命令行

```sh
encryption-assistant keygen -protect -out archive.key
encryption-assistant encrypt -key archive.key -in report.zip -out report.zip.eaf
encryption-assistant verify -key archive.key -in report.zip.eaf
encryption-assistant decrypt -key archive.key -in report.zip.eaf -out report-restored.zip
```

| 命令 | 用途 |
|---|---|
| `ui` | 启动原生桌面界面并接收拖入的文件或文件夹 |
| `keygen` | 生成随机 256 位密钥。使用 `-protect` 启用口令保护 |
| `keyprotect` | 将既有密钥重新封装到新的受口令保护的密钥文件 |
| `encrypt` | 加密普通文件或压缩包 |
| `encrypt-envelope` | 使用每文件独立数据密钥的加密封装预览，支持 `-pad` 隐藏精确长度 |
| `encrypt-dir` | 将文件夹流式封装为 TAR 后加密 |
| `encrypt-batch` / `decrypt-batch` | 将多个文件依次写入指定目录，保留已完成的结果 |
| `verify` | 验证完整密文，不写出明文 |
| `decrypt` | 完整认证后解密并保存到新文件 |

## 收件人共享

```sh
encryption-assistant share-keygen -out alice.identity.age > alice.pub
encryption-assistant share-encrypt -to alice.pub -to bob.pub -in report.zip -out report.age
encryption-assistant share-decrypt -identity alice.identity.age -in report.age -out report.zip
```

共享文件使用 age 格式。软件收件人使用 X25519，私钥文件使用口令保护。YubiKey 通过已安装的 `age-plugin-yubikey` 接入，公钥及身份分别通过 `-to-hardware`、`-hardware-identity` 提供。硬件操作需要对应的驱动及设备。

## 安全设计

- **文件加密** · AES-256-GCM，HKDF-SHA-256，1 MiB 分块，文件头和序号参与认证。
- **密钥文件** · 支持随机原始密钥及 Argon2id 口令封装。受保护密钥通过桌面口令窗口或交互式终端解锁。桌面默认生成受保护密钥。
- **输出发布** · 验证后发布，不覆盖现有文件。原生发布不可用时采用独占创建和复制。Linux 优先使用匿名暂存。
- **容器开销** · 32 字节文件头，每块 16 字节认证标签。EAF v2 文件头记录原始长度；封装预览的填充模式公开长度区间。
- **威胁模型** · 保护缺少密钥的一方无法读取或修改的静态密文。密钥、解密后的数据及原始终端均需单独保护。强制退出可能留下命名暂存文件。

## 更新

更新命令验证 Ed25519 签名、版本、平台和文件摘要，并支持定时检查、暂存 ZIP 及并行版本安装。更新通道使用单独分发的受信任公钥。配置见 [管理策略](MANAGEMENT.md)。

## 构建

```sh
go test ./...
go build -o encryption-assistant .
bash scripts/package.sh
```

构建依赖 Go 1.27.5、Python 3.11 和 Bash。Debian 安装包需 `dpkg-deb`。制品包含 SHA-256 校验清单、CycloneDX SBOM 和许可证声明。Linux 图形界面需 GTK 3。

## 许可证

[Apache-2.0](LICENSE) · [第三方声明](NOTICE)
