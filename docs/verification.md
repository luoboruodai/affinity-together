# Release verification / 验收范围

**macOS.** Affinity 3.3.1 on Apple silicon. The canvas checks use an isolated document in Affinity. The room tests exercise matching independent documents, selection, movement, renaming, visibility and discussion. Comment preview placement is covered by a separate native regression.

**Windows.** The Windows build uses the same room and document protocol. The Windows runner uses a test host for automated installed-client checks. Testing against a licensed Windows Affinity installation and measuring end-to-end latency between separate sites require a separate interactive session.

**跨系统。** Mac 和 Windows 客户端共享 HTTPS 房间令牌。此前已在一台 Mac 上用原生 Mac 面板和 Wine 下的 Windows EXE 实测两个建房方向、图层评论回复和双向发言。Windows CI 的操作系统、安装器与应用均为 Windows 原生；宿主夹具覆盖的范围与 Windows 版 Affinity 实机验收分别记录。每次运行的详情见 [Windows workflow](https://github.com/luoboruodai/affinity-together/actions/workflows/windows-release.yml)。
