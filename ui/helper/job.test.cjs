const test = require("node:test");
const assert = require("node:assert");
const job = require("./job.js");

// the QML side's I18n.tr(...).arg(...)
const tr = s => Object.assign(String(s), {});
String.prototype.arg = String.prototype.arg || function (v) {
    const n = Math.min(...[...this.matchAll(/%(\d)/g)].map(m => Number(m[1])));
    return this.replace(new RegExp("%" + n, "g"), String(v));
};

test("a page's stage follows its plan, then its own state", () => {
    assert.equal(job.stage(null, false), "looking");
    assert.equal(job.stage({ state: "done" }, true), "looking");
    assert.equal(job.stage({ state: "writing" }, false), "looking");
    assert.equal(job.stage({ state: "writing", plan: { state: "waiting" } }, false), "plan");
    for (const [state, want] of [["working", "working"], ["undoing", "working"], ["done", "done"], ["failed", "failed"], ["undone", "undone"]])
        assert.equal(job.stage({ state: "done", plan: { state } }, false), want);
    assert.equal(job.stage({ state: "done" }, false), "answer");
    assert.equal(job.stage({ state: "error" }, false), "error");
    assert.equal(job.stage({ state: "cancelled" }, false), "stopped");
});

test("a plan reads as one sentence, without rows when the app draws them", () => {
    const plan = { title: "Rename 3 files", total: 3, note: "1 stays as it is.", rows: [
        { label: "a.jpg", from: "", to: "1.jpg" }, { label: "Night light", from: "On", to: "Off" }] };
    assert.equal(job.more(plan), 1);
    assert.equal(job.sentence(plan, tr), "Rename 3 files. a.jpg, to 1.jpg. Night light, from On to Off. and 1 more. 1 stays as it is.");
    assert.equal(job.sentence({ ...plan, drawn: true, warn: true }, tr), "Rename 3 files. Warning: 1 stays as it is.");
    assert.equal(job.more({ rows: [], total: 0 }), 0);
});

test("a plan's fixed words are translated, its yes only together with its title", () => {
    const known = { "Look inside?": "Hineinsehen?", Allow: "Erlauben", "Read here.": "Hier gelesen." };
    const de = text => known[text] || text;
    const plan = { title: "Look inside?", yes: "Allow", note: "Read here." };
    assert.deepEqual(job.words(plan, de), { title: "Hineinsehen?", yes: "Erlauben", note: "Hier gelesen." });
    assert.deepEqual(job.words({ ...plan, title: "Move 3 files" }, de), { title: "Move 3 files", yes: "Allow", note: "Read here." });
    assert.deepEqual(job.words(null, de), { title: "", yes: "", note: "" });
    assert.equal(job.sentence({ title: "Look inside?", note: "Read here.", total: 0 }, text => de(text)), "Hineinsehen?. Hier gelesen.");
});

test("the allowance left is shown only when known and Ember can answer", () => {
    assert.equal(job.left({ ready: true, usedPercent: 38 }).percent, 62);
    assert.equal(job.left({ ready: true, usedPercent: 93.1 }).percent, 6);
    // under one percent still answers, so it does not read as nothing left
    assert.equal(job.left({ ready: true, usedPercent: 99.4 }).percent, 1);
    assert.equal(job.left({ ready: true, usedPercent: 100 }).percent, 0);
    assert.equal(job.left({ ready: true, usedPercent: 0 }).percent, 100);
    assert.deepEqual(job.left({ ready: true, asks: { limit: 20, left: 0 } }), { asks: 0, of: 20 });
    // the last ask was just taken: the answer still running keeps saying so
    assert.deepEqual(job.left({ ready: false, asks: { limit: 10, left: 0 } }, true), { asks: 0, of: 10 });
    assert.equal(job.left({ ready: false, asks: { limit: 10, left: 0 } }), null);
    assert.equal(job.left({ ready: true }), null);
    assert.equal(job.left({ ready: false, usedPercent: 38 }), null);
    assert.equal(job.where({ where: "Downloads", about: "3 files selected" }), "Downloads, 3 files selected");
    assert.equal(job.where({ where: "Displays", about: "" }), "Displays");
});
