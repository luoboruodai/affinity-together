package main

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"sync"
	"unicode"
)

// BudouX phrase-break model, adapted from Google BudouX 0.10.5 (Apache-2.0).
// Weights are embedded verbatim from native/budoux/*.json so Windows.exe needs
// no extra runtime files and packaging scripts stay untouched.
// See native/budoux/LICENSE and native/budoux/NOTICE.

//go:embed parity_state_budoux_zh_hans.json
var parityBudouxHansJSON []byte

//go:embed parity_state_budoux_zh_hant.json
var parityBudouxHantJSON []byte

type budouxPhraseModel struct {
	weights  map[string]map[string]int
	baseline int
}

var (
	parityHansOnce sync.Once
	parityHantOnce sync.Once
	parityHansM    *budouxPhraseModel
	parityHantM    *budouxPhraseModel
)

func loadBudouxPhraseModel(raw []byte) *budouxPhraseModel {
	var groups map[string]map[string]int
	if err := json.Unmarshal(raw, &groups); err != nil || len(groups) == 0 {
		return nil
	}
	base := 0
	for _, g := range groups {
		for _, w := range g {
			base += w
		}
	}
	return &budouxPhraseModel{weights: groups, baseline: -base}
}

func budouxSimplifiedModel() *budouxPhraseModel {
	parityHansOnce.Do(func() { parityHansM = loadBudouxPhraseModel(parityBudouxHansJSON) })
	return parityHansM
}

func budouxTraditionalModel() *budouxPhraseModel {
	parityHantOnce.Do(func() { parityHantM = loadBudouxPhraseModel(parityBudouxHantJSON) })
	return parityHantM
}

type budouxFeature struct {
	group       string
	start, size int
}

var budouxFeatures = []budouxFeature{
	{"UW1", -3, 1}, {"UW2", -2, 1}, {"UW3", -1, 1}, {"UW4", 0, 1}, {"UW5", 1, 1}, {"UW6", 2, 1},
	{"BW1", -2, 2}, {"BW2", -1, 2}, {"BW3", 0, 2},
	{"TW1", -3, 3}, {"TW2", -2, 3}, {"TW3", -1, 3}, {"TW4", 0, 3},
}

func runeUTF16Len(r rune) int {
	if r > 0xffff {
		return 2
	}
	return 1
}

func textUTF16Len(s string) int {
	n := 0
	for _, r := range s {
		n += runeUTF16Len(r)
	}
	return n
}

func byteIndexToUTF16(s string, byteIdx int) int {
	if byteIdx <= 0 {
		return 0
	}
	if byteIdx > len(s) {
		byteIdx = len(s)
	}
	n := 0
	for _, r := range s[:byteIdx] {
		n += runeUTF16Len(r)
	}
	return n
}

func isExtenderRune(r rune) bool {
	return unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Mc, r) ||
		(r >= 0xfe00 && r <= 0xfe0f) || (r >= 0xe0100 && r <= 0xe01ef) ||
		(r >= 0x1f3fb && r <= 0x1f3ff) || r == 0x200d
}

func isRegionalIndicator(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }

// graphemeClusterStartUTF16 returns the set of UTF-16 offsets where extended
// grapheme clusters begin (equivalent to Swift String.indices cluster boundaries).
func graphemeClusterStartUTF16(s string) map[int]bool {
	set := map[int]bool{}
	u16 := 0
	prev := rune(0)
	riRun := 0
	first := true
	for _, r := range s {
		newCluster := true
		if first || prev == 0x200d || isExtenderRune(r) {
			newCluster = false
		}
		if isRegionalIndicator(r) && isRegionalIndicator(prev) && riRun%2 == 1 {
			newCluster = false
		}
		if newCluster {
			set[u16] = true
		}
		if isRegionalIndicator(r) {
			if isRegionalIndicator(prev) {
				riRun++
			} else {
				riRun = 1
			}
		} else {
			riRun = 0
		}
		u16 += runeUTF16Len(r)
		prev = r
		first = false
	}
	return set
}

// phraseBreakUTF16Offsets ports ChinesePhraseBreaks.Model.offsets(in:).
func phraseBreakUTF16Offsets(s string, preferTraditional bool) map[int]bool {
	m := budouxSimplifiedModel()
	if preferTraditional {
		m = budouxTraditionalModel()
	}
	out := map[int]bool{}
	if m == nil {
		return out
	}
	scalars := make([]string, 0, len(s))
	offsets := make([]int, 0, len(s))
	sourceOffset := 0
	for _, r := range s {
		if r != 0x200B {
			scalars = append(scalars, string(r))
			offsets = append(offsets, sourceOffset)
		}
		sourceOffset += runeUTF16Len(r)
	}
	if len(scalars) <= 1 {
		return out
	}
	clusters := graphemeClusterStartUTF16(s)
	for i := 1; i < len(scalars); i++ {
		if !clusters[offsets[i]] {
			continue
		}
		score := m.baseline
		for _, f := range budouxFeatures {
			l := i + f.start
			r := l + f.size
			if l >= 0 && r <= len(scalars) {
				feat := ""
				for _, piece := range scalars[l:r] {
					feat += piece
				}
				if g, ok := m.weights[f.group]; ok {
					score += 2 * g[feat]
				}
			}
		}
		if score > 0 {
			out[offsets[i]] = true
		}
	}
	return out
}

var (
	parityUnitGroupRE = regexp.MustCompile(`\d+(?:[.,]\d+)?[ \t\x{a0}\x{202f}]+(?:px|pt|rem|em|mm|cm|km|ms|kg|s|%|°C)`)
	parityDashGroupRE = regexp.MustCompile(`[—–]{1,2}[ \t\x{a0}\x{202f}]+[\p{L}\p{N}_-]+`)
)

func isASCIIDigitOrDot(b byte) bool {
	return b == '.' || (b >= '0' && b <= '9')
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// protectedConnectedGroupOffsets ports Typography.swift connectedGroups interior protection.
func protectedConnectedGroupOffsets(s string) map[int]bool {
	protected := map[int]bool{}
	markRange := func(bs, be int) {
		start := byteIndexToUTF16(s, bs)
		end := byteIndexToUTF16(s, be)
		for off := start + 1; off < end; off++ {
			protected[off] = true
		}
	}
	for _, loc := range parityUnitGroupRE.FindAllStringIndex(s, -1) {
		bs, be := loc[0], loc[1]
		// Guard (?<![0-9.]) on the preceding byte and (?![A-Za-z]) on the following byte.
		if bs > 0 && isASCIIDigitOrDot(s[bs-1]) {
			continue
		}
		if be < len(s) && isASCIILetter(s[be]) {
			continue
		}
		markRange(bs, be)
	}
	for _, loc := range parityDashGroupRE.FindAllStringIndex(s, -1) {
		markRange(loc[0], loc[1])
	}
	return protected
}

func isHanRune(r rune) bool {
	return (r >= 0x3400 && r <= 0x9fff) || (r >= 0x20000 && r <= 0x323af) || (r >= 0xf900 && r <= 0xfaff)
}

func runeAtUTF16Index(s string, index int) (before, after rune, ok bool) {
	u16 := 0
	prev := rune(0)
	hasPrev := false
	for _, r := range s {
		if u16 == index {
			return prev, r, hasPrev
		}
		u16 += runeUTF16Len(r)
		prev = r
		hasPrev = true
	}
	return 0, 0, false
}

// headingLineBreakAllowed ports Typography.swift LineBreaks.shouldBreakLineByWordBeforeCharacterAt.
func headingLineBreakAllowed(s string, utf16Index int, allowed map[int]bool, protected map[int]bool) bool {
	total := textUTF16Len(s)
	if utf16Index <= 0 || utf16Index >= total {
		return true
	}
	if protected[utf16Index] {
		return false
	}
	before, after, ok := runeAtUTF16Index(s, utf16Index)
	if !ok {
		return true
	}
	if !isHanRune(before) && !isHanRune(after) {
		return true
	}
	if unicode.IsSpace(before) || unicode.IsSpace(after) {
		return true
	}
	return allowed[utf16Index]
}

// phraseBreakOffsets computes allowed UTF-16 break offsets for Chinese headings.
func phraseBreakOffsets(s string) map[int]bool {
	return phraseBreakUTF16Offsets(s, false)
}

// splitPhraseWrapTokens splits text at phrase-safe boundaries while preserving
// exact source bytes (drops U+200B only if caller pre-stripped it; never strips here).
func splitPhraseWrapTokens(s string) []string {
	if s == "" {
		return nil
	}
	allowed := phraseBreakOffsets(s)
	protected := protectedConnectedGroupOffsets(s)
	out := []string{}
	startByte := 0
	runes := []rune(s)
	byteOffsets := make([]int, 0, len(runes)+1)
	bp := 0
	for _, r := range runes {
		byteOffsets = append(byteOffsets, bp)
		bp += utf8RuneLen(r)
	}
	byteOffsets = append(byteOffsets, len(s))
	for i := 0; i < len(runes); i++ {
		boundaryByte := byteOffsets[i+1]
		boundaryU16 := byteIndexToUTF16(s, boundaryByte)
		// Attach trailing spaces like splitWrapTokens so words don't start with spaces.
		if i+1 < len(runes) && (unicode.IsSpace(runes[i+1]) || (isASCIIWordRune(runes[i]) && isASCIIWordRune(runes[i+1]))) {
			continue
		}
		if boundaryByte == len(s) || (headingLineBreakAllowed(s, boundaryU16, allowed, protected) && boundaryByte > startByte) {
			out = append(out, s[startByte:boundaryByte])
			startByte = boundaryByte
		}
	}
	if startByte < len(s) {
		out = append(out, s[startByte:])
	}
	return out
}

func utf8RuneLen(r rune) int {
	switch {
	case r < 0x80:
		return 1
	case r < 0x800:
		return 2
	case r < 0x10000:
		return 3
	default:
		return 4
	}
}
