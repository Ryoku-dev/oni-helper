// The model menu's rows from the daemon's list: Ryoni's tiers, Ember, then
// Pi and OMP. A row id is harness/provider/model; harness and provider hold
// no slash. A row with a why cannot answer now: it shows the reason and
// cannot be picked.

var order = ["ryoni", "ember", "pi", "omp"];
var tints = ["lapis", "amber", "jasper", "jade"];

function groups(list, chosen, tr) {
    var titles = { ryoni: tr("Ryoni"), ember: tr("Ryoku Ember"), pi: tr("Pi"), omp: tr("OMP") };
    var out = [], index = {};
    var sorted = list.slice().sort(function (a, b) {
        var x = order.indexOf(String(a.group)), y = order.indexOf(String(b.group));
        return (x < 0 ? order.length : x) - (y < 0 ? order.length : y);
    });
    for (var i = 0; i < sorted.length; i++) {
        var m = sorted[i], g = String(m.group || "");
        if (index[g] === undefined) {
            index[g] = out.length;
            out.push({ title: titles[g] || "", rows: [] });
        }
        var name = String(m.name || m.model || m.id || "");
        var why = String(m.why || "");
        out[index[g]].rows.push({
            id: String(m.id || ""), name: name, note: why, provider: g === "ryoni" ? "" : String(m.provider || ""),
            vision: m.vision === true, tools: m.tools === true, local: m.local === true,
            disabled: why !== "", action: String(m.action || ""),
            oni: g === "ryoni", letter: name.charAt(0).toUpperCase(), tint: tints[(name.charCodeAt(0) || 0) % tints.length],
            chosen: String(m.id || "") === chosen
        });
    }
    return out;
}

function matches(r, words) {
    var hay = (String(r.name || "") + " " + String(r.provider || "") + " " + String(r.id || "") + " " + String(r.note || "")
        + (r.vision ? " vision pictures images" : "") + (r.tools ? " tools" : "") + (r.local ? " local" : "")).toLowerCase();
    for (var i = 0; i < words.length; i++)
        if (hay.indexOf(words[i]) < 0) return false;
    return true;
}

// the groups a search leaves; the menu's own rows (@settings) are not models
function filter(list, query) {
    var words = String(query).toLowerCase().split(/\s+/).filter(function (w) { return w.length > 0; });
    if (!words.length) return list;
    var out = [];
    for (var g = 0; g < list.length; ++g) {
        var rows = list[g].rows.filter(function (r) { return String(r.id).charAt(0) !== "@" && matches(r, words); });
        if (rows.length) out.push({ title: list[g].title, rows: rows });
    }
    return out;
}

function row(list, id) {
    for (var g = 0; g < list.length; ++g)
        for (var r = 0; r < list[g].rows.length; ++r)
            if (list[g].rows[r].id === id) return list[g].rows[r];
    return null;
}

function pickable(list, id) {
    var r = row(list, id);
    return !!r && !r.disabled;
}

function target(id) {
    var parts = String(id).split("/");
    if (parts.length < 3 || !parts[0] || !parts[1]) return null;
    return { harness: parts[0], provider: parts[1], model: parts.slice(2).join("/") };
}

// what a pick asks of the daemon: menu "model" (a chip) or "regen" (the ▾)
function call(menu, id) {
    var t = target(id);
    if (!t) return null;
    return menu === "regen" ? { method: "regenerate", args: { model: String(id) } } : { method: "setTarget", args: t };
}

if (typeof module !== "undefined") module.exports = { groups: groups, filter: filter, row: row, pickable: pickable, target: target, call: call };
