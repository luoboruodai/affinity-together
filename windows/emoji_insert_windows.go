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
	if p.closed || p.leaving {
		return
	}
	menu, _, _ := ui32.NewProc("CreatePopupMenu").Call()
	defer ui32.NewProc("DestroyMenu").Call(menu)
	for i, e := range insertEmojis {
		flags := uintptr(0)
		if i > 0 && i%6 == 0 {
			flags = 0x20 // MF_MENUBARBREAK: start a new column
		}
		ui32.NewProc("AppendMenuW").Call(menu, flags, uintptr(i+1), addr(ptr(e)))
	}
	var pt uiPoint
	ui32.NewProc("GetCursorPos").Call(addr(&pt))
	trigger := p.controls[reactionID]
	var box uiRect
	ui32.NewProc("GetWindowRect").Call(trigger, addr(&box))
	choice, _, _ := ui32.NewProc("TrackPopupMenu").Call(menu, 0x120, signed(box.L), signed(box.T), 0, p.h, 0)
	if choice == 0 || int(choice) > len(insertEmojis) {
		return
	}
	p.insertIntoDraft(insertEmojis[choice-1])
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
