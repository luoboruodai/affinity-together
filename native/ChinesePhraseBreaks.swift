// Chinese model scoring adapted from Google BudouX 0.10.5, Copyright Google LLC.
// Apache-2.0. See budoux/LICENSE and budoux/NOTICE.
import Foundation
import NaturalLanguage

enum ChinesePhraseBreaks {
  struct Model {
    let weights: [String: [String: Int]]
    let baseline: Int

    init?(url: URL?) {
      guard let url, let data = try? Data(contentsOf: url),
        let groups = try? JSONDecoder().decode([String: [String: Int]].self, from: data)
      else { return nil }
      weights = groups
      baseline = -groups.values.reduce(0) { $0 + $1.values.reduce(0, +) }
    }

    func offsets(in text: String) -> Set<Int> {
      var scalars: [String] = []
      var offsets: [Int] = []
      var sourceOffset = 0
      for scalar in text.unicodeScalars {
        if scalar.value != 0x200B {
          scalars.append(String(scalar))
          offsets.append(sourceOffset)
        }
        sourceOffset += scalar.utf16.count
      }
      guard scalars.count > 1 else { return [] }
      let clusters = Set(text.indices.map { $0.utf16Offset(in: text) })
      var result: Set<Int> = []
      for i in 1..<scalars.count where clusters.contains(offsets[i]) {
        var score = baseline
        for (group, start, length) in Self.features {
          let l = i + start, r = l + length
          if l >= 0, r <= scalars.count {
            let feature = scalars[l..<r].joined()
            score += 2 * (weights[group]?[feature] ?? 0)
          }
        }
        if score > 0 { result.insert(offsets[i]) }
      }
      return result
    }
    private static let features: [(String, Int, Int)] = [
      ("UW1",-3,1), ("UW2",-2,1), ("UW3",-1,1), ("UW4",0,1), ("UW5",1,1), ("UW6",2,1),
      ("BW1",-2,2), ("BW2",-1,2), ("BW3",0,2),
      ("TW1",-3,3), ("TW2",-2,3), ("TW3",-1,3), ("TW4",0,3)
    ]
  }

  private static func load(_ code: String) -> Model? {
    Model(url: Bundle.main.url(forResource: code, withExtension: "json", subdirectory: "budoux"))
  }
  private static let simplified = load("zh-hans")
  private static let traditional = load("zh-hant")

  static func utf16Offsets(in text: String) -> Set<Int> {
    let language = NLLanguageRecognizer.dominantLanguage(for: text)
    let preferTraditional = language == .traditionalChinese
      || (language != .simplifiedChinese && Locale.preferredLanguages.first?.hasPrefix("zh-Hant") == true)
    return (preferTraditional ? traditional : simplified)?.offsets(in: text) ?? []
  }
}
