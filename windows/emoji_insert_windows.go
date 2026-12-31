package main

import (
	"unsafe"
)

// insertEmojis is the fallback catalog when emoji-catalog.json is unavailable.
var insertEmojis = []string{
	"😀", "😂", "🥰", "😍", "😊", "😎",
	"🤔", "😅", "😭", "🥺", "😴", "😡",
	"👍", "👏", "🙏", "💪", "🤝", "👀",
	"❤️", "🧡", "💛", "💚", "💙", "💜",
	"🎉", "✨", "🔥", "💯", "✅", "⭐",
}

func (p *panel) insertEmojiMenu() { p.openEmojiPicker() }

func (p *panel) insertIntoDraft(text string) {
	edit := p.controls[draftID]
	if edit == 0 {
		return
	}
	ui32.NewProc("SetFocus").Call(edit)
	var start, end uint32
	send(edit, 0xB0, uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&end))) // EM_GETSEL
	send(edit, 0xC2, 1, addr(ptr(text)))                                             // EM_REPLACESEL
	invalidate(edit)
}
