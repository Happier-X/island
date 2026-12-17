# 浮岛

浮岛是一个 Windows 桌面悬浮组件。界面使用 [MyGo 原生 UI](https://mygo.run/zh/docs/ui) 和 Go 编写。

- 默认显示在主屏幕工作区顶部中央，收起时显示本地时间和电池状态。
- 点击悬浮条可展开，选择 5、15 或 25 分钟专注计时。收起后仍显示倒计时，完成后悬浮条会显示「专注完成」。
- 支持暂停、继续和重置。按 Esc 可收起面板。右键托盘图标可显示、隐藏或退出，按 Ctrl+Alt+I 可重新显示浮岛。

## 截图与贴图

- 点击「截图」或按 Ctrl+Alt+S，浮岛会在鼠标所在的显示器打开自己的截图界面。拖动鼠标框选区域，按 Enter 截取当前屏幕，按 Esc 取消。开发版截图快捷键为 Ctrl+Alt+Shift+S。
- 截完会打开浮岛预览，可复制、保存为 PNG，或用「贴图」将截图钉在屏幕上。
- 图片预览支持画笔、箭头、矩形、马赛克、裁剪和顺时针旋转。点击颜色和线宽按钮可切换设置。用 Ctrl+Z 撤销，Ctrl+Y 重做，复制和保存使用编辑后的原分辨率图片。
- 选择「取色」后点击图片上的像素，可复制该点的 HEX 色值。
- 在图片上滚动鼠标滚轮可缩放，点击比例按钮恢复适应窗口。用透明度滑块可调整整个贴图窗口的透明度。
- 「贴剪贴板」将当前的图片或文字放进可拖动、可缩放的置顶窗口。贴图支持复制，图片也可保存为 PNG。右键托盘可直接截图和贴图。
- 「另存 PNG」从剪贴板保存图片。

## 构建与运行

适用于 Windows，构建需要 Go 1.27.3 或更新版本。在项目目录中打开 PowerShell。

```powershell
go build -tags mygo_nowebview -ldflags "-H windowsgui" -o .\dist\Island.exe .
& .\dist\Island.exe
```

初次验收时，可以观察悬浮条是否在屏幕顶部置顶，测试展开和收起、计时暂停和继续、托盘隐藏与快捷键恢复。

## 正式安装和本地开发

日常使用时，从 [GitHub Releases](https://github.com/Happier-X/island/releases) 下载 `Island.exe`，放进 `%LOCALAPPDATA%\Programs\Island`，再为它创建开始菜单快捷方式。更新时先通过托盘退出正式版，再换成新下载的文件。

开发时，在源码目录里构建独立的开发版。它在屏幕底部显示，有独立的托盘图标和实例标识，按 Ctrl+Alt+Shift+I 可呼出。正式版继续使用 Ctrl+Alt+I。

```powershell
go build -tags mygo_nowebview -ldflags "-H windowsgui -X main.buildMode=development" -o .\dist\Island-dev.exe .
& .\dist\Island-dev.exe
```

再次构建前，从开发版托盘菜单退出开发版。
