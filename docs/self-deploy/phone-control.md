# 在自部署 Windows Hub 安装手机操控 0.4.6

远程操控默认关闭。先部署带手机操控支持的 Hub 和网页，再安装扩展。手机还需要配对，并在安卓端单独授权。

## 版本和平台

扩展 `persona-phone` 0.4.6 要求构建号至少为 `202612070714`，扩展协议版本为 1。用 `personad.exe version -v` 查看 `build`。本机 26.12.12-lhg.7 的构建号为 `202612121024`，已达到最低要求。旧程序仍缺设备转发、扩展图片输入和手机设置入口，需要先部署包含 #24863、#24954、#25071 和 Windows 扩展安装修复的自部署版。

[上游 0.4.6 目录](https://github.com/nwverse/persona-extensions/tree/20e4a2c4722c72fcd033f2825c13206a32275738/extensions/persona-phone) 只提供 Linux 和 macOS 的启动命令。Windows 64 位电脑使用下面的本地构建方式。脚本从固定提交导出源码，补上 Windows 启动命令，编译扩展并复制技能与图标。生成的包放在临时目录。

## 安装

在 Hub 电脑上打开 PowerShell 7。以下路径对应本机主仓、扩展仓和 Go 1.27.4。主仓需要已合入本功能。已有扩展仓可直接复用。

```powershell
$src = 'E:\tools\persona-extensions'
if (-not (Test-Path -LiteralPath $src)) {
    git -C 'E:\tools' clone https://github.com/nwverse/persona-extensions.git $src
}
$pkg = & 'E:\tools\persona\scripts\local-deploy\Build-PhoneExtension.ps1' -Source $src
$pkg
```

在同一个窗口指定 Hub 的数据目录。请核对安装预览中的目录、版本和权限，确认目标为本机 Hub 后再同意安装。扩展需要模型调用、手机操控通道和向对话报告任务进度三项权限，分别为 `models`、`device.relay:phone_control`、`assistant.events`。

```powershell
$hub = 'E:\tools\persona-local\bin\personad.exe'
$env:PERSONA_HOME = Join-Path $env:LOCALAPPDATA 'PersonaLocal\hub'
& $hub version -v
& $hub extension install "dir:$pkg" --expect-home $env:PERSONA_HOME
& $hub extension list
```

本地目录安装会复制文件。默认助手的程序位于 `%LOCALAPPDATA%\PersonaLocal\hub\extensions\installed\persona-phone\0.4.6\bin\persona-phone.exe`，扩展数据位于同一 `extensions` 下的 `data\persona-phone`。完成以下步骤后可关闭这个 PowerShell 窗口，避免后续节点命令沿用 Hub 目录。

### Windows 上的运行权限

本地包默认需要沙箱，当前 Hub 的扩展沙箱只支持 Linux 和 macOS。若列表提示沙箱不可用，扩展会停止启动。只有机主确认信任这份源码和本机构建结果，愿意让它以 Hub 进程的系统权限运行时，才在上述窗口单独关闭该扩展的沙箱。保留其他扩展的设置。

```powershell
& $hub extension sandbox persona-phone off --expect-home $env:PERSONA_HOME
& $hub extension list
```

## 开启和停用

1. 在网页「设置 → 助手」打开「允许远程操控手机」。也可以对助手说“请开启远程操控手机”，核对并批准确认卡。两个入口共用 `assistant.phone_control`，由 `persona_settings` 以 `set` 写入布尔值 `true` 或 `false`。
2. 在安卓 Persona 的「设置 → 连接器 → 本机」打开远程屏幕控制并授予无障碍权限。手机上需要支持 `phone_control` 的版本。通知访问由机主在手机上另行决定。保留扩展默认开启的写操作确认。
3. 在「设置 → 模型配置」给 `extension.persona-phone` 选择支持图片的模型。截图可能发送给所选模型提供方。只支持文字的模型可使用手机提供的界面文字和控件信息。
4. 对助手说“列出可操控的手机”，确认 `personaphone_list_devices` 返回目标手机。多台手机时先核对设备名称。

要停用，在网页关掉同一开关或对助手说“关闭远程操控手机”。关闭后会阻止新的设备查询和操控请求，仍允许取消。正在执行的任务可在手机上按停止。
