const test = require('node:test');
const assert = require('node:assert/strict');
const Models = require('./models.js');

const tr = s => s;
const rows = [
    { id: "pi/local/chat", harness: "pi", provider: "local", name: "Chat", group: "pi", local: true },
    { id: "ryoni/pool/auto", provider: "pool", name: "Ryoni Auto", group: "ryoni", default: true },
    { id: "ryoni/pool/free", provider: "pool", name: "Ryoni Free", group: "ryoni" },
    { id: "ryoni/pool/paid", provider: "pool", name: "Ryoni Paid", group: "ryoni", why: "Add a paid provider key in Ryoni" },
    { id: "omp/anthropic/x", provider: "anthropic", name: "X", group: "omp" },
    { id: "ryoni/ember/ember", provider: "ember", name: "Ryoku Ember", group: "ember", vision: true, why: "Ember’s usage limit has been reached.", action: "ember-account" },
];

test('the model menu groups Ryoni, Ember, Pi then OMP', () => {
    const groups = Models.groups(rows, "ryoni/pool/free", tr);
    assert.deepEqual(groups.map(g => g.title), ["Ryoni", "Ryoku Ember", "Pi", "OMP"]);
    assert.deepEqual(groups[0].rows.map(r => r.id), ["ryoni/pool/auto", "ryoni/pool/free", "ryoni/pool/paid"]);
    assert.equal(groups[0].rows[1].chosen, true);
    assert.equal(groups[2].rows[0].local, true);
});

test('a row that cannot answer shows why and cannot be picked', () => {
    const groups = Models.groups(rows, "", tr);
    const paid = groups[0].rows[2], ember = groups[1].rows[0];
    assert.equal(paid.disabled, true);
    assert.equal(paid.note, "Add a paid provider key in Ryoni");
    assert.equal(ember.disabled, true);
    assert.equal(ember.action, "ember-account");
    assert.equal(Models.pickable(groups, paid.id), false);
    assert.equal(Models.pickable(groups, "ryoni/pool/auto"), true);
    assert.equal(Models.pickable(groups, "nowhere"), false);
});

test('search finds free and ember, and leaves out the menu rows', () => {
    const groups = Models.groups(rows, "", tr).concat([{ title: "", rows: [{ id: "@settings", name: "Oni Helper settings…" }] }]);
    assert.deepEqual(Models.filter(groups, "free").flatMap(g => g.rows.map(r => r.id)), ["ryoni/pool/free"]);
    assert.deepEqual(Models.filter(groups, "ember").flatMap(g => g.rows.map(r => r.id)), ["ryoni/ember/ember"]);
    assert.deepEqual(Models.filter(groups, "settings"), []);
    assert.equal(Models.filter(groups, ""), groups);
});

test('without a list the current model still shows, and a target splits back from its id', () => {
    const groups = Models.groups([{ id: "", name: "my-model", group: "chosen", provider: "127.0.0.1" }], "", tr);
    assert.equal(groups.length, 1);
    assert.equal(groups[0].rows[0].chosen, true);
    assert.deepEqual(Models.target("pi/local/vendor/chat:v1"), { harness: "pi", provider: "local", model: "vendor/chat:v1" });
    assert.equal(Models.target("auto"), null);
});

test('a chip pick saves the shared model; Regenerate\'s ▾ answers once on its pick', () => {
    assert.deepEqual(Models.call("model", "pi/local/chat"), { method: "setTarget", args: { harness: "pi", provider: "local", model: "chat" } });
    assert.deepEqual(Models.call("regen", "pi/local/chat"), { method: "regenerate", args: { model: "pi/local/chat" } });
    assert.equal(Models.call("model", "@settings"), null);
    assert.equal(Models.call("model", ""), null);
});

test('no model chip opens Ryoni: only the menu\'s settings row does', () => {
    const fs = require('node:fs');
    const host = fs.readFileSync(require('node:path').join(__dirname, 'HelperHost.qml'), 'utf8');
    assert.equal((host.match(/win\.openSettings\(\)/g) || []).length, 2, "the @settings row and the composer's own settings button");
    assert.match(host, /onChip: win\.openMenu\("model", win\.menuOwner\)/);
    assert.match(host, /onSettings: win\.openMenu\("model", "window"\)/);
    assert.match(host, /onModel: win\.openMenu\("model", "composer"\)/);
    const composer = fs.readFileSync(require('node:path').join(__dirname, 'Composer.qml'), 'utf8');
    assert.match(composer, /Key_Down && \(event\.modifiers & Qt\.AltModifier\)\) \{ root\.model\(\)/);
});

test('a pick is named from its own row, not from the model the frame shows', () => {
    const groups = Models.groups(rows, "ryoni/pool/auto", tr);
    assert.equal(Models.row(groups, "omp/anthropic/x").name, "X");
    assert.equal(Models.row(groups, "nope/x/y"), null);
});

// the settings row is the menu's fixed foot, outside the list that scrolls,
// so it shows at any screen height without a scroll
test("the model menu's settings row is a fixed footer outside the scrolling list", () => {
    const fs = require('node:fs');
    const p = require('node:path');
    const host = fs.readFileSync(p.join(__dirname, 'HelperHost.qml'), 'utf8');
    const modelC = host.slice(host.indexOf('id: modelC'), host.indexOf('id: langC'));
    assert.doesNotMatch(modelC, /g\.push\(\{ title: "", rows: \[\{ id: "@settings"/);
    assert.match(modelC, /footer: \(\{ id: "@settings", name: I18n\.tr\("Oni Helper settings…"\), note: I18n\.tr\("Opens Ryoni"\) \}\)/);
    const list = fs.readFileSync(p.join(__dirname, 'ModelList.qml'), 'utf8');
    const flick = list.slice(list.indexOf('id: flick'), list.indexOf('id: foot'));
    assert.match(flick, /height: root\.height - root\.searchH - Math\.round\(6 \* root\.s\) - root\.footH/);
    assert.match(list, /readonly property real fullHeight: root\.searchH \+ col\.implicitHeight \+ Math\.round\(12 \* root\.s\) \+ root\.footH/);
    assert.match(list, /id: foot[\s\S]*?y: root\.height - root\.footH/);
    // the keys reach it last, and a pick of it is not a model
    assert.match(list, /if \(root\.footer\) out\.push\(root\.footer\.id\)/);
    assert.match(list, /if \(root\.footer && id === root\.footer\.id\) \{ root\.pick\(id\); return; \}/);
});
