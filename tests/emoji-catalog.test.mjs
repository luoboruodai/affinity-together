import test from "node:test";
import assert from "node:assert/strict";
import { emojiCategories, searchEmoji, insertEmoji } from "../core/emoji.mjs";

test("uispace emoji catalog loads 8 categories with rich emoji items", () => {
  const cats = emojiCategories();
  assert.equal(cats.length, 8);
  assert.ok(cats[0].items.length >= 50);
  for (const c of cats) {
    assert.ok(c.icon.length > 0);
    for (const it of c.items) assert.ok(it.emoji && it.name);
  }
});

test("searchEmoji matches English names and insertEmoji appends to draft without sending", () => {
  const hits = searchEmoji("heart");
  assert.ok(hits.some(h => h.emoji === "❤️"), "must find red heart for 'heart'");
  assert.deepEqual(searchEmoji(""), []);
  assert.equal(insertEmoji("今晚去", "🎉"), "今晚去🎉");
  assert.equal(insertEmoji("", "😀"), "😀");
});
