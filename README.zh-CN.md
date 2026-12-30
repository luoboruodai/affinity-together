<div align="center">

# Affinity Together

**把实时协作，放进同一块画布。**

一份十位令牌，把协作者带进你正在设计的 Affinity 画布——一起移动图层、标评论、聊想法，或者跟着彼此的视角看设计。

[English](README.md) · [简体中文](README.zh-CN.md) · [下载最新版本](https://github.com/luoboruodai/affinity-together/releases/latest)

[![Release](https://img.shields.io/github/v/release/luoboruodai/affinity-together?label=Release&color=3B5A24)](https://github.com/luoboruodai/affinity-together/releases/latest)
![macOS](https://img.shields.io/badge/macOS-arm64-F5F2E9?labelColor=CDE098&color=CDE098&logo=apple&logoColor=1D332A)
![Windows](https://img.shields.io/badge/Windows-x64-F5F2E9?labelColor=F7D8CC&color=F7D8CC&logoColor=1D332A)
![Node](https://img.shields.io/badge/Node-%E2%89%A522-F5F2E9?labelColor=E4F0CC&color=E4F0CC&logoColor=1D332A)

<img src="docs/media/hero-showcase.png" alt="Affinity Together 暖奶油与鼠尾草界面预览" width="100%">

</div>

## ✨ 0.4.0 有什么新东西

- **全新暖奶油 + 鼠尾草视觉**：Mac 与 Windows 双端统一换新——暖奶油底、鼠尾草绿气泡、珊瑚色表情方键、柔彩头像光环，文字对比度全部经过 WCAG 校验。
- **聊天与评论更有手感**：同一作者连续发言收紧分组、不重复头像姓名；气泡回应 chip 带计数（自己回应的有细描边）；`@成员` 高亮；评论下方内联「回复…」只在底部输入框回复不跳页；未读绿点已读即消。
- **uispace 风格表情选择器**：355 个精选 emoji、8 个分类标签、顶部搜索（支持中文关键词）、方向键选择；点选后插进正在输入的文字里，想发再发。
- **跟随成员视角 & 自动识别对齐（macOS）**：一键让画布「适应」自动完成坐标校准，不用手点两个对角；开启跟随成员的视角后画布随对方缩放/平移，手动动鼠标立即退出。
- **更稳、更懂中文**：修复代理网络下的公网连接、中文文件名兼容（副本文件名自动用纯英文保证打开，面板标题仍显示中文原名）；短暂网络抖动不再乱弹提示，图层同步也不会因为缺字体换行导致文字变宽就误判暂停。
- **兼容性透明**：面板会自动读取本机 Affinity 版本并随房间同步，两端版本不一致时给出提示；不同工程时可在房间支持下降级为「仅聊天」模式。

> **关于公网房间服务的版本说明**：公网房间后端当前仍为 0.1.0 协议服务。核心的进房、文档副本交付、图层位置/显隐/重命名同步、评论与聊天在公网上正常工作。0.4.0 新增的「不同工程自动仅聊天」「成员视角/字体清单字段透传」与「公网资源传输端点」需要公网后端升级后才会在线上生效（代码已就绪，向后兼容旧房间）。

## ⬇️ 下载 0.4.0

| 平台 | 推荐安装包 | 便携免安装 | 运行要求 |
| --- | --- | --- | --- |
| **macOS（Apple 芯片 arm64）** | [下载 .pkg 安装包](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-macOS-arm64.pkg) | [下载 .zip 解压版](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-macOS-arm64.zip) | macOS 14 或更新 |
| **Windows x64** | [下载 Setup.exe 安装器](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-0.4.0-Windows-x64-Setup.exe) | [下载 Portable.zip 便携版](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-0.4.0-Windows-x64-Portable.zip) | Windows 10/11 64 位 |

全部附件均附带 [`SHA256SUMS.txt`](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/SHA256SUMS.txt) 校验清单。安装包内置官方 Node.js 运行时（v24.23.0），无需单独安装 Node。

> **首次打开未签名提示**：本项目不伪造签名。macOS 包为 ad-hoc 本地签名且未公证，打开 `.pkg` 时请**右键 → 打开**，或在「系统设置 → 隐私与安全性」中允许；解压 `.zip` 后若提示无法验证开发者，同样在应用上**右键 → 打开**。Windows 安装器未做代码签名，SmartScreen 提示时选「更多信息 → 仍要运行」。

## 🚀 三步开始协作

1. **打开 Affinity 并开启本机接口**：两端都打开 Affinity（3.x，建议 3.3+），在「设置」中启用**本机 MCP、脚本执行**以及**桌面文件访问**。
2. **房主建房**：打开含图层的文档，点「创建房间」，再点头像旁的「＋」复制十位房间令牌（区分大小写）发给朋友。
3. **来宾进房**：选「加入房间」，粘贴令牌。Together 会接收房主当前文档的可编辑副本并恢复对应跨页（支持中文标题）；随后即可一起操作、评论、聊天。移动鼠标或用「跟随」菜单可以校准画布坐标或跟随成员视角。

桌面面板是靠近 Affinity 的原生浮窗：在 macOS 默认始终在前台（菜单栏可切回「仅随 Affinity 显示」），Windows 可点面板右上角切换置顶。

## 🖼️ 更多界面细节

<table>
  <tr>
    <td width="50%" align="center"><img src="docs/media/panel-chat.png" alt="聊天发言页：鼠尾草气泡、回应 chip 与 @ 高亮" width="340"></td>
    <td width="50%" align="center"><img src="docs/media/panel-comments.png" alt="评论页：内联回复与画布选点" width="340"></td>
  </tr>
  <tr>
    <td align="center"><b>发言</b>：连续气泡分组 · 回应计数 · 正在操作状态</td>
    <td align="center"><b>评论</b>：图层标签 · 内联回复不跳页 · 画布选点</td>
  </tr>
</table>

## 🤝 一起能做什么

| 协作者的动作 | 你在自己画布上看到的变化 |
| --- | --- |
| 移动鼠标、选中图层 | 带姓名的成员光标、成员色图层选框高亮（各自保持独立选区） |
| 重命名、显隐、移动受支持的顶层图层 | 变更实时写入各自的 Affinity 副本，关联评论钉跟随元素移动 |
| 评论、发言、回复、表情回应 | 画布评论钉与悬浮讨论卡，面板内继续讨论，支持五种固定表情回应 |
| 视角跟随（macOS）与自动对齐 | 跟随目标成员的缩放视角；一键自动校准光标与评论钉位置 |

**当前同步范围说明**：建房时传输整个文档副本，后续实时同步当前跨页中的上述变更。文字内容、笔触、颜色、旋转、缩放、图层增删/结构变更以及新增素材文件目前通过重新建房分享最新文档；公网资源传输接口已在核心层就绪，面板尚未自动把外部素材写回工程。外链素材与字体可能需要另行安装。每个房间最多 8 人，单份共享文档上限 64 MiB，房主离开会结束房间。

## 🛠️ 从源码构建与测试

需要 Node.js ≥ 22（推荐 24）与 Apple 芯片 Mac。

```bash
npm test                 # 协议、房间、资源与宿主契约测试（112 项）
bash build.sh            # 在 build/ 下生成 Affinity Together.app（Apple 芯片）
```

- 打 macOS 安装包：`bash packaging/macos/package.sh "build/Affinity Together.app" <输出目录>`
- Windows x64 构建与测试在原生 Windows 运行器（GitHub Actions `windows-release.yml`）上执行：`go test ./windows`、Inno Setup 安装器、已安装 GUI 冒烟与卸载测试。

## 📂 目录导览

- `native/` — macOS 原生面板与画布浮层（SwiftUI / AppKit / Accessibility / CGEvent）
- `windows/` — Windows x64 原生面板与画布覆盖层（Go 标准库 Win32 / GDI）
- `core/` — 房间协议、客户端会话、资源寻址传输与共享层（纯 ESM JavaScript）
- `host/` — Affinity 本地 MCP + SDK 脚本桥接适配器（含第三方 MIT 适配器许可）
- `relay/` — 本地 HTTP 与公网 Worker 房间中继服务
- `tests/` — 协议/宿主/资源契约测试与原生测试

## 第三方组件与许可

本项目独立开发，与 Serif / Canva 无官方隶属关系。图标素材之外，内嵌运行时与组件许可如下：

- **uispace emoji 数据**（`core/emoji-catalog.json`）：源自 [uispace](https://github.com/zernonia/uispace)，MIT License（随包附 `uispace-LICENSE.txt`）。
- **Affinity MCP 适配器**（`host/affinity-mcp.cjs`）：MIT License，详见 [`host/LICENSE.affinity-mcp`](host/LICENSE.affinity-mcp)。
- **BudouX 断行模型**（`native/budoux/`）：Apache-2.0，声明见 [`native/budoux/NOTICE`](native/budoux/NOTICE)。
- **Node.js 运行时**：随安装包附带官方二进制，许可见安装包内 `Node-LICENSE.txt`。
