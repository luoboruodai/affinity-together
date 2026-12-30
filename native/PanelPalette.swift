import AppKit

enum PanelPalette {
  private static func rgb(_ hex: UInt32) -> NSColor {
    NSColor(srgbRed: CGFloat((hex >> 16) & 0xFF) / 255,
            green: CGFloat((hex >> 8) & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255, alpha: 1)
  }

  // Warm cream + sage + coral tokens (CONTRACT.md, fixed sRGB, never dynamic light/dark).
  static let canvas = rgb(0xF5F2E9)
  static let surface = rgb(0xFCFBF7)
  static let raised = rgb(0xECE9DF)
  static let hover = rgb(0xE4E1D5)
  static let hairline = rgb(0xD8D6CA)

  static let ink = rgb(0x1D332A)
  static let secondary = rgb(0x4B5C53)
  static let muted = rgb(0x5C6C63)

  static let accentFill = rgb(0xCDE098)
  static let accentText = rgb(0x3B5A24)
  static let chipMineFill = rgb(0xF1F5EA)

  static let coralFill = rgb(0xE8855A)
  static let coralSoft = rgb(0xF7E2D6)
  static let coralInk = rgb(0xA63A15)

  static let online = rgb(0x3E8E62)
  static let pastelHalos: [NSColor] = [
    rgb(0xDDF2E1), rgb(0xF4ECC8), rgb(0xE9E1F8), rgb(0xF6E0D4),
  ]

  // Backward-compatible token names (accent is text-safe accentText; fills use accentFill explicitly).
  static let background = canvas
  static let field = surface
  static let fieldEdge = hairline
  static let primary = ink
  static let accent = accentText
}
