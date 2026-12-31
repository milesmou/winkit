# WinKit

WinKit 是一个常驻系统托盘的 Windows 工具箱，使用 Go、MyGo、TypeScript 和 Vite 构建。

## 功能

- **命令面板**　默认按 `Alt+Space` 唤起，支持拼音和首字母搜索。输入 `>` 查找命令、`=` 计算算式、`卸载 应用名` 定位已安装应用。
- **键盘管理器**　映射单键和组合键，可限定目标应用，也可映射到音量、静音和媒体控制等系统功能。
- **深度卸载器**　管理桌面和商店应用。卸载完成后检查疑似残留，清理前请逐项核对。注册表备份可从「配置与备份」查看。
- **优化设置**　管理搜索热点、小组件、客户体验改善计划、Windows 更新和 UAC 提权提示，提供智能应用控制的系统设置入口。
- **Explorer 设置**　调整文件显示、右键菜单、快捷方式和任务栏，也可快速打开常用系统工具。

## 本地开发

在 Windows 上安装 Go（版本见 [go.mod](go.mod)）、Node.js 22.12 或更高版本、npm 和 Microsoft Edge WebView2 Runtime。在项目根目录用 PowerShell 运行以下命令。

```powershell
npm ci
npm run dev
```

修改 Go 端公开服务接口后，运行 `npm run generate` 更新 `src/mygo.ts`。

## 测试与打包

```powershell
$env:CGO_ENABLED = '0'
go test ./...
npm run typecheck
npm run build
```

构建产物位于 `build/` 下对应平台的目录。使用便携版时，请将 `WinKit.exe` 和同目录资源一起保留，图标隐藏功能需要 `winkit-transparent.ico`。

## 使用注意

部分设置需要管理员权限，也可能受 Windows 版本、已安装组件或组织策略限制。修改 Explorer 设置后，部分效果需重启资源管理器才能看到，请先完成文件操作。

关闭 UAC 提权弹窗会降低安全性。长期暂停 Windows 更新可能错过安全补丁，实际暂停期限以 Windows 更新页面为准。

## 第三方组件

拼音检索使用 [go-pinyin](https://github.com/mozillazg/go-pinyin)，其许可见 [go-pinyin-LICENSE.txt](resources/go-pinyin-LICENSE.txt)。
