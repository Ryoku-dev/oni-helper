#!/usr/bin/env python3
# The service, for one question to an app, typed with a real keyboard.
import json, os, pathlib, sys

home = pathlib.Path.home()
assert sys.argv[1:] == ["ui"]
# a QML test that drives its own frames
if "UI_FIXTURE" in os.environ:
    sys.stdin.read()
    sys.exit()
MODEL = "ryoni/ember/ember"
frame = {"on": True, "seq": 1, "surface": "composer", "keyboard": True, "model": MODEL,
         "anchor": {"kind": "pointer", "x": 640, "y": 140, "output": "winit"},
         "status": {"ready": True, "model": "Ember", "usedPercent": 38},
         "ask": {"app": "settings", "name": "Settings", "oni": "lightbulb",
                 "where": "Displays", "about": "", "question": ""}}
plan = {"id": "p_1", "title": "Hide the bar on DP-2", "yes": "Change", "total": 1, "note": "", "drawn": False,
        "rows": [{"label": "Bar on DP-2", "from": "On", "to": "Off"}], "state": "waiting"}


def send():
    print(json.dumps({"frame": frame}), flush=True)


def take(method, args):
    while True:
        call = json.loads(input())
        if call["method"] == "oni.helper.focus":
            continue
        assert call["method"] == "oni.helper." + method and call["args"] == args, call
        print(json.dumps({"id": call["id"], "ok": True, "value": {"page": 0}}), flush=True)
        return


def mark(name):
    (home / name).touch()


send()
mark("asking")
take("run", {"prompt": "Hide the bar", "shown": MODEL})
frame.update(surface="window", page=0, pages=[
    {"turn": 0, "action": "ask", "prompt": "Hide the bar", "state": "done", "text": "", "plan": plan}])
send()
mark("planned")
take("decide", {"plan": "p_1", "yes": True})
plan["state"] = "done"
frame["pages"][0].update(said="The bar on DP-2 is off", undo=True)
send()
mark("applied")
take("followup", {"prompt": "Thanks", "shown": MODEL})
take("dismiss", {})
mark("asked-closed")
