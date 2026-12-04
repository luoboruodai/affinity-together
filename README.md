<div align="center">

# Affinity Together

Bring a collaborator into the Affinity document you’re editing with a ten-character room code.

[English](README.md)　｜　[简体中文](README.zh-CN.md)　｜　[Download 0.1.0](https://github.com/luoboruodai/affinity-together/releases/tag/v0.1.0)

![Named collaborators and a comment on an Affinity canvas](docs/media/comment-preview.png)

</div>

## Quick start

| Platform | Installer |
| --- | --- |
| macOS 14+, Apple silicon | [Download the Mac package](https://github.com/luoboruodai/affinity-together/releases/download/v0.1.0/Affinity-Together-macOS-arm64.pkg) |
| Windows x64 | [Download Windows Setup](https://github.com/luoboruodai/affinity-together/releases/download/v0.1.0/Affinity-Together-0.1.0-Windows-x64-Setup.exe) |

1. Open Affinity and enable its local MCP service, script execution and Desktop file access. Launch Together on both computers. Its panel uses Chinese labels.
2. **Host**　Open a layered document, choose **创建房间** and click **＋** to copy the code. Creating a room shares an editable copy of the current document, including unsaved work. The original stays open.
3. **Guest**　Choose **加入房间** and paste the case-sensitive code. Together downloads the document, verifies it and opens a separate copy in Affinity. The copy stays in **Desktop → Affinity Together**.
4. Choose **对齐画布** on each computer and mark opposite corners of the visible spread. Repeat after panning or zooming. Point near a comment pin for a preview, or click it to open the discussion.

Either platform can host. Both connect to the built-in HTTPS service. The room supports up to eight people, with a 64 MiB limit on the initial document. The Mac installer installs into the current user’s Applications folder. Both installers include Node. The Mac app has an ad-hoc signature and the package is unnotarized. Windows Setup is unsigned.

## On the canvas

| When someone… | You see… |
| --- | --- |
| Points or selects | Their name next to the cursor and a layer outline in their color. Your own selection stays independent. |
| Edits a supported layer | Renames, visibility changes and moves of supported top-level objects arrive in your local document. |
| Leaves feedback | Anchored comments that follow a moved layer, room chat, threaded replies and emoji reactions. |

Together runs in a native companion panel beside Affinity. The initial transfer includes the entire document file. Live synchronization covers the current spread and the edits listed above. Text-content changes, brush strokes, color, rotation, scaling and layer structure currently require a new room to share a fresh copy. External fonts and linked assets may need to be installed separately.

The room service holds the shared file, synchronized layer state and discussion. Give the code only to people who should receive the document. Leaving as host closes the room. A guest can retain the copy they already downloaded.

## Build and verification

Run `npm test` with Node.js 22 or later. Build on an Apple silicon Mac with `TOGETHER_NODE_DIST=/path/to/node-distribution bash build.sh`. Windows Setup is built and exercised on a native GitHub Actions runner.

[Mac panel and canvas recordings](docs/verification.md#macos)　｜　[Windows panel and canvas recordings](docs/verification.md#windows)　｜　[Windows workflow](.github/workflows/windows-release.yml)　｜　[Host adapter](host/README.md)　｜　[Room service](relay/README.md)　｜　[Sample document](examples/会合.svg)

Independent project. See the [Affinity MCP adapter license](host/LICENSE.affinity-mcp) and [BudouX notices](native/budoux/NOTICE).
