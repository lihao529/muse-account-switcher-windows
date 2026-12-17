# Muse 账号切换器（Windows 版）

切换 Microsoft Store 官方 Muse Windows 客户端（`Facebook.Muse`）的登录账号，免重新登录，保留设备配对。

## 原理

官方客户端的登录态、设备配对与 WebView2 数据都在：

```
%LOCALAPPDATA%\Packages\Facebook.Muse_8xx8rvfyw5nnt\LocalState
```

本工具给每个账号保存一份该文件夹的快照（`%LOCALAPPDATA%\MuseOfficialSwitcher\profiles\`），切换时完全关闭官方版、换文件夹、重新拉起。只搬移文件夹，不读取、不传输密码、Cookie 或 Token。

## 功能

- 液态玻璃卡片界面（微软雅黑），当前账号选中态
- 自动识别账号 ID 尾号，尝试识别虚拟形象名称/头像（获取不到则不显示）
- 新增 / 改名 / 备份当前账号
- 关闭或最小化缩到系统托盘，右键托盘菜单切账号
- 切换确认合并为一次二次确认
- 命令行：`Muse账号切换器.exe -SwitchTo 账号名`

## 构建

需要 Go（交叉编译 Windows）：

```bash
GOOS=windows GOARCH=amd64 go build -ldflags="-H windowsgui -s -w" -o Muse账号切换器.exe .
```

图标与 manifest 通过 `rsrc` 嵌入（`icon.ico` + `app.manifest` 生成 `rsrc.syso`）。

## 引用的仓库

本项目不是从零发明，明确引用/参考了以下开源仓库：

- **[baoo1230/muse-windows-account-switcher](https://github.com/baoo1230/muse-windows-account-switcher)**（MIT）— 核心思路与切换逻辑来源：LocalState 快照互换、切换前验证、失败回滚、备份、命令行 `-SwitchTo`。本项目用 Go 重写其 PowerShell 实现，逻辑对齐，快照目录兼容。
- **[yifei-flysky/muse-switch](https://github.com/yifei-flysky/muse-switch)** — 参考了托盘切号形态，以及从 `auth\defaults.json` 的 `muse_sign_in_user` 读取账号 ID 尾号的做法。
- **[lxn/walk](https://github.com/lxn/walk)** — Windows 原生 GUI 库（界面、托盘图标）。
- **[akavel/rsrc](https://github.com/akavel/rsrc)** — 把图标与 manifest 嵌入 exe。

界面设计参考了 Liquid Glass / 玻璃拟态设计规范（选中态 accent 浅填充、1px 高光描边、柔阴影、8px 间距网格）。

## 注意

- 非官方工具，与 Meta 无关；多账号使用可能触发平台风控，主号谨慎。
- 切换会强制结束官方版，未发送的输入可能丢失，先保存再切。
- 首次切换前请先备份当前账号。

## License

MIT
