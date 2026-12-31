package main

import (
	"unicode/utf16"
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

// insertIntoDraft inserts at the current caret or replaces the current selection
// via EM_REPLACESEL, then persists into p.drafts for the active draft key.
// It NEVER calls post() or bridge.send: picking an emoji only edits the draft.
func (p *panel) insertIntoDraft(text string) {
	if p == nil || text == "" {
		return
	}
	if p.drafts == nil {
		p.drafts = map[string]string{}
	}
	key := p.key()
	edit := p.controls[draftID]
	if edit == 0 {
		// No native editor available: append-only fallback matches Mac composer behavior.
		p.drafts[key] = p.drafts[key] + text
		return
	}

	ui32.NewProc("SetFocus").Call(edit)
	var start, end uint32
	send(edit, 0xB0, uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&end))) // EM_GETSEL
	before := getText(edit)
	send(edit, 0xC2, 1, addr(ptr(text))) // EM_REPLACESEL (fCanUndo = 1)

	// Re-pin caret immediately after the inserted text (clamped to actual length,
	// since EM_SETLIMITTEXT may truncate insertions).
	after := getText(edit)
	_, wantCaret := insertEmojiAtSelectionUTF16(before, int(start), int(end), text)
	maxCaret := len(utf16.Encode([]rune(after)))
	if wantCaret > maxCaret {
		wantCaret = maxCaret
	}
	if wantCaret < 0 {
		wantCaret = 0
	}
	send(edit, 0xB1, uintptr(wantCaret), uintptr(wantCaret)) // EM_SETSEL
	send(edit, 0xB7, 0, 0)                                   // EM_SCROLLCARET

	// Persist authoritative text even when EN_CHANGE is suppressed or cvs is nil.
	p.drafts[key] = after
	if p.controls[sendID] != 0 {
		enabled(p.controls[sendID], sendButtonEnabled(p.composerGate()))
	}
	invalidate(edit)
}
