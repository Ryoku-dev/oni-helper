// Asking the daemon to hold the browser's keyboard for a passive pill. A
// failed call is tried once more; if it still fails one last hold is sent
// without waiting (the daemon drops the pill on a browser blur unless it holds)
// and the caller takes the keyboard and says why. A refusal ends quietly: the
// selection is gone. A seq that moved on is dropped: the new one asks itself.
function acquire(call, seq, live, done) {
    var attempt = function (n) {
        call("focus", { seq: seq, held: true }, function (ok, held) {
            if (!live(seq)) return done({ state: "stale" });
            if (ok && held === true) return done({ state: "held" });
            if (ok) return done({ state: "refused" });
            if (n < 1) return attempt(n + 1);
            call("focus", { seq: seq, held: true }, function () {});
            done({ state: "fallback", reason: "The browser did not hand over the keyboard." });
        });
    };
    attempt(0);
}

// Where Down (by 1) or Up (-1) lands in a menu: the row after the cursor, the
// first row when nothing is lit, the last going up. Only the model chip foot
// is skipped by the arrows; Tab takes it too.
function step(keys, cursor, by, withFoot) {
    var list = keys.filter(function (k) { return withFoot || k !== "@chip"; });
    if (!list.length) return "";
    var i = list.indexOf(cursor);
    i = i < 0 ? (by > 0 ? 0 : list.length - 1) : (i + by + list.length) % list.length;
    return list[i];
}

if (typeof module !== "undefined") module.exports = { acquire: acquire, step: step };
