import AppKit
import SwiftUI

struct EmojiItem: Identifiable, Hashable {
  let emoji: String
  let name: String
  var id: String { emoji }
}

struct EmojiCategory: Identifiable, Hashable {
  let id: String
  let label: String
  let icon: String
  let items: [EmojiItem]
}

enum EmojiCatalog {
  // Dataset adapted from uispace (@uispace/core/emoji-picker, MIT License, (c) 2026 zernonia).
  static let categories: [EmojiCategory] = load()

  private static let zhLabels: [String: String] = [
    "smileys": "笑脸", "people": "人物手势", "nature": "动物自然", "food": "美食饮品",
    "activity": "活动运动", "travel": "旅行交通", "objects": "物品生活", "symbols": "符号爱心",
    "recent": "最近使用", "results": "搜索结果",
  ]

  private static let zhKeywords: [(String, String)] = [
    ("心", "heart"), ("爱", "heart love"), ("笑", "smile grin laugh joy smiley"), ("哭", "cry sob tears"),
    ("生气", "angry mad rage"), ("怒", "angry"), ("赞", "thumbs up ok"), ("好", "ok thumbs"),
    ("狗", "dog puppy"), ("猫", "cat kitten"), ("兔", "rabbit bunny"), ("熊", "bear"),
    ("花", "flower blossom rose"), ("草", "plant herb leaf"), ("火", "fire flame lit"),
    ("水", "water drop"), ("雨", "rain umbrella cloud rain"), ("雪", "snow snowman"),
    ("吃", "apple burger food pizza cake"), ("喝", "coffee tea beer drink"),
    ("耶", "victory hand"), ("握", "handshake"), ("亲", "kiss"), ("眼", "eyes look"),
    ("家", "house home"), ("车", "car bus taxi"), ("星", "star sparkle"), ("太阳", "sun"),
    ("月亮", "moon"), ("生日", "birthday cake gift"), ("礼", "gift present"),
    ("对", "check checkmark"), ("叉", "cross x mark"), ("惊", "scream astonished wow"),
    ("累", "tired weary sleepy"), ("困", "sleepy sleeping tired"),
  ]

  private static func load() -> [EmojiCategory] {
    var urls: [URL] = []
    if let r = Bundle.main.resourceURL {
      urls.append(r.appendingPathComponent("core/emoji-catalog.json"))
    }
    if let u = Bundle.main.url(forResource: "emoji-catalog", withExtension: "json") { urls.append(u) }
    urls.append(URL(fileURLWithPath: FileManager.default.currentDirectoryPath + "/core/emoji-catalog.json"))
    for url in urls {
      guard let data = try? Data(contentsOf: url),
        let raw = (try? JSONSerialization.jsonObject(with: data)) as? [[String: Any]]
      else { continue }
      var out: [EmojiCategory] = []
      for c in raw {
        guard let id = c["id"] as? String, let label = c["label"] as? String,
          let icon = c["icon"] as? String, let items = c["items"] as? [[String]]
        else { continue }
        out.append(EmojiCategory(
          id: id, label: zhLabels[id] ?? label, icon: icon,
          items: items.compactMap { $0.count >= 2 ? EmojiItem(emoji: $0[0], name: $0[1]) : nil }))
      }
      if !out.isEmpty { return out }
    }
    return []
  }

  static func search(_ text: String, in categories: [EmojiCategory]) -> [EmojiItem] {
    let q = text.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if q.isEmpty { return [] }
    var terms = [q]
    for (zh, en) in zhKeywords where q.contains(zh) { terms.append(en) }
    var seen = Set<String>()
    var out: [EmojiItem] = []
    for cat in categories {
      for item in cat.items where !seen.contains(item.emoji) {
        let name = item.name.lowercased()
        let hit = terms.contains { term in
          term.isEmpty || name.contains(term) || item.emoji == term
        }
        if hit { seen.insert(item.emoji); out.append(item) }
      }
    }
    return out
  }
}

struct EmojiPickerView: View {
  let onPick: (String) -> Void
  let onReact: ((String) -> Void)?

  init(onPick: @escaping (String) -> Void, onReact: ((String) -> Void)? = nil) {
    self.onPick = onPick
    self.onReact = onReact
  }

  private let columns = Array(repeating: GridItem(.flexible(), spacing: 2), count: 8)
  private let recentKey = "TogetherRecentEmoji"
  private let quickReactions = ["👍", "❤️", "🎉", "👀", "✅"]
  private let accent = Color(nsColor: PanelPalette.accentText)
  private let accentFill = Color(nsColor: PanelPalette.accentFill)
  private let background = Color(nsColor: PanelPalette.surface)
  private let field = Color(nsColor: PanelPalette.raised)

  @Environment(\.panelSize) private var panelSize
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @State private var query = ""
  @State private var activeTab = "smileys"
  @State private var highlighted = 0
  @State private var hovered: EmojiItem?
  @State private var recent: [String] = UserDefaults.standard.stringArray(forKey: "TogetherRecentEmoji") ?? []
  @FocusState private var searchFocus: Bool
  @FocusState private var gridFocus: Bool

  private var isReactMode: Bool { onReact != nil }

  private var width: CGFloat { min(300, max(272, panelSize.width - 16)) }
  private var gridMaxHeight: CGFloat { min(200, max(148, panelSize.height - 320)) }

  private var recentItems: [EmojiItem] {
    recent.compactMap { sym in EmojiCatalog.categories.lazy.flatMap(\.items).first { $0.emoji == sym } }
  }

  private var sections: [EmojiCategory] {
    let all = EmojiCatalog.categories
    if query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
      var out: [EmojiCategory] = []
      if !recentItems.isEmpty {
        out.append(EmojiCategory(id: "recent", label: "最近使用", icon: "🕘", items: recentItems))
      }
      return out + all
    }
    return [EmojiCategory(id: "results", label: "搜索结果", icon: "🔍", items: EmojiCatalog.search(query, in: all))]
  }

  private var flatItems: [EmojiItem] { sections.flatMap(\.items) }

  var body: some View {
    VStack(spacing: 8) {
      searchBar
      if isReactMode { quickRow }
      ScrollViewReader { proxy in
        ScrollView {
          LazyVStack(alignment: .leading, spacing: 10) {
            ForEach(sections) { section in
              VStack(alignment: .leading, spacing: 4) {
                if !section.items.isEmpty || query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                  Text(section.label)
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(Color(nsColor: PanelPalette.secondary))
                    .padding(.leading, 4)
                }
                if section.items.isEmpty {
                  EmptyStateView(kind: .noResults, size: .row, icon: "search",
                                 title: "没有找到「\(query)」", description: "",
                                 primaryTitle: "清空搜索") { query = "" }
                    .padding(.horizontal, 4)
                    .frame(maxWidth: .infinity, minHeight: 112, alignment: .center)
                } else {
                  LazyVGrid(columns: columns, spacing: 2) {
                    ForEach(Array(section.items.enumerated()), id: \.element.id) { idx, item in
                      let globalIndex = flatItems.firstIndex(of: item) ?? idx
                      cell(item, index: globalIndex)
                    }
                  }
                }
              }
              .id(section.id)
            }
          }
          .padding(2)
        }
        .frame(minHeight: 112, maxHeight: gridMaxHeight)
        .focusable()
        .focusEffectDisabled()
        .focused($gridFocus)
        .onKeyPress(.upArrow) { moveHighlight(-8); return .handled }
        .onKeyPress(.downArrow) { moveHighlight(8); return .handled }
        .onKeyPress(.leftArrow) { moveHighlight(-1); return .handled }
        .onKeyPress(.rightArrow) { moveHighlight(1); return .handled }
        .onKeyPress(.return) {
          guard flatItems.indices.contains(highlighted) else { return .ignored }
          choose(flatItems[highlighted].emoji)
          return .handled
        }
        .onChange(of: query) { _, _ in
          highlighted = 0
          hovered = flatItems.first
          activeTab = query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? "smileys" : "results"
        }
        .onChange(of: activeTab) { _, tab in
          if sections.contains(where: { $0.id == tab }) {
            withAnimation(reduceMotion ? nil : .easeOut(duration: 0.16)) {
              proxy.scrollTo(tab, anchor: .top)
            }
          }
        }
      }

      Divider().overlay(Color(nsColor: PanelPalette.hairline))
      categoryBar

      if let current = hovered ?? flatItems.first {
        HStack(spacing: 8) {
          Text(current.emoji).font(.system(size: 19))
          Text(isReactMode ? "回应此表情" : "插入此表情")
            .font(.caption).foregroundStyle(Color(nsColor: PanelPalette.secondary)).lineLimit(1)
          Spacer(minLength: 0)
        }
        .padding(.horizontal, 10).frame(height: 28)
        .background(field, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(isReactMode ? "回应此表情" : "插入此表情")，\(current.name)")
      }
    }
    .padding(10)
    .frame(width: width)
    .background(background)
    .preferredColorScheme(.light)
    .environment(\.colorScheme, .light)
    .onAppear { searchFocus = true; hovered = flatItems.first }
  }

  private var quickRow: some View {
    HStack(spacing: 4) {
      ForEach(quickReactions, id: \.self) { symbol in
        Button { choose(symbol) } label: {
          Text(symbol).font(.system(size: 18))
            .frame(maxWidth: .infinity).frame(height: 32)
            .background(Color.clear, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(QuickReactionButtonStyle(fill: accentFill, border: accent))
        .accessibilityLabel("快捷回应 \(symbol)")
        .help("回应 \(symbol)")
      }
    }
    .padding(3)
    .background(field, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
  }

  private var searchBar: some View {
    HStack(spacing: 6) {
      KubaiIcon("search", size: 13, tint: Color(nsColor: PanelPalette.secondary))
      TextField(isReactMode ? "回应这条消息：搜索表情…" : "插入到输入框：搜索表情…", text: $query)
        .textFieldStyle(.plain).font(.system(size: 12))
        .foregroundStyle(Color(nsColor: PanelPalette.ink))
        .focused($searchFocus)
        .onSubmit {
          if let first = flatItems.first { choose(first.emoji) }
        }
        .onKeyPress(.downArrow) {
          searchFocus = false; gridFocus = true
          highlighted = min(highlighted, max(0, flatItems.count - 1))
          return .handled
        }
      if !query.isEmpty {
        Button { query = "" } label: {
          KubaiIcon("x", size: 12, tint: Color(nsColor: PanelPalette.secondary))
            .frame(width: 24, height: 24).contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityLabel("清空搜索")
      }
    }
    .padding(.leading, 8).padding(.trailing, query.isEmpty ? 8 : 2).frame(height: 32)
    .background(field, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
    .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(Color(nsColor: PanelPalette.fieldEdge), lineWidth: 1))
  }

  private func cell(_ item: EmojiItem, index: Int) -> some View {
    let isHighlighted = highlighted == index && gridFocus
    let isHovered = hovered?.emoji == item.emoji
    return Button { choose(item.emoji) } label: {
      Text(item.emoji).font(.system(size: 19))
        .frame(width: 28, height: 28)
        .background(
          isHighlighted || isHovered ? accentFill : Color.clear,
          in: RoundedRectangle(cornerRadius: 6, style: .continuous))
        .overlay(
          RoundedRectangle(cornerRadius: 6, style: .continuous)
            .stroke(isHighlighted ? accent : Color.clear, lineWidth: 1.5))
        .contentShape(Rectangle())
    }
    .buttonStyle(.plain)
    .onHover { inside in
      if inside { hovered = item; highlighted = index }
    }
    .accessibilityLabel("\(isReactMode ? "回应" : "插入")表情 \(item.name)")
  }

  private var categoryBar: some View {
    HStack(spacing: 2) {
      ForEach(EmojiCatalog.categories) { cat in
        Button {
          if query.isEmpty { activeTab = cat.id }
          else { query = ""; activeTab = cat.id }
        } label: {
          VStack(spacing: 3) {
            Text(cat.icon).font(.system(size: 14)).frame(maxWidth: .infinity)
            RoundedRectangle(cornerRadius: 1)
              .fill(activeTab == cat.id ? accent : Color.clear)
              .frame(width: 18, height: 2)
          }
        }
        .buttonStyle(.plain)
        .frame(minHeight: 24)
        .help(cat.label)
        .accessibilityLabel(cat.label)
      }
    }
    .padding(.top, 2)
  }

  private func moveHighlight(_ delta: Int) {
    guard !flatItems.isEmpty else { return }
    highlighted = max(0, min(flatItems.count - 1, highlighted + delta))
    hovered = flatItems[highlighted]
  }

  private func choose(_ emoji: String) {
    var next = [emoji] + recent.filter { $0 != emoji }
    if next.count > 16 { next = Array(next.prefix(16)) }
    recent = next
    UserDefaults.standard.set(next, forKey: recentKey)
    if let onReact { onReact(emoji) } else { onPick(emoji) }
  }
}

private struct QuickReactionButtonStyle: ButtonStyle {
  let fill: Color, border: Color
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  func makeBody(configuration: Configuration) -> some View {
    configuration.label
      .background(configuration.isPressed ? fill : Color.clear,
                  in: RoundedRectangle(cornerRadius: 8, style: .continuous))
      .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous)
        .stroke(configuration.isPressed ? border : Color.clear, lineWidth: 1))
      .scaleEffect(configuration.isPressed && !reduceMotion ? 0.94 : 1)
      .animation(.easeOut(duration: 0.12), value: configuration.isPressed)
  }
}
