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

if (typeof module !== "undefined") module.exports = { acquire: acquire };
