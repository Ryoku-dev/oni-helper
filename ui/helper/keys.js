// Asking the daemon to hold the browser's keyboard for a passive pill. A
// failed call is tried once more; if it still fails the caller takes the
// keyboard anyway (the quote stays) and says why. A seq that moved on is
// dropped: the new selection asks for itself.
function acquire(call, seq, live, done) {
    var attempt = function (n) {
        call("focus", { seq: seq, held: true }, function (ok, held) {
            if (!live(seq)) return done({ state: "stale" });
            if (ok && held === true) return done({ state: "held" });
            if (n < 1) return attempt(n + 1);
            done({ state: "fallback", reason: "The browser did not hand over the keyboard." });
        });
    };
    attempt(0);
}

if (typeof module !== "undefined") module.exports = { acquire: acquire };
