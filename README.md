# Affinity Together

[中文说明](README.zh-CN.md) · [Releases](https://github.com/luoboruodai/affinity-together/releases)

Work on matching copies of an Affinity document with up to eight people. Share a room token to see where collaborators are pointing, which layers they selected, and what they changed. A comment stays attached to its layer as it moves.

![Two collaborators reviewing a layer on the Affinity canvas](docs/media/comment-preview.png)

[Watch the 12-second Mac canvas recording](https://github.com/luoboruodai/affinity-together/releases/download/v0.3.1/Affinity-Together-0.3.1-macOS-Canvas.mp4) · [Windows build and install checks](https://github.com/luoboruodai/affinity-together/actions/workflows/windows-release.yml)

Windows recordings from the installed EXE　[Native collaboration panel](https://github.com/luoboruodai/affinity-together/releases/download/v0.3.1/Affinity-Together-0.3.1-Windows-Panel.mp4) · [Canvas in the synthetic host](https://github.com/luoboruodai/affinity-together/releases/download/v0.3.1/Affinity-Together-0.3.1-Windows-Test-Canvas.mp4)

## Install

| Platform | Installer |
| --- | --- |
| macOS 14 or later, Apple silicon | [Download the macOS package](https://github.com/luoboruodai/affinity-together/releases/latest/download/Affinity-Together-macOS-arm64.pkg) |
| Windows x64 | [Download the Windows setup](https://github.com/luoboruodai/affinity-together/releases/download/v0.3.1/Affinity-Together-0.3.1-Windows-x64-Setup.exe) |

Both installers include the runtime. The Mac package installs to the current user's Applications folder. The Mac app is ad-hoc signed and the package is unnotarized. The Windows installer is unsigned. Release assets include SHA-256 checksums.

## Start a session

1. Open a separate copy of the same document on each computer and select the same spread. The [two-layer sample](examples/会合.svg) works for a first session.
2. Enable the local Model Context Protocol service and script execution in Affinity settings. Launch Together and enter a name.
3. On either computer choose **Create room**, then use **＋** to copy the token. On the other choose **Join room** and paste it. Both clients make outbound HTTPS connections to the included room service.
4. Align the overlay to two opposite corners of the visible spread on each display. Repeat after panning or zooming. Hover near a comment pin to read it, then click to open the thread. The interface uses Chinese labels.

## What syncs

| Feature | Behavior |
| --- | --- |
| Presence | Named cursors, per-member selection outlines and recent layer actions. Each person's native selection stays independent. |
| Edits | Rename, visibility and translation of supported top-level elements. Moving a layer updates its remote outline and comment anchor. |
| Discussion | Room chat, anchored comments, replies and emoji reactions. |
| Document protection | A spread and layer baseline check on join. Incompatible changes pause writes on the affected client. |

Together runs as a native companion window beside Affinity. Keep the working documents on each computer and save them separately. The room service receives synchronized layer properties, presence and discussion. Anyone with a valid token can participate. The host ends the room when leaving. Text-content edits, painting, color, rotation, scaling and structural edits remain outside this release's synchronization scope.

## Build and test

Use Node.js 22 or later for the shared protocol tests. The desktop app discovers Affinity on the local loopback interface.

```sh
npm test
# Mac command line tools and an extracted official macOS arm64 Node distribution
TOGETHER_NODE_DIST=/path/to/node-distribution bash build.sh
```

The [Windows workflow](.github/workflows/windows-release.yml) builds and exercises the per-user installer on a native Windows runner. The [Mac packaging script](packaging/macos/package.sh) produces the macOS installer. Details about the [host adapter](host/README.md), [room service](relay/README.md), and [release verification](docs/verification.md) are in the repository.

Independent project. Third-party components retain their respective licenses, including the [Affinity MCP adapter](host/LICENSE.affinity-mcp) and [BudouX models](native/budoux/NOTICE).
