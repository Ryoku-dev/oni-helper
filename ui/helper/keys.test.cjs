const test = require('node:test');
const assert = require('node:assert/strict');
const Keys = require('./keys.js');

// A fake daemon: each reply is [ok, held, error], answered in order.
function run(replies, live) {
    const calls = [], out = [];
    const call = (method, args, cb) => { calls.push({ method, args }); cb(...replies.shift()); };
    Keys.acquire(call, 7, live || (() => true), r => out.push(r));
    return { calls, out };
}

test("an ack takes the keyboard on the first call", () => {
    const r = run([[true, true]]);
    assert.deepEqual(r.out, [{ state: "held" }]);
    assert.equal(r.calls.length, 1);
});

test("a failed ack is retried once, then the keyboard is taken anyway", () => {
    const r = run([[false, null, "timeout"], [false, null, "timeout"], [false, null, "timeout"]]);
    assert.equal(r.calls.length, 3);
    assert.equal(r.out.length, 1);
    assert.equal(r.out[0].state, "fallback");
    assert.match(r.out[0].reason, /\S/);
});

test("a retry that works holds the keyboard without a notice", () => {
    const r = run([[false, null, "x"], [true, true]]);
    assert.deepEqual(r.out, [{ state: "held" }]);
});

test("a refusal ends quietly: no retry, no fallback", () => {
    const r = run([[true, false]]);
    assert.deepEqual(r.out, [{ state: "refused" }]);
    assert.equal(r.calls.length, 1);
});

test("the fallback asks the daemon to hold once more before taking the keyboard", () => {
    const r = run([[false, null, "x"], [false, null, "x"], [false, null, "x"]]);
    const last = r.calls[r.calls.length - 1];
    assert.deepEqual(last.args, { seq: 7, held: true });
});

test("a stale seq is dropped without a retry", () => {
    const r = run([[true, true]], () => false);
    assert.deepEqual(r.out, [{ state: "stale" }]);
    assert.equal(r.calls.length, 1);
});

test("a seq that goes stale during the retry is dropped", () => {
    let n = 0;
    const r = run([[false, null, "x"], [false, null, "x"]], () => ++n < 2);
    assert.deepEqual(r.out, [{ state: "stale" }]);
});
