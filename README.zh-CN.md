<div align="center">

# Affinity Together

把十位房间令牌发给协作者，对方就能打开你手上的 Affinity 文档，一起编辑和批注。

[简体中文](README.zh-CN.md)　｜　[English](README.md)　｜　[下载 0.1.0](https://github.com/luoboruodai/affinity-together/releases/tag/v0.1.0)

![Affinity 画布上的成员选区与评论预览](docs/media/comment-preview.png)

</div>

## 快速开始

| 系统 | 安装包 |
| --- | --- |
| macOS 14 或更新版本，Apple 芯片 | [下载 Mac 安装包](https://github.com/luoboruodai/affinity-together/releases/download/v0.1.0/Affinity-Together-macOS-arm64.pkg) |
| Windows x64 | [下载 Windows 安装器](https://github.com/luoboruodai/affinity-together/releases/download/v0.1.0/Affinity-Together-0.1.0-Windows-x64-Setup.exe) |

1. 两端打开 Affinity，在设置中启用本机 MCP、脚本执行和桌面文件访问，再打开 Together。
2. **房主**　打开含图层的文档，点「创建房间」，再点成员头像旁的「＋」复制令牌。分享的副本包含当前未保存的编辑，原件可以继续编辑。
3. **来宾**　选「加入房间」，粘贴区分大小写的十位令牌。Together 自动下载并校验文件，在 Affinity 打开可编辑副本。文件保存在「桌面 → Affinity Together」。
4. 两端点「对齐画布」，各自标出当前跨页的两个对角。缩放或平移后重新对齐。鼠标靠近评论钉可预览，点击可展开讨论。

Mac 和 Windows 都能建房。安装包内置公网服务地址与 Node 运行时，每个房间最多八人，单份文档上限 64 MiB。Mac 安装到当前用户的「应用程序」目录，应用使用临时签名，安装包未经公证。Windows 安装器未签名。

## 能一起做什么

| 协作者的动作 | 你看到的变化 |
| --- | --- |
| 移动鼠标、选中图层 | 光标带姓名，图层按成员颜色高亮，各自保持独立选区 |
| 重命名、切换显隐、移动受支持的顶层元素 | 属性写入自己的 Affinity 副本，关联评论钉跟随元素移动 |
| 评论、发言、回复、表情回应 | 画布上出现评论钉，讨论和回复可在面板里继续 |

Together 使用靠近 Affinity 的独立原生面板。建房时传输整个文档文件，后续实时同步当前跨页中上表所列的变更。文字内容、笔触、颜色、旋转、缩放和图层结构的更改可以通过重新建房分享。外链素材与字体可能需要另行安装。

持有有效令牌的人可以取得文档。房间服务暂存文件、图层状态与讨论，房主离开后关闭房间。来宾已下载的本地副本会保留。

## 构建与实测

Node.js 22 或更新版本可运行 `npm test`。在 Apple 芯片 Mac 上，使用 `TOGETHER_NODE_DIST=/path/to/node-distribution bash build.sh` 构建。Windows 安装器在 GitHub 的原生 Windows 运行器上构建与测试。

[Mac 面板与画布实录](docs/verification.md#macos)　｜　[Windows 面板与画布实录](docs/verification.md#windows)　｜　[Windows 构建](.github/workflows/windows-release.yml)　｜　[Affinity 宿主适配](host/README.md)　｜　[房间服务](relay/README.md)　｜　[示例文档](examples/会合.svg)

独立项目。第三方组件的许可见 [Affinity MCP 适配器](host/LICENSE.affinity-mcp) 与 [BudouX 声明](native/budoux/NOTICE)。
