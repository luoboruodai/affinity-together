# Affinity Together

[English](README.md) · [版本下载](https://github.com/luoboruodai/affinity-together/releases)

和同事各自打开一份 Affinity 文档，用一枚房间令牌一起工作，最多八人。画布上能看到对方的姓名光标、彩色选框和操作反馈。评论钉跟着图层移动，靠近即可阅读，点击进入讨论。

![Affinity 画布上的双人评论预览](docs/media/comment-preview.png)

[观看 12 秒 Mac 画布实录](https://github.com/luoboruodai/affinity-together/releases/download/v0.3.1/Affinity-Together-0.3.1-macOS-Canvas.mp4) · [Windows 原生构建与安装记录](https://github.com/luoboruodai/affinity-together/actions/workflows/windows-release.yml)

已安装 Windows EXE 的分项实录　[原生协作面板](https://github.com/luoboruodai/affinity-together/releases/download/v0.3.1/Affinity-Together-0.3.1-Windows-Panel.mp4) · [测试宿主画布](https://github.com/luoboruodai/affinity-together/releases/download/v0.3.1/Affinity-Together-0.3.1-Windows-Test-Canvas.mp4)

## 安装

| 平台 | 安装器 |
| --- | --- |
| macOS 14 或更新版本，Apple 芯片 | [下载 Mac 安装包](https://github.com/luoboruodai/affinity-together/releases/latest/download/Affinity-Together-macOS-arm64.pkg) |
| Windows x64 | [下载 Windows EXE 安装器](https://github.com/luoboruodai/affinity-together/releases/download/v0.3.1/Affinity-Together-0.3.1-Windows-x64-Setup.exe) |

两个安装器均自带运行环境。Mac 安装到当前用户的「应用程序」目录，应用使用本地临时签名，安装包未经 Apple 公证。Windows 安装器目前未签名。Release 提供 SHA-256 校验值。

## 第一次协作

1. 两人在各自电脑打开同一文件的副本，切到同一跨页。可以从[双图层示例](examples/会合.svg)开始。
2. 在 Affinity 设置中启用本机 Model Context Protocol 服务和脚本执行。启动 Together，填写昵称。
3. 任意一方点「创建房间」，再点「＋」复制令牌。另一方点「加入房间」，粘贴即可。两端都通过出站 HTTPS 访问内置服务。
4. 两端分别点「对齐画布」，指定当前可见跨页的两个对角。平移或缩放后重新对齐。鼠标靠近评论钉会展开预览，点击可回复。

## 本版支持

| 功能 | 表现 |
| --- | --- |
| 协作者 | 显示彩色姓名光标、选区和图层操作。每个人都能保留自己的本地选区。 |
| 文档编辑 | 同步图层改名、显隐和受支持顶层元素的平移。选框和评论可跟随图层。 |
| 讨论 | 房间发言、画布或图层评论、线程回复、表情回应。 |
| 文档校验 | 入房时核对跨页与图层基线，遇到不兼容的修改会暂停受影响端的写回。 |

Together 使用贴靠 Affinity 的独立原生窗口。原文件由各端独立保存，公网房间接收同步所需的图层属性、在线状态与讨论。持有效令牌者可加入，房主离开时房间结束。本版同步范围以表中操作为限，画笔、文字内容、旋转、缩放、改色和图层结构编辑尚待支持。

使用 Node.js 22 或更新版本运行 `npm test`。构建入口和第三方许可见[英文说明](README.md)，平台实测范围见[验收说明](docs/verification.md)。
