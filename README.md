<div align="center">

# Affinity Together

**Real-time collaboration on the same canvas.**

Share a 10-character invite code to bring a partner into your Affinity canvas — move layers, pin comments, chat in context, or follow each other's point of view.

[English](README.md) · [简体中文](README.zh-CN.md) · [Download Latest](https://github.com/luoboruodai/affinity-together/releases/latest)

[![Release](https://img.shields.io/github/v/release/luoboruodai/affinity-together?label=Release&color=3B5A24)](https://github.com/luoboruodai/affinity-together/releases/latest)
![macOS](https://img.shields.io/badge/macOS-arm64-F5F2E9?labelColor=CDE098&color=CDE098&logo=apple&logoColor=1D332A)
![Windows](https://img.shields.io/badge/Windows-x64-F5F2E9?labelColor=F7D8CC&color=F7D8CC&logoColor=1D332A)
![Node](https://img.shields.io/badge/Node-%E2%89%A522-F5F2E9?labelColor=E4F0CC&color=E4F0CC&logoColor=1D332A)

<img src="docs/media/hero-showcase.png" alt="Affinity Together cream-and-sage interface preview" width="100%">

</div>

## ✨ What's new in 0.4.0

- **Fresh cream & sage design (macOS + Windows)**: unified warm cream surfaces, sage bubbles, coral emoji button, soft halo avatars, and WCAG-checked text contrast across the entire plugin UI.
- **Chat & comment craft**: consecutive messages from the same author group tightly without repeating name rows; reaction chips with counts (`mine` outline); `@mention` highlighting; inline "Reply…" binds to the composer without jumping away; unread dots clear as soon as read.
- **uispace-inspired emoji picker**: 355 curated emoji in 8 categories with search (including Chinese keywords) and arrow-key selection. Picks insert into your draft text instead of auto-sending.
- **Follow view & auto-align (macOS)**: one-click "Fit" based auto-alignment replaces manual two-corner clicking; follow a member's viewport zoom and pan, and step out of following as soon as you move the mouse yourself.
- **More reliable & CJK-friendly**: fixed system-proxy handling on Windows, Chinese filename compatibility (copies save with ASCII names so Affinity opens them reliably while the panel keeps the Chinese title), fewer false network-warning flashes, and text-width changes from missing font substitution no longer pause layer sync.
- **Version visibility**: reads and shares local Affinity versions and flags version differences between collaborators; rooms that opt in allow joining in "chat-only" mode when documents differ.

> **Public relay version note**: the hosted public room backend currently runs the 0.1.0 room protocol. Joining rooms, receiving document copies, layer position/visibility/name sync, comments and chat all work over the public relay. New 0.4.0 protocol fields — automatic chat-only fallback across different documents, peer `view`/`fonts` passthrough, and public asset endpoints — require an upgraded public relay (client code is ready and stays backwards-compatible with existing rooms).

## ⬇️ Download 0.4.0

| Platform | Recommended installer | Portable / unzip | Requirements |
| --- | --- | --- | --- |
| **macOS (Apple silicon, arm64)** | [Download .pkg](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-macOS-arm64.pkg) | [Download .zip](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-macOS-arm64.zip) | macOS 14 or newer |
| **Windows x64** | [Download Setup.exe](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-0.4.0-Windows-x64-Setup.exe) | [Download Portable.zip](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/Affinity-Together-0.4.0-Windows-x64-Portable.zip) | 64-bit Windows 10 / 11 |

Checksums are published in [`SHA256SUMS.txt`](https://github.com/luoboruodai/affinity-together/releases/download/v0.4.0/SHA256SUMS.txt). Official Node.js runtime (v24.23.0) is bundled — no separate Node install needed.

> **First-launch notes on unsigned builds**: we never fake signatures. macOS bundles use local ad-hoc signing without Apple notarization — open `.pkg` via **Right-click → Open** (or approve under *System Settings → Privacy & Security*), and use **Right-click → Open** on the app from the `.zip` if Gatekeeper prompts. Windows installers are unsigned; choose **More info → Run anyway** on SmartScreen.

## 🚀 Get started in 3 steps

1. **Prepare Affinity**: open Affinity (3.x, 3.3+ recommended) on both machines and enable **local MCP**, **script execution**, and **desktop file access** in Affinity settings.
2. **Host creates a room**: open a document with layers, click **创建房间 / Create room**, then click the 「＋」 circle next to member avatars to copy the 10-character room code (case-sensitive).
3. **Partner joins**: choose **加入房间 / Join room**, paste the code. Together downloads and verifies an editable copy of the host's document, opens it on the matching spread, and syncs subsequent supported edits, comments and chat. Use the top-right **跟随 / Follow** menu to calibrate canvas coordinates or follow a member's view.

The panel is a native companion floating near Affinity: on macOS it stays in front by default (menu bar offers a "follow Affinity only" toggle); on Windows use the pin option to keep it on top.

## 🖼️ Closer look

<table>
  <tr>
    <td width="50%" align="center"><img src="docs/media/panel-chat.png" alt="Chat tab with sage bubbles, reaction chips and mentions" width="340"></td>
    <td width="50%" align="center"><img src="docs/media/panel-comments.png" alt="Comments tab with inline reply and point picking" width="340"></td>
  </tr>
  <tr>
    <td align="center"><b>Chat</b> — grouped bubbles, reaction counts, live activity</td>
    <td align="center"><b>Comments</b> — layer badges, inline reply without jumps</td>
  </tr>
</table>

## 🤝 What you can do together

| A collaborator's action | What appears in your canvas |
| --- | --- |
| Move pointer, select layers | Named member cursor and member-colored selection boxes (independent selections) |
| Rename, toggle visibility, move supported top-level layers | Changes apply into each person's Affinity copy; linked comment pins follow elements |
| Post comments, chat, reply, react | Canvas comment pins and discussion cards, threaded in the panel, with five quick reaction emoji |
| Follow view (macOS) & auto-align | Follow a member's zoom; one-click calibration for cursors and pins |

**Sync scope**: creating a room transfers a full document copy, then real-time sync covers the supported changes above on the current spread. Text content, strokes, colors, rotation, scaling, layer add/remove/structure changes and new asset files are shared by re-creating a room with the latest document. Asset upload/download endpoints exist in the core layer, but the panel does not yet insert external assets into your project automatically. Linked assets and fonts may need separate installation. Up to 8 people per room, 64 MiB max shared document; leaving as host closes the room.

## 🛠️ Build & test from source

Requires Node.js ≥ 22 (Node 24 recommended) and an Apple silicon Mac.

```bash
npm test                 # protocol, room, asset & host contract tests (112 tests)
bash build.sh            # builds build/Affinity Together.app for Apple silicon
```

- macOS installer package: `bash packaging/macos/package.sh "build/Affinity Together.app" <output-dir>`
- Windows x64 builds and tests run on native Windows runners (`windows-release.yml` on GitHub Actions): `go test ./windows`, Inno Setup installer build, installed GUI smoke and uninstall checks.

## 📂 Repository layout

- `native/` — macOS native panel & canvas overlays (SwiftUI / AppKit / Accessibility / CGEvent)
- `windows/` — Windows x64 native panel & canvas overlays (Go standard library Win32 / GDI)
- `core/` — room protocol, client session, content-addressed asset transport (pure ESM JavaScript)
- `host/` — Affinity local MCP + SDK script bridge adapter (includes MIT adapter license)
- `relay/` — local HTTP and hosted Worker room relays
- `tests/` — protocol, host, asset and native tests

## Third-party components & licenses

This is an independent project and is not affiliated with Serif / Canva.

- **uispace emoji dataset** (`core/emoji-catalog.json`): from [uispace](https://github.com/zernonia/uispace), MIT License (`uispace-LICENSE.txt` bundled).
- **Affinity MCP adapter** (`host/affinity-mcp.cjs`): MIT License, see [`host/LICENSE.affinity-mcp`](host/LICENSE.affinity-mcp).
- **BudouX line-breaking model** (`native/budoux/`): Apache-2.0, see [`native/budoux/NOTICE`](native/budoux/NOTICE).
- **Node.js runtime**: official binaries bundled in installers, license included as `Node-LICENSE.txt`.
