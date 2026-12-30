// Shared emoji catalog helpers (dataset adapted from uispace @uispace/core/emoji-picker, MIT License).
import { readFileSync } from "node:fs";

let cachedCategories = null;

export function emojiCategories() {
  if (cachedCategories) return cachedCategories;
  const raw = JSON.parse(readFileSync(new URL("./emoji-catalog.json", import.meta.url), "utf8"));
  cachedCategories = raw.map(cat => ({
    id: cat.id,
    label: cat.label,
    icon: cat.icon,
    items: cat.items.map(([emoji, name]) => ({ emoji, name })),
  }));
  return cachedCategories;
}

export function searchEmoji(query, limit = 64) {
  const q = String(query || "").trim().toLowerCase();
  if (!q) return [];
  const out = [];
  const seen = new Set();
  for (const cat of emojiCategories()) {
    for (const item of cat.items) {
      if (seen.has(item.emoji)) continue;
      if (item.name.toLowerCase().includes(q) || item.emoji === q) {
        seen.add(item.emoji);
        out.push(item);
        if (out.length >= limit) return out;
      }
    }
  }
  return out;
}

// Append an emoji to a draft string (never sends directly; the user controls sending).
export function insertEmoji(draft, emoji) {
  return String(draft ?? "") + String(emoji ?? "");
}
