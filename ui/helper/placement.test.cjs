const test = require('node:test');
const assert = require('node:assert/strict');
const P = require('./placement.js');

const W = 1280, H = 800;

test('the pill sits under the last line, centred on the pointer-up point', () => {
    const at = P.pill({ x: 400, y: 300, rect: { x: 200, y: 280, w: 400, h: 40 } }, 240, 40, W, H, 1);
    assert.deepEqual([at.x, at.y, at.above], [280, 328, false]);
});

test('the pill goes above when there is no room below or the drag went up', () => {
    const low = P.pill({ x: 400, y: 770, rect: { x: 200, y: 750, w: 400, h: 30 } }, 240, 40, W, H, 1);
    assert.equal(low.y, 750 - 8 - 40);
    assert.equal(low.above, true);
    const up = P.pill({ x: 400, y: 300, up: true, rect: { x: 200, y: 280, w: 400, h: 40 } }, 240, 40, W, H, 1);
    assert.equal(up.y, 280 - 8 - 40);
});

test('the pill stays inside the margins', () => {
    const at = P.pill({ x: 5, y: 300 }, 240, 40, W, H, 1);
    assert.equal(at.x, 12);
    const right = P.pill({ x: 1279, y: 300 }, 240, 40, W, H, 1);
    assert.equal(right.x, W - 240 - 12);
});

test('a menu unfolds below, else above, else capped to the roomier side', () => {
    const t = { x: 100, y: 100, width: 32, height: 40 };
    assert.deepEqual(P.menu(t, 90, null, 292, 384, W, H, 1), { x: 90, y: 146, h: 384, edge: "bottom" });
    const low = { x: 100, y: 600, width: 32, height: 40 };
    assert.deepEqual(P.menu(low, 90, null, 292, 384, W, H, 1), { x: 90, y: 600 - 6 - 384, h: 384, edge: "top" });
    const mid = { x: 100, y: 380, width: 32, height: 40 };
    const capped = P.menu(mid, 90, null, 292, 600, W, H, 1);
    assert.equal(capped.edge, "bottom");
    assert.equal(capped.h, H - 12 - (380 + 40 + 6));
});

test('the × menu lines its right edge up with the pill', () => {
    const t = { x: 300, y: 100, width: 32, height: 40 };
    assert.equal(P.menu(t, 100, 340, 300, 212, W, H, 1).x, 40);
});

test('a list opens right of its row, else left', () => {
    const menuBox = { x: 100, y: 100, width: 292, height: 384 };
    assert.equal(P.side({ y: 200 }, menuBox, 248, 300, W, H, 1).edge, "right");
    const far = { x: 900, y: 100, width: 292, height: 384 };
    const left = P.side({ y: 200 }, far, 248, 300, W, H, 1);
    assert.deepEqual([left.edge, left.x], ["left", 900 - 6 - 248]);
});

test('a window keeps its top under the selection, else goes above, else caps its height', () => {
    const anchor = { x: 400, y: 300, rect: { x: 200, y: 280, w: 400, h: 40 } };
    assert.deepEqual(P.grow(280, 328, 460, 400, W, H, anchor, 1, 300), { x: 280, y: 328, h: 400 });
    const lowAnchor = { x: 400, y: 600, rect: { x: 200, y: 580, w: 400, h: 40 } };
    assert.deepEqual(P.grow(280, 628, 460, 400, W, H, lowAnchor, 1, 300), { x: 280, y: 580 - 8 - 400, h: 400 });
    const midAnchor = { x: 400, y: 400, rect: { x: 200, y: 380, w: 400, h: 40 } };
    const capped = P.grow(280, 428, 460, 560, W, H, midAnchor, 1, 300);
    assert.deepEqual(capped, { x: 280, y: 428, h: H - 12 - 428 });
});

test('a window too tall for either side takes the roomier one, and covers the lines only on a tiny screen', () => {
    // 270 px (nine tenths of 300) below still leaves the answer readable
    const near = { x: 400, y: 400, rect: { x: 200, y: 200, w: 400, h: 310 } };
    assert.deepEqual(P.grow(280, 518, 460, 560, W, H, near, 1, 300), { x: 280, y: 518, h: 270 });
    // 180 px is all header, quote and buttons: keep the full window over the lines
    const anchor = { x: 400, y: 400, rect: { x: 200, y: 200, w: 400, h: 400 } };
    assert.deepEqual(P.grow(280, 608, 460, 560, W, H, anchor, 1, 300), { x: 280, y: 228, h: 560 });
    const tiny = P.grow(280, 308, 460, 560, W, 400, { x: 400, y: 150, rect: { x: 200, y: 100, w: 400, h: 200 } }, 1, 300);
    assert.equal(tiny.y, 400 - 12 - tiny.h);
});

test('the answer stays on the same side as its opener when the body can scroll', () => {
    const low = { x: 400, y: 455 };
    assert.deepEqual(P.grow(280, 473, 460, 400, W, H, low, 1, 300), { x: 280, y: 473, h: 315 });
    const up = { x: 400, y: 360, up: true };
    assert.deepEqual(P.grow(280, 300, 460, 400, W, H, up, 1, 300), { x: 280, y: 12, h: 330 });
});

test('an answer opened from a composer under the selection stays near that composer', () => {
    // 298 px below the composer is short of 300 but readable; jumping above the
    // selection put the answer 350 px from where the person was looking
    const anchor = { x: 400, y: 380, rect: { x: 200, y: 360, w: 400, h: 42 } };
    const at = P.grow(280, 410, 460, 400, W, 720, anchor, 1, 300);
    assert.ok(Math.abs(at.y - 410) <= 60, "answer top " + at.y + " is far from the composer at 410");
    assert.equal(at.h, 720 - 12 - 410);
});

test('the composer opens centred under the pointer', () => {
    assert.deepEqual(P.atPointer({ x: 640, y: 300 }, 520, 158, W, H, 1), { x: 380, y: 316 });
});

test('the composer over a cut region goes under it, else above it', () => {
    const under = P.atPointer({ x: 400, y: 300, rect: { x: 200, y: 200, w: 400, h: 100 } }, 520, 158, W, H, 1);
    assert.deepEqual(under, { x: 140, y: 308 });
    const low = P.atPointer({ x: 400, y: 760, rect: { x: 200, y: 660, w: 400, h: 100 } }, 520, 158, W, H, 1);
    assert.deepEqual(low, { x: 140, y: 660 - 8 - 158 });
    const tall = P.atPointer({ x: 640, y: 780, rect: { x: 0, y: 20, w: 1280, h: 760 } }, 520, 158, W, H, 1);
    assert.equal(tall.y, H - 12 - 158);
});

test('a dragged window comes back inside the margins', () => {
    assert.deepEqual(P.settle(-50, 790, 460, 400, W, H, 1), { x: 12, y: H - 12 - 400 });
});

// A desktop drag has no rectangle: anchor.reach says how far above the pointer
// the selected lines may run.
const overlap = (a, b) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

test('the composer never covers a pointer drag, below or above it', () => {
    for (const y of [200, 500, 700, 770]) {
        const anchor = { x: 640, y, reach: 72, kind: "pointer" };
        const at = P.atPointer(anchor, 504, 190, W, H, 1);
        const drag = { x: 640 - 200, y: y - 72 - 10, w: 400, h: 72 + 20 };
        assert.equal(overlap({ x: at.x, y: at.y, w: 504, h: 190 }, drag), false, "pointer y " + y);
        assert.ok(at.y >= 12 && at.y + 190 <= H - 12);
    }
});

test('the tallest composer still ends above the drag when it is placed above', () => {
    const at = P.atPointer({ x: 640, y: 770, reach: 72, kind: "pointer" }, 504, 270, W, H, 1);
    assert.ok(at.y + 270 <= 770 - 82 - 8);
});

test('an answer that fits above the selection opens at the composer top, else ends at the selection', () => {
    const anchor = { x: 640, y: 700, reach: 72, kind: "pointer" };
    const composer = P.atPointer(anchor, 504, 190, W, H, 1);
    assert.equal(composer.y, 420);
    assert.equal(P.grow(composer.x, composer.y, 504, 150, W, H, anchor, 1, 100).y, composer.y);
    assert.equal(P.grow(composer.x, composer.y, 504, 300, W, H, anchor, 1, 230).y, 700 - 82 - 8 - 300);
    const low = { x: 640, y: 300, reach: 72, kind: "pointer" };
    const under = P.atPointer(low, 504, 190, W, H, 1);
    assert.equal(P.grow(under.x, under.y, 504, 400, W, H, low, 1, 300).y, under.y);
});

test('a window near the bottom keeps a readable body: it goes above, not a sliver below', () => {
    // 240 px under the selection leaves the body about 50 px
    const anchor = { x: 400, y: 580, rect: { x: 200, y: 500, w: 400, h: 40 } };
    const at = P.grow(280, 548, 460, 400, W, H, anchor, 1, 300);
    assert.ok(at.h >= 270, `body left ${at.h}px`);
    assert.deepEqual([at.y, at.h], [500 - 8 - 400, 400]);
});

test('with little room both ways a window takes the roomier side, never the selection', () => {
    // 270 px below, 180 above: the roomier side is still readable
    const SH = 590;
    const anchor = { x: 400, y: 250, rect: { x: 200, y: 200, w: 400, h: 100 } };
    const at = P.grow(280, 308, 460, 400, W, SH, anchor, 1, 300);
    assert.ok(at.y >= 300 || at.y + at.h <= 200, `window ${at.y}..${at.y + at.h} covers the lines 200..300`);
});

test('a composer that fits neither side covers fewer of the selection lines', () => {
    // under would clamp to 408..788 over lines 380..500; above clamps to 12..392
    const anchor = { x: 400, y: 440, rect: { x: 200, y: 380, w: 400, h: 120 } };
    const at = P.atPointer(anchor, 460, 380, W, H, 1);
    assert.equal(at.y, 12);
});

// a note about a choice made in a window shows by that window: under it,
// else over it, centred on it and inside the margins; with no window, the
// placard keeps its own place at the bottom
test('a note sits right under the window that made the choice', () => {
    const box = { x: 600, y: 200, width: 504, height: 360 };
    assert.deepEqual(P.note(box, 400, 48, W, H, 1), { x: 652, y: 568 });
    const low = { x: 600, y: 380, width: 504, height: 360 };
    assert.deepEqual(P.note(low, 400, 48, W, H, 1), { x: 652, y: 380 - 8 - 48 });
    const edge = { x: 1000, y: 100, width: 270, height: 300 };
    assert.equal(P.note(edge, 400, 48, W, H, 1).x, W - 400 - 12);
    const tall = { x: 100, y: 20, width: 504, height: 760 };
    // beside it, so the buttons at its foot stay free
    assert.deepEqual(P.note(tall, 400, 48, W, H, 1), { x: 612, y: 780 - 48 });
    assert.deepEqual(P.note({ ...tall, x: 700 }, 400, 48, W, H, 1), { x: 700 - 8 - 400, y: 780 - 48 });
    assert.deepEqual(P.note({ ...tall, x: 400 }, 400, 48, W, H, 1), { x: 452, y: 780 - 8 - 48 });
    assert.equal(P.note(null, 400, 48, W, H, 1), null);
});

// an app's Ask at 1512,211 (36 px) in a window of 1280 px at 320 on a wide screen, as Settings opens
const within = { x: 320, y: 200, w: 1280, h: 800 }, asked = (x, box = within) => ({ x: x + 18, y: 247, rect: { x, y: 211, w: 36, h: 36 }, within: box });

test("an app's bubble lines up with its button and stays inside the window", () => {
    const x = (anchor, w = 504) => P.atPointer(anchor, w, 135, 1920, 1200, 1).x;
    assert.equal(x(asked(1512)), 1548 - 504);
    assert.equal(x(asked(340)), 340);
    // just right of the middle the button's edge would push it out at the left of a small window
    assert.equal(x(asked(700, { x: 440, y: 200, w: 520, h: 800 })), 440);
    // a window narrower than the bubble, and one whose place nobody knows: centred, as before
    assert.equal(x(asked(700, { x: 440, y: 200, w: 480, h: 800 })), 718 - 252);
    assert.equal(x({ ...asked(1512), within: undefined }), 1530 - 252);
    // selected text never lines up
    assert.equal(x({ x: 1500, y: 300, rect: { x: 1400, y: 280, w: 100, h: 20 } }), 1500 - 252);
});

test("an app's bubble keeps the button's edge as it gets narrower or wider", () => {
    assert.equal(P.hold(1044, 504, 440, asked(1512), 1920, 1), 1108);
    assert.equal(P.hold(1108, 440, 380, asked(1512), 1920, 1), 1168);
    assert.equal(P.hold(1168, 380, 440, asked(1512), 1920, 1), 1108);
    assert.equal(P.hold(340, 504, 440, asked(340), 1920, 1), 340);
    // pushed in by a narrow window: the button's edge comes back as soon as it fits
    const narrow = asked(900, { x: 480, y: 200, w: 480, h: 800 });
    assert.equal(P.atPointer(narrow, 470, 135, 1920, 1200, 1).x, 480);
    assert.equal(P.hold(480, 470, 380, narrow, 1920, 1), 936 - 380);
    // wider than its window it was centred, and lines up once it fits
    assert.equal(P.hold(918 - 252, 504, 440, narrow, 1920, 1), 936 - 440);
    // one the person dragged away stays there
    assert.equal(P.hold(300, 470, 380, narrow, 1920, 1), 300 + 470 - 380);
    // centred: neither edge is nearer, so the left one stays, as before
    assert.equal(P.hold(1278, 504, 440, { ...asked(1512), within: undefined }, 1920, 1), 1278);
});

test('a window that changes its width keeps the edge at its button', () => {
    // the button is near the right edge of the screen, then near the left
    assert.equal(P.hold(764, 504, 440, { x: 1240, y: 20 }, W, 1), 828);
    assert.equal(P.hold(828, 440, 380, { x: 1240, y: 20 }, W, 1), 888);
    assert.equal(P.hold(888, 380, 440, { x: 1240, y: 20 }, W, 1), 828);
    assert.equal(P.hold(12, 440, 380, { x: 40, y: 20 }, W, 1), 12);
    assert.equal(P.hold(1100, 168, 440, { x: 1110, y: 20 }, W, 1), W - 440 - 12);
});
