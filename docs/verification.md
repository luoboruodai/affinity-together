# Release verification / 验收范围

**macOS.** Affinity 3.3.1 on Apple silicon. The canvas checks use an isolated document in Affinity. The room tests exercise matching independent documents, selection, movement, renaming, visibility and discussion. Comment preview placement is covered by a separate native regression.

**Windows.** The Windows build uses the same room and document protocol. The Windows runner uses a test host for automated installed-client checks. Testing against a licensed Windows Affinity installation and measuring end-to-end latency between separate sites require a separate interactive session.

**跨系统。** Mac 和 Windows 客户端共享 HTTPS 房间令牌。此前已在一台 Mac 上用原生 Mac 面板和 Wine 下的 Windows EXE 实测两个建房方向、图层评论回复和双向发言。Windows CI 的操作系统、安装器与应用均为 Windows 原生；宿主夹具覆盖的范围与 Windows 版 Affinity 实机验收分别记录。每次运行的详情见 [Windows workflow](https://github.com/luoboruodai/affinity-together/actions/workflows/windows-release.yml)。

### Mac canvas recording / Mac 画布实录

The recording shows a real Affinity spread, native comment windows and the system cursor at its sampled position. A separate local Session supplied the second collaborator. The cooperating panel occupied part of the display and is excluded from the recording. The test measured the spread and passed its rectangle to the same attachment method used after manual alignment. The recording covers pointer behavior after alignment.

在 0.3.1 录屏中，指针停在钉子外 5 pt。约 1.8 秒时首次展开，5.3 秒时已经收起，7.2 秒时再次展开，10.7 秒时点击卡片打开同一讨论。原生回归还覆盖跨过钉子与卡片之间的空隙，以及移开后收起。

[Download the canvas recording / 下载画布实录](https://github.com/luoboruodai/affinity-together/releases/download/v0.3.1/Affinity-Together-0.3.1-macOS-Canvas.mp4)

### Remote token compatibility / 异地令牌互通

The optional Windows release workflow check pairs an installed Mac client runtime with the installed Windows runtime on GitHub. Both use disposable in-memory layers and the public HTTPS service. Each platform creates a room and joins the other platform's room. The test checks replies, cursor position, selection and layer translation. Its evidence is in the workflow step log and the artifact's mac-windows-interop.txt file when the check runs. The Windows GUI and Affinity host coverage are described above.

可选跨网检查在 Mac 和 GitHub 的原生 Windows 机器之间运行。两个安装包里的协作核心使用一次性测试图层。两端依次担任房主和来宾，在公网中继上核对讨论与操作同步。


In the [0.3.1 cross-network run](https://github.com/luoboruodai/affinity-together/actions/runs/47285859612), the Mac and Windows installed runtimes exchanged room tokens, comments, replies, cursor coordinates, selection and a layer move. The [published-installer replay](https://github.com/luoboruodai/affinity-together/actions/runs/47287748376) verified the released EXE by digest and installed it on Windows build 26100. The panel recording contains 42 samples over 5.12 seconds. The separate test canvas contains 64 samples over 7.85 seconds, with the panel hidden. Both captures completed without missed samples.
