import AppKit
import SwiftUI

enum PanelGeometry {
  static let unit: CGFloat = 4
  static let surface: CGFloat = 12
  static let control = insetRadius(surface, by: unit)
  static let badge = insetRadius(control, by: unit)

  static func insetRadius(_ radius: CGFloat, by inset: CGFloat) -> CGFloat {
    max(unit, radius - inset)
  }

  static func path(_ rect: CGRect, radius: CGFloat) -> CGPath {
    RoundedRectangle(cornerRadius: radius, style: .continuous).path(in: rect).cgPath
  }
}

struct RoomFieldStyle: TextFieldStyle {
  func _body(configuration: TextField<Self._Label>) -> some View {
    RoomField(field: configuration)
  }

  private struct RoomField: View {
    let field: TextField<RoomFieldStyle._Label>
    @FocusState private var focused: Bool
    var body: some View {
      let shape = RoundedRectangle(cornerRadius: PanelGeometry.control, style: .continuous)
      field.textFieldStyle(.plain).focused($focused)
        .padding(.horizontal, 8).padding(.vertical, 4)
        .background(shape.fill(Color(nsColor: PanelPalette.field)))
        .overlay(shape.strokeBorder(focused ? Color.accentColor : Color(nsColor: PanelPalette.fieldEdge),
                                   lineWidth: focused ? 2 : 1).allowsHitTesting(false))
    }
  }
}
