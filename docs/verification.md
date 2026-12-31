# Release verification / 安装包验收

## v0.4.0（2026-12-31）

- Release：https://github.com/luoboruodai/affinity-together/releases/tag/v0.4.0 （提交 `16aeffd`，Mac/Windows 四包 + 校验清单）。
- Windows CI：https://github.com/luoboruodai/affinity-together/actions/runs/52975578445 （安装/升级/卸载 smoke 与已装 EXE GUI smoke 通过，Affinity 宿主为合成夹具，**尚未在装有正式 Affinity 的 Windows 真机验收**）。
- 更早的 0.1.0/0.3.1 GitHub Releases 已下线（仅保留最新版，git tag 仍保留）。下文链接到的 4 段 0.1.0 录屏已原样存档在 v0.4.0 Release 附件中（文件名与内容未改，用于回看历史验收）。

## macOS（早期 0.1.0 实录存档）

在 Apple 芯片 Mac 上用 PKG 覆盖已安装的 0.3.1，核对安装目录中的程序、版本号与房间适配代码。真实宿主为 Affinity 3.3.1。

- **文档交付**　在未保存的两跨页文档中编辑第二个跨页，用安装包中的协作核心建房。另一会话经公网服务接收文件并打开独立的可编辑副本，回到第二个跨页，追上上传后的改名，再向房主发言。测试核对了原文档的路径与未保存状态。
- **图层与选区**　两个真实文档经公网房间互通，验证带小数坐标的位移、改名、显隐、选框跟随、独立选区与取消选择，以及带图层位置的评论和回应。另用八个会话验证人数上限、同时移动光标和关房后令牌失效。
- **面板**　录制安装后应用的「创建房间」和「加入房间」。合并的是两次独立操作，建房和加入之间有一次剪切。画面仅采集 Together 窗口。
- **画布**　在真实 Affinity 文档上录制评论钉。指针移近后展开，移开后收起，再次靠近并点击可进入讨论。另一位协作者由同机测试会话驱动。录屏采集 Affinity 画布和原生覆盖层；对齐使用测试测得的跨页边界。

[Mac panel / 面板](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-0.1.0-macOS-Panel.mp4)　｜　[Mac canvas / 画布](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-0.1.0-macOS-Canvas.mp4)

## Windows（早期 0.1.0 实录存档）

The x64 installer runs on a native GitHub Windows runner. Checks use the installed executable, its bundled Node runtime, a real Win32 panel and an explicitly synthetic Affinity SDK host. They cover room entry, document delivery, layer edits and selection, threaded feedback, the reply inbox and canvas pin hover. The two videos show the panel and canvas separately.

Windows 录屏使用真实安装后的 Together 面板，画布的 Affinity 宿主为测试夹具。项目尚未在装有正式 Affinity 的 Windows 电脑上完成这一组验收。

[Windows panel / 面板](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-0.1.0-Windows-Panel.mp4)　｜　[Windows test canvas / 测试画布](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-0.1.0-Windows-Test-Canvas.mp4)

## Cross-network rooms / 双向公网房间

The installed Mac and Windows runtimes connected from different networks to the public HTTPS service. Each created a room and joined the other using a ten-character, case-sensitive code. The guest started without the fixture document. The test verified file delivery in both directions and checked a layer move, independent selections, cursor, anchored comment, reply and chat. In this cross-network test the document adapters used synthetic layer fixtures. The real Mac host test above separately verifies native Affinity file export and opening.

[0.1.0 cross-network run](https://github.com/luoboruodai/affinity-together/actions/runs/47298119372)　｜　[Earlier 0.3.1 interop run](https://github.com/luoboruodai/affinity-together/actions/runs/47285859612)　｜　[Earlier installer replay](https://github.com/luoboruodai/affinity-together/actions/runs/47287748376)
