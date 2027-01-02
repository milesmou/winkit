# WinKit

WinKit 是一个常驻系统托盘的 Windows 工具箱，使用 Go、MyGo、TypeScript 和 Vite 构建。

## 功能

- **命令面板**　默认按 `Alt+Space` 唤起，支持拼音和首字母搜索。输入 `>` 查找命令、`=` 计算算式、`卸载 应用名` 定位已安装应用。
- **截图与录屏**　独立框选、窗口识别、标注、长截图、英文翻译、录制 MP4 视频或 GIF 动图，无需 PixPin 或 FFmpeg。
- **键盘管理器**　映射单键和组合键，可限定目标应用，也可映射到音量、静音和媒体控制等系统功能。
- **深度卸载器**　管理桌面和商店应用。卸载完成后检查疑似残留，清理前请逐项核对。注册表备份可从「配置与备份」查看。
- **优化设置**　管理搜索热点、小组件、客户体验改善计划、Windows 更新和 UAC 提权提示，提供智能应用控制的系统设置入口。
- **Explorer 设置**　调整文件显示、右键菜单、快捷方式和任务栏。更多文件显示选项可从「文件夹选项」打开。

## 截图与录屏

按 `Ctrl+Alt+A` 开始截图，也可从侧栏、托盘或命令面板打开「截图与录屏」。在「概览 → 常用设置 → 截图快捷键」中直接按下新组合键，或用鼠标选择按键并保存。此快捷键独立于键盘映射开关。若快捷键被其他程序占用，可释放后点击「重试」，或改用其他组合键。

- 拖动框选，或单击选取窗口。拖动边角调整范围，`Ctrl+A` 选择整个虚拟桌面。用矩形、箭头、画笔、文字和马赛克标注，`Ctrl+Z` 撤销，`Enter` 或 `Ctrl+C` 复制，`Ctrl+S` 保存 PNG，`Esc` 退出。
- 在添加标注前选择「长截图」或「录屏」。两种模式从原窗口读取画面，最小选区为 64 × 64 像素。蓝框标出采集范围。系统支持排除控制条时，可以拖动长截图标题栏或录屏计时区。
- **长截图**　缓慢向下滚动，或点击「自动滚动」后将鼠标移入选区。移出选区暂停，移回继续。侧边缩略图的绿框表示最新拼接的区域。若对齐失败，往回滚一点再试。可直接复制、保存 PNG 或进入编辑。部分应用不响应自动滚动，请改用手动滚动。重复图案、视频和动态广告可能影响拼接。上限为 30000 像素高或 128 MiB 未压缩像素数据。
- **录屏**　选择 MP4 或 GIF、帧率、倒计时和是否显示鼠标，点击「开始录制」。默认倒计时 3 秒，可跳过。录制不含声音，暂停期间的画面与时间不计入成片。停止后可回放、保存或确认重录。取消保存仍保留预览。正常退出后清理临时文件。MP4 使用 Windows Media Foundation 的 H.264 编码器，奇数边长向内裁掉一像素。
- **离线翻译**　框选英文，点击「翻译」。Windows 英语 OCR 在本机识别文字，随后自动翻译成中文。可修改原文重新翻译，也可分别复制原文和译文。若缺少英语 OCR，请在 Windows 语言选项中安装英语的光学字符识别功能。
- 首次使用会自动下载约 120 MB 的英译中模型，优先使用魔搭 ModelScope，失败或连续 20 秒无进度时自动切换至 Hugging Face。翻译框会显示当前下载源与进度。关闭可暂停，下次会尝试续传。两处下载使用同一份 SHA-256 校验清单。模型保存在 `%LOCALAPPDATA%\WinKit\models\opus-mt-en-zh`，缓存完整时可断网使用。截图和文字均不上传，下载失败时不会切换到在线翻译。

## 开机自启动

在「概览 → 常用设置」打开「开机自启动」后，默认勾选「静默启动」。登录 Windows 后只驻留托盘，命令面板、截图快捷键和已启用的键盘映射照常工作。点击托盘图标或再次运行 WinKit 即可打开主界面。取消勾选后，下次登录会直接显示主界面。

## 应用更新

在「概览 → 常用设置 → 应用更新」选择仅手动检查、自动检查（默认）或自动下载并安装。也可以点击左下角版本号，或在托盘菜单中选择「检查更新」。自动检查通常在启动约 10 秒后执行，持续运行时每天检查一次。静默启动时，更新检查会推迟到第一次打开主界面或主动检查更新时。发现新版本时可查看更新说明、安装、稍后提醒或跳过。自动安装完成后下次启动生效。

正式构建通过 MyGo 从 [GitHub Releases](https://github.com/milesmou/winkit/releases) 获取更新清单并验证更新包签名。更新需要安装目录可写。开发模式不自行更新。首个正式版本发布前没有在线清单，手动检查可能提示无法获取更新。尚未集成更新功能的旧版本需要先手动升级一次。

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

构建产物位于 `build/` 下对应平台的目录。使用便携版时，请将 `WinKit.exe` 和同目录资源一起保留，旧版本已使用的透明图标仍依赖 `winkit-transparent.ico`。

### 发布签名更新

1. 在 `mygo.config.ts` 提升版本号，并在 `CHANGELOG.md` 中添加对应的版本章节。首次发布可直接使用当前版本。将改动和工作流推送到 `main`。
2. 在 GitHub Actions 手动运行「WinKit 签名发布草稿」。工作流使用仓库 Secret `MYGO_UPDATER_PRIVATE_KEY` 签名，创建对应提交的草稿。不会覆盖已有发布。
3. 核对安装程序、`update-windows-amd64.json`、归档和可选的增量包。发布草稿并设为最新正式版后，低版本客户端才能收到更新。

本地用 `npm run build:update` 生成签名更新包。优先使用 `MYGO_UPDATER_PRIVATE_KEY`，否则使用 `%APPDATA%\mygo\update-keys\winkit\mygo-update.key`。私钥须妥善备份，不能提交至仓库。客户端只信任构建时写入的公钥，换密钥会影响旧客户端更新。普通开发构建无需私钥。

## 使用注意

WinKit 默认以普通权限运行。更改系统级设置、恢复旧版系统图标配置或清理受保护的卸载残留时，WinKit 会按需请求管理员授权。临时进程处理单次操作或一批清理项目后退出，主程序继续运行。取消授权后可以重试。若要向管理员窗口发送键盘映射或自动滚动操作，可从托盘菜单选择「以管理员身份重启」。

部分设置受 Windows 版本、已安装组件或组织策略限制。修改 Explorer 设置后，部分效果需重启资源管理器才能看到，请先完成文件操作。

关闭 UAC 提权弹窗会降低安全性。长期暂停 Windows 更新可能错过安全补丁，实际暂停期限以 Windows 更新页面为准。

## 第三方组件

拼音检索使用 [go-pinyin](https://github.com/mozillazg/go-pinyin)，其许可见 [go-pinyin-LICENSE.txt](resources/go-pinyin-LICENSE.txt)。

离线翻译使用 [Transformers.js](https://github.com/huggingface/transformers.js)、[ONNX Runtime Web](https://github.com/microsoft/onnxruntime) 和 [OPUS-MT 英译中量化模型](https://huggingface.co/Xenova/opus-mt-en-zh)（原始模型为 [Helsinki-NLP/opus-mt-en-zh](https://huggingface.co/Helsinki-NLP/opus-mt-en-zh)）。许可见 [translation-LICENSE.txt](resources/translation-LICENSE.txt)。
