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
    assert.equal(job.sentence(plan, tr), "Rename 3 files. a.jpg, to 1.jpg. Night light, from On to Off. and 1 more. Warning: 1 stays as it is.");
    assert.equal(job.sentence({ ...plan, drawn: true }, tr), "Rename 3 files. Warning: 1 stays as it is.");
    assert.equal(job.more({ rows: [], total: 0 }), 0);
});

test("the allowance left is shown only when known and Ember can answer", () => {
    assert.equal(job.left({ ready: true, usedPercent: 38 }), 62);
    assert.equal(job.left({ ready: true, usedPercent: 93.1 }), 6);
    assert.equal(job.left({ ready: true, usedPercent: 0 }), 100);
    assert.equal(job.left({ ready: true }), -1);
    assert.equal(job.left({ ready: false, usedPercent: 38 }), -1);
    assert.equal(job.where({ where: "Downloads", about: "3 files selected" }), "Downloads, 3 files selected");
    assert.equal(job.where({ where: "Displays", about: "" }), "Displays");
});

test("a held or early key never answers a plan", () => {
    assert.equal(job.ignored(false, false, true), true);
    assert.equal(job.ignored(false, false, false), true);
    assert.equal(job.ignored(true, true, true), true);
    assert.equal(job.ignored(true, true, false), false);
    assert.equal(job.ignored(true, false, true), false);
});
