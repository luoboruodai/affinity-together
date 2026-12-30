package main

import (
	"unsafe"
)

// Emoji insertion menu (inserts into the draft at the caret; never auto-sends).
// Uses MF_MENUBARBREAK (0x20) to lay out a compact multi-column grid natively.
var insertEmojis = []string{
	"😀", "😂", "🥰", "😍", "😊", "😎",
	"🤔", "😅", "😭", "🥺", "😴", "😡",
	"👍", "👏", "🙏", "💪", "🤝", "👀",
	"❤️", "🧡", "💛", "💚", "💙", "💜",
	"🎉", "✨", "🔥", "💯", "✅", "⭐",
}

func (p *panel) insertEmojiMenu() {
	// uispace-style picker with search, category tabs, keyboard nav and preview.
	// insertEmojis remains the fallback catalog when the JSON resource is absent.
	p.openEmojiPicker()
}

func (p *panel) insertIntoDraft(text string) {
	edit := p.controls[draftID]
	if edit == 0 {
		return
	}
	ui32.NewProc("SetFocus").Call(edit)
	var start, end uint32
	send(edit, 0xB0, uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&end))) // EM_GETSEL
	startPos := start
	send(edit, 0xC2, 1, addr(ptr(text))) // EM_REPLACESEL (can undo)
	_ = startPos
	invalidate(edit)
}
