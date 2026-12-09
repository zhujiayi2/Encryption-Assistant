# 管理策略与可信更新

## 管理策略

部署位置：

| 平台 | 策略文件 |
|---|---|
| Linux | `/etc/encryption-assistant/policy.json` |
| macOS | `/Library/Application Support/Encryption Assistant/policy.json` |
| Windows | `%ProgramData%\Encryption Assistant\policy.json` |

Linux 和 macOS 目录及文件应由 root 管理，不向组或其他用户开放写入。Windows 目录及文件由 SYSTEM 或 Administrators 持有，写入权限仅授予这两个主体。未配置时不启用强制策略。

```json
{
  "require_protected_keys": true,
  "require_padded_envelope": true,
  "required_sharing_recipient": "",
  "disable_updates": false
}
```

- `require_protected_keys` 要求 EAF 密钥文件启用口令保护。仍可用 `keyprotect` 封装旧密钥。
- `require_padded_envelope` 将新建个人加密文件切换为带填充的 EAF 封装。
- `required_sharing_recipient` 接受组织的 age X25519 公钥，并加入每次共享的收件人列表。托管仅覆盖共享命令产生的文件。
- `disable_updates` 关闭更新命令。

这些控制应用于本客户端。操作系统的应用执行策略仍需单独管理。

## 更新签名

```sh
go run ./cmd/update-sign -key /secure/update.seed -public update.pub
go run ./cmd/update-sign -key /secure/update.seed -dist dist
```

通过可信渠道分发 `update.pub`，并将公钥加入仓库 `release/update.pub`。GitHub Release 工作流从仓库 Secret `UPDATE_SIGNING_SEED` 读取种子的十六进制内容。私钥不得与发行包一同分发。

```sh
encryption-assistant update -trust-key update.pub
encryption-assistant update -trust-key update.pub -stage-dir updates -interval 6h
encryption-assistant update -trust-key update.pub -install-dir apps -interval 6h
```

受信任的清单需通过 Ed25519 验证、未过期且版本高于运行版本。下载按签名中的平台、文件名、长度和 SHA-256 校验。第二条命令周期性检查并自动暂存新版 ZIP。第三条命令验签后将应用安装到新的版本目录。程序在暂存或安装完成后退出，保留运行中的旧版本，不自动启动新程序。
