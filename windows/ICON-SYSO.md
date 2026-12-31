# Windows exe 图标资源嵌入（`icon_windows_amd64.syso`）

## 作用与接线方式

- `icon_windows_amd64.syso` 是 COFF 资源目标文件，包含 `RT_GROUP_ICON`（ID=1，7 个尺寸组）与 7 个 `RT_ICON`（PNG 压缩格式，16/24/32/48/64/128/256，32bpp）。
- 资源 ID 由 `icon.rc` 中的 `1 ICON "assets/icon.ico"` 声明并经 windres 编译分配（当前组 ID=1，7 个 `RT_ICON` ID 实测为 1–7）；代码树中**没有 `ICON_IDS` 常量表**，不要假定源码存在该表。
- Go 链接器在 `GOOS=windows GOARCH=amd64 go build` 时会自动链接当前包目录下的 `icon_windows_amd64.syso`，无需修改 `windows/build.mjs` 或 `installer.iss`。
- 文件名带 `_windows_amd64` 后缀，macOS / 非 amd64 构建与 `go test ./windows` 不会加载它。
- 嵌入后 `Together.exe` 自身携带图标资源，`installer.iss` 的 `UninstallDisplayIcon={app}\Together.exe`、开始菜单快捷方式与任务栏均直接解析 exe 内嵌图标，不再依赖目录旁的 `icon.ico`。

## 离线、可复现、零新增依赖的生成方式

本机已安装 mingw-w64 自带的 GNU `windres`（实测版本 `GNU windres (GNU Binutils) 2.47.20260726`，位于 `/opt/homebrew/bin/x86_64-w64-mingw32-windres`），不依赖 Go 第三方模块或网络下载。

每次 `assets/icon.ico` 更新后，在 `windows/` 目录执行（当前 B 款已按此流程重建）：

```bash
cd /Users/user/Documents/ChatGPT/affinity远程协同创作插件/private/hotbox/src/windows
/opt/homebrew/bin/x86_64-w64-mingw32-windres -O coff --target=x86_64-w64-mingw32 icon.rc -o icon_windows_amd64.syso
```

- 输入：`icon.rc`（内容仅一行有效指令 `1 ICON "assets/icon.ico"`，无 `#include`、无需 mingw include 路径）。
- 确定性验证：对同一输入 ICO 连续运行两次 windres，输出 COFF 字节完全一致（此前已实测验证；当前 B 款 `.syso` 即由上述命令产出）。

## 当前状态（诚实边界）

- **已完成 B 款生成与 `.syso` 重建**：主控已运行默认 B 款的 `swift tools/make-app-icon.swift` 产出 PNG / ICNS / ICO 三件套，并用上述 windres 命令重建了 `windows/icon_windows_amd64.syso`（不再是早期 A 款）。主控已通过 PE 回读校验（`RT_GROUP_ICON`=1、`RT_ICON`=7 且各尺寸 PNG 字节与当前 ICO 条目一致）。
- 2026-12-31 07:40 由 S1 现场用 `shasum -a 256` 实测的最新哈希与字节数如下（后续若再重生成，以现场重算哈希为准）：
  - `native/AppIcon-1024.png`：653766 B，SHA-256 `d33ec4b07f6acc0d2fbf2f801219eb5eb8c5073eed55bc1ba645a27baa715fa3`
  - `native/AppIcon.icns`：1124199 B，SHA-256 `b825d8c03eae5058fe3a99e4a21358a6ef34244bee23f744e88acf6d8076162b`
  - `windows/assets/icon.ico`：74760 B（7 项），SHA-256 `75332d1b4b1f09589b12fc92291f35cfed9425826a09b43bce80e9578747a965`
  - `windows/icon_windows_amd64.syso`：75386 B，SHA-256 `40a6f95b0a7872456b64fbfb6d1495a1058df84633d6b5d8999477999190eeff`
- 尚未在本机完成的项：Windows 原生资源管理器/开始菜单/卸载图标的真机目视确认（仍属 Windows 或 CI 环境验证范围）。

## 交叉编译与 PE 资源回读验收（临时文件放 mktemp，测完删净）

```bash
TMPD=$(mktemp -d)
cd /Users/user/Documents/ChatGPT/affinity远程协同创作插件/private/hotbox/src/windows
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 GO111MODULE=off \
  go build -trimpath -ldflags "-H windowsgui -s -w" -o "$TMPD/Together.exe" .
python3 - "$TMPD/Together.exe" assets/icon.ico <<'PY'
import sys, struct, pathlib
data = pathlib.Path(sys.argv[1]).read_bytes()
ico = pathlib.Path(sys.argv[2]).read_bytes()
e_lfanew = struct.unpack_from('<I', data, 0x3c)[0]
coff = e_lfanew + 4
nsec = struct.unpack_from('<H', data, coff + 2)[0]
optsz = struct.unpack_from('<H', data, coff + 16)[0]
opt = coff + 20
magic = struct.unpack_from('<H', data, opt)[0]
dd = opt + (112 if magic == 0x20b else 96)
rva_sz = struct.unpack_from('<II', data, dd + 16)
sec_off = opt + optsz
va = rptr = None
for i in range(nsec):
    o = sec_off + 40 * i
    if data[o:o+8].rstrip(b'\0') == b'.rsrc':
        vsz, va, rsz, rptr = struct.unpack_from('<IIII', data, o + 8)
assert va is not None, 'missing .rsrc section'
def r2o(r): return rptr + (r - va)
def walk(base, path, out):
    off = r2o(rva_sz[0] + base)
    _, _, _, _, nn, ni = struct.unpack_from('<IIHHHH', data, off)
    for i in range(nn + ni):
        nm, val = struct.unpack_from('<II', data, off + 16 + 8 * i)
        key = nm & 0xffff
        if val & 0x80000000:
            walk(val & 0x7fffffff, path + [key], out)
        else:
            doff = r2o(rva_sz[0] + val)
            drva, dsz, cp, _ = struct.unpack_from('<IIII', data, doff)
            out.append((path + [key], r2o(drva), dsz))
found = []; walk(0, [], found)
icons = [x for x in found if x[0][0] == 3]     # RT_ICON = 3
groups = [x for x in found if x[0][0] == 14]   # RT_GROUP_ICON = 14
assert len(icons) == 7 and len(groups) == 1
gp, goff, gsz = groups[0]
gb = data[goff:goff+gsz]
assert struct.unpack('<HHH', gb[:6]) == (0, 1, 7)
by_id = {e[0][1]: (e[1], e[2]) for e in icons}
for i in range(7):
    w, h, cc, r, planes, bpp, sz, nid = struct.unpack_from('<BBBBHHIH', gb, 6 + 14 * i)
    iw, ih = struct.unpack_from('<BB', ico, 6 + 16 * i)
    isz, ioff = struct.unpack_from('<II', ico, 6 + 16 * i + 8)
    assert (w, h, cc, r, planes, bpp) == (iw, ih, 0, 0, 1, 32)
    bo, bsz = by_id[nid]
    assert sz == isz and bsz == isz and data[bo:bo+bsz] == ico[ioff:ioff+isz]
print('PE RT_GROUP_ICON & RT_ICON verification PASSED')
PY
rm -rf "$TMPD"
```

注意：Windows 资源管理器 / 任务栏的实际显示效果仍需在 Windows 原生环境（或 CI）最终目视确认，macOS 上已验证的是 PE 二进制资源节结构与字节一致性。
