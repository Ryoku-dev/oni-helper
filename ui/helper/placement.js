// Where each Oni Helper surface goes, in output-local logical px
// (MOCK-SPEC.md §4). Every surface keeps `margin` from the output's edges.

var margin = 12;
var gap = 8;          // the pill and the window from the selection
var menuGap = 6;      // a menu from its trigger

function clamp(v, lo, hi) { return Math.max(lo, Math.min(v, hi)); }
function clampX(x, w, W, m) { return clamp(x, m, Math.max(m, W - w - m)); }
function clampY(y, h, H, m) { return clamp(y, m, Math.max(m, H - h - m)); }

// The selection's lines: the rectangle when known, else a 20 px line under
// the pointer, taller by anchor.reach: a desktop drag has no rectangle, so
// the host says how far up the selected lines may run
function lines(anchor) {
    if (anchor && anchor.rect && anchor.rect.w > 0 && anchor.rect.h > 0)
        return { top: anchor.rect.y, bottom: anchor.rect.y + anchor.rect.h, left: anchor.rect.x, right: anchor.rect.x + anchor.rect.w };
    var x = anchor ? anchor.x : 0, y = anchor ? anchor.y : 0;
    return { top: y - 10 - (anchor && anchor.reach || 0), bottom: y + 10, left: x, right: x };
}

// How far a box at y, h tall, runs over the selection's lines
function overlap(y, h, l) { return Math.max(0, Math.min(y + h, l.bottom) - Math.max(y, l.top)); }

// The pill: centred on the pointer-up x, under the last line; above the first
// line when there is no room below or the drag went up and to the left
function pill(anchor, w, h, W, H, s) {
    var m = margin * s, g = gap * s;
    var l = lines(anchor);
    var x = clampX(anchor.x - w / 2, w, W, m);
    var below = l.bottom + g;
    var above = l.top - g - h;
    var fitsBelow = below + h + m <= H;
    var y = (!fitsBelow || (anchor.up && above >= m)) ? above : below;
    return { x: x, y: clampY(y, h, H, m), above: y === above };
}

// A menu from its trigger's edge: below if it fits, else above, else on the
// side with more room, capped to it (the menu then scrolls). Its left edge
// lines up with `left` unless `right` is given (the × menu lines up its right).
function menu(trigger, left, right, w, h, W, H, s) {
    var m = margin * s, g = menuGap * s;
    var x = right !== undefined && right !== null ? right - w : left;
    x = clampX(x, w, W, m);
    var roomBelow = H - m - (trigger.y + trigger.height + g);
    var roomAbove = trigger.y - g - m;
    if (h <= roomBelow) return { x: x, y: trigger.y + trigger.height + g, h: h, edge: "bottom" };
    if (h <= roomAbove) return { x: x, y: trigger.y - g - h, h: h, edge: "top" };
    if (roomBelow >= roomAbove) return { x: x, y: trigger.y + trigger.height + g, h: Math.max(0, roomBelow), edge: "bottom" };
    var capped = Math.max(0, roomAbove);
    return { x: x, y: trigger.y - g - capped, h: capped, edge: "top" };
}

// A list beside a menu row: to the right, else to the left; top-aligned with
// the row less the menu's padding, then kept inside the output
function side(row, menuBox, w, h, W, H, s) {
    var m = margin * s, g = menuGap * s, pad = 6 * s;
    var right = menuBox.x + menuBox.width + g;
    var onRight = right + w + m <= W;
    var x = onRight ? right : menuBox.x - g - w;
    var cap = Math.min(h, H - 2 * m);
    return { x: clampX(x, w, W, m), y: clampY(row.y - pad, cap, H, m), h: cap, edge: onRight ? "right" : "left" };
}

// Prefer the opener's side. If there is too little room to read there,
// try the other side before covering any part of the selection.
function grow(left, top, w, h, W, H, anchor, s, minH) {
    var m = margin * s, g = gap * s;
    var l = lines(anchor);
    var x = clampX(left, w, W, m);
    var below = H - m - top;
    var aboveRoom = l.top - g - m;
    // Keep the opener's side of the selection whenever a usable viewport fits.
    var minimum = (minH || 300) * s;
    // Below the selection a window under nine tenths of the minimum leaves the
    // body a few lines high, so it goes above or takes the roomier side instead.
    if (top >= l.bottom && below >= Math.min(Math.round(minimum * 0.9), h))
        return { x: x, y: top, h: Math.min(below, h) };
    if (top < l.top && aboveRoom >= Math.min(minimum, h)) {
        var height = Math.min(h, aboveRoom);
        // From a composer above the selection, open where it was when it fits
        var y = top >= m && top + height <= l.top - g ? top : l.top - g - height;
        return { x: x, y: y, h: height };
    }
    var belowSel = H - m - (l.bottom + g);
    if (h <= belowSel) return { x: x, y: l.bottom + g, h: h };
    if (h <= aboveRoom) return { x: x, y: l.top - g - h, h: h };
    var room = Math.max(belowSel, aboveRoom);
    if (room >= minimum) {
        if (room === belowSel) return { x: x, y: l.bottom + g, h: room };
        return { x: x, y: m, h: room };
    }
    // Too little room on either side: take the roomier one down to the same
    // nine tenths floor as below the selection. Shorter, the header, quote and
    // buttons leave no room for the answer, so it keeps the clamp over the lines.
    if (room >= Math.round(minimum * 0.9)) {
        if (room === belowSel) return { x: x, y: l.bottom + g, h: room };
        return { x: x, y: m, h: room };
    }
    var capped = Math.min(h, H - 2 * m);
    return { x: x, y: clampY(top, capped, H, m), h: capped };
}

// Under the selection if it fits, else above if that fits, else whichever
// clamped spot covers fewer of its lines (under on a tie)
function roomier(under, over, h, H, m, l) {
    if (under + h + m <= H) return clampY(under, h, H, m);
    if (over >= m) return clampY(over, h, H, m);
    var u = clampY(under, h, H, m), o = clampY(over, h, H, m);
    return overlap(o, h, l) < overlap(u, h, l) ? o : u;
}

// An app's Ask in a window whose place is known lines up with its button, on
// the side of the window the button is on, and stays inside the window. Any
// other box, or one the window is too narrow for, is centred on the anchor.
function lineUp(anchor, w, W, m) {
    var r = anchor.rect, box = anchor.within;
    if (!r || !box || w > box.w) return clampX(anchor.x - w / 2, w, W, m);
    var x = r.x + r.w / 2 > box.x + box.w / 2 ? r.x + r.w - w : r.x;
    return clampX(clamp(x, box.x, box.x + box.w - w), w, W, m);
}

// The composer from the shortcut with nothing selected: centred on
// the pointer, its top 16 below it. Over a cut region (a rect with no
// selection) it sits centred under the region, else above it, else clamped
// over it.
function atPointer(anchor, w, h, W, H, s) {
    var m = margin * s;
    var x = lineUp(anchor, w, W, m);
    if (anchor.reach > 0 && !anchor.rect) {
        var l = lines(anchor);
        var under = l.bottom + gap * s, over = l.top - gap * s - h;
        return { x: x, y: roomier(under, over, h, H, m, l) };
    }
    if (anchor.rect && anchor.rect.w > 0 && anchor.rect.h > 0) {
        var below = anchor.rect.y + anchor.rect.h + gap * s;
        var above = anchor.rect.y - gap * s - h;
        return { x: x, y: roomier(below, above, h, H, m, lines(anchor)) };
    }
    return { x: x, y: clampY(anchor.y + 16 * s, h, H, m) };
}

// A dragged surface that ends past a margin comes back inside
function settle(x, y, w, h, W, H, s) {
    var m = margin * s;
    return { x: clampX(x, w, W, m), y: clampY(y, h, H, m) };
}

// The left edge of a box that changes its width: the edge nearer the anchor
// stays, so a window at a button does not walk away from it. One still where
// lineUp put it is lined up again: at its old width it may have been pushed in
function hold(x, w, next, anchor, W, s) {
    if (anchor && anchor.within && Math.abs(x - lineUp(anchor, w, W, margin * s)) < 1) return lineUp(anchor, next, W, margin * s);
    var toRight = anchor && Math.abs(x + w - anchor.x) < Math.abs(anchor.x - x);
    return clampX(toRight ? x + w - next : x, next, W, margin * s);
}

// A note about a choice made in a window: under it, else over it, else beside
// it, so its buttons stay free, else inside its foot; centred on it. Null without a window: the placard keeps
// its own place.
function note(box, w, h, W, H, s) {
    if (!box || !(box.width > 0)) return null;
    var m = margin * s, g = gap * s;
    var x = clampX(box.x + (box.width - w) / 2, w, W, m);
    var below = box.y + box.height + g;
    if (below + h + m <= H) return { x: x, y: below };
    var above = box.y - g - h;
    if (above >= m) return { x: x, y: above };
    var foot = clampY(box.y + box.height - h, h, H, m), right = box.x + box.width + g;
    if (right + w + m <= W) return { x: right, y: foot };
    if (box.x - g - w >= m) return { x: box.x - g - w, y: foot };
    return { x: x, y: clampY(box.y + box.height - g - h, h, H, m) };
}

if (typeof module !== "undefined")
    module.exports = { margin: margin, lines: lines, pill: pill, menu: menu, side: side, grow: grow, atPointer: atPointer, settle: settle, hold: hold, note: note };
