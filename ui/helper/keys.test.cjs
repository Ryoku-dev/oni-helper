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

// A JS import alias that names a QML attached type (Keys.onPressed) hides it, and the whole helper fails to load.
test("no helper QML import alias shadows a Qt attached type", () => {
  const fs = require("node:fs"), path = require("node:path");
  const attached = ["Keys", "Drag", "Layout", "Accessible", "ListView", "GridView", "Component", "Window", "Qt"];
  for (const file of fs.readdirSync(__dirname).filter(name => name.endsWith(".qml"))) {
    const aliases = [...fs.readFileSync(path.join(__dirname, file), "utf8").matchAll(/^import\s+"[^"]+\.js"\s+as\s+(\w+)/gm)].map(m => m[1]);
    for (const alias of aliases) assert.ok(!attached.includes(alias), `${file} imports a script as ${alias}`);
  }
});

// ActionMenu's rows: Read aloud first, then the actions, Copy and Keep last
const rows = ["@read", "translate", "explain", "rewrite", "@copy", "@keep"];

test("the first Down from the lit first row goes to the second row", () => {
    assert.equal(Keys.step(rows, "@read", 1, false), "translate");
});

test("Down from nothing lit goes to the first row, Up to the last", () => {
    assert.equal(Keys.step(rows, "", 1, false), "@read");
    assert.equal(Keys.step(rows, "", -1, false), "@keep");
});

test("the arrows reach Read aloud, Copy and Keep; only the foot chip waits for Tab", () => {
    const withFoot = rows.concat(["@chip"]);
    assert.equal(Keys.step(withFoot, "@keep", 1, false), "@read");
    assert.equal(Keys.step(withFoot, "@keep", 1, true), "@chip");
});

test("the Enter that opened the bubble does not send the question it brought", () => {
    const source = require('node:fs').readFileSync(require('node:path').join(__dirname, 'Composer.qml'), 'utf8');
    const sends = (ago, isAutoRepeat = false) =>
        new Function('root', 'event', source.match(/function sends\(event\) \{(.*)\}/)[1])({ filledAt: Date.now() - ago }, { isAutoRepeat });
    assert.equal(sends(250), false);
    assert.equal(sends(5000, true), false);
    assert.equal(sends(5000), true);
    assert.match(source, /if \(root\.sends\(event\)\) root\.submit\(\);/);
});

// Runs functions of a QML file as they are shipped, with stand-ins for what they reach.
function shipped(file, names, world) {
    const vm = require('node:vm');
    const source = require('node:fs').readFileSync(require('node:path').join(__dirname, file), 'utf8');
    const one = name => (source.match(new RegExp('^    function ' + name + '\\([^\\n]*}$', 'm')) ??
        source.match(new RegExp('^    function ' + name + '\\([^]*?^    }', 'm')))[0];
    return { context: vm.runInContext(names.map(one).join('\n') + '; this', vm.createContext({ Date, ...world })), source };
}

test("while Ember is not ready, only a fresh Enter presses the main button, and it does what it says", () => {
    const press = (fix, ago, events, cursor = '@chip') => {
        const got = [], root = { ember: true, why: '', fix, onboarding: true, cursor, filledAt: Date.now() - ago };
        for (const name of ['account', 'model', 'settings', 'apps', 'discard']) root[name] = () => got.push(name);
        const { context, source } = shipped('Composer.qml', ['activate', 'sends', 'key'], { root, Qt: { Key_Return: 1, Key_Enter: 2, Key_Space: 3 } });
        root.signIn = new Function('root', 'return ' + source.match(/property bool signIn: (.*)/)[1])(root);
        Object.assign(root, { activate: context.activate, sends: context.sends });
        events.forEach(event => context.key(event));
        return got;
    };
    const enter = { key: 1 }, held = Array(20).fill({ key: 1, isAutoRepeat: true });
    assert.deepEqual(press('ember-sign-in', 100, held), [], 'held');
    assert.deepEqual(press('ember-sign-in', 5000, held), [], 'held for long');
    assert.deepEqual(press('ember-sign-in', 150, [enter]), [], 'a second tap');
    assert.deepEqual(press('ember-sign-in', 5000, [enter]), ['account']);
    assert.deepEqual(press('ember-sign-in', 5000, [enter], '@alt'), ['model']);
    assert.deepEqual(press('ember-plan', 5000, [enter]), ['model']);
    assert.deepEqual(press('ember-plan', 5000, [enter], '@alt'), ['account']);
});

test("the time the next free ask comes back names its day", () => {
    const now = new Date(), at = days => new Date(now.getFullYear(), now.getMonth(), now.getDate() + days, 1, 0).getTime();
    class QtDate extends Date { toLocaleDateString(locale, format) { return format + this.getDate(); } } // Qt takes the format as words
    const words = nextAt => {
        const tr = text => ({ arg: value => tr(text.replace(/%\d/, value)), toString: () => text });
        const win = { helper: { status: { asks: { left: 0, limit: 10, nextAt } } } };
        const { context } = shipped('HelperHost.qml', ['askTime', 'refusal'], { win, Date: QtDate, I18n: { tr, lang: 'en' }, Qt: { locale: () => 'en-GB' }, TimeFormat: { format: () => 'TIME' } });
        win.askTime = context.askTime;
        return String(context.refusal('free_asks_used'));
    };
    const back = 'You have no free asks left. The next one comes back ';
    assert.equal(words(at(1)), back + 'tomorrow at TIME.');
    assert.equal(words(at(3)), back + 'on d MMMM' + new Date(at(3)).getDate() + ' at TIME.');
    assert.equal(words(at(-1)), 'You have no free asks left.');
    assert.equal(words(null), 'You have no free asks left.');
});
