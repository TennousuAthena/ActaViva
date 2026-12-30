"""Write the app's icons (Reicon outlines, the desktop's set) as an asset catalog.

Usage: assets.py <output .xcassets>, from the repository root.
"""
import json
import pathlib
import re
import shutil
import sys

out = pathlib.Path(sys.argv[1])
info = {"info": {"author": "xcode", "version": 1}}
out.mkdir(parents=True, exist_ok=True)
(out / "Contents.json").write_text(json.dumps(info))
for name in ("Playlist", "Checklist", "ChatRoundDots", "Soundwave", "Edit2", "Folder", "Trash2",
             "Microphone", "Stop", "Filter", "Search", "Settings2", "Restart", "Add", "More", "Play", "Pause", "Backward15Seconds", "Forward15Seconds",
             "Record", "CheckCircle", "Undo", "ArrowUp", "ArrowDown", "Send", "InfoCircle", "Category", "Tag", "BookOpen", "Cpu", "User", "Globe", "DocumentText",
             "UserAdd", "Copy", "Upload", "Bulb", "MessageText2", "MessageQuestion", "PenSparkle", "Minus",
             "Users", "Teacher", "Note", "Call", "Microphone2", "Film", "Podcast", "Headphones", "ChatRound", "Pen", "Briefcase", "Bulb2", "Code", "Chart", "Flag", "Star", "Heart"):
    source = pathlib.Path("node_modules/reicon-preact/icons", name + ".js").read_text()
    drawing = re.search((r"F" if name in ("Play", "Pause", "Stop", "CheckCircle") else r"O") + r": `([^`]+)`", source).group(1)
    # Drawn at 18 points a line of 2 on the 24 grid is 1.5 on screen.
    drawing = drawing.replace('stroke-width="1.5"', 'stroke-width="2"').replace("currentColor", "#000000")
    folder = out / (name + ".imageset")
    folder.mkdir(exist_ok=True)
    (folder / "icon.svg").write_text('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="18" height="18" fill="none">' + drawing + "</svg>\n")
    (folder / "Contents.json").write_text(json.dumps({**info, "images": [{"idiom": "universal", "filename": "icon.svg"}],
                                                      "properties": {"preserves-vector-representation": True, "template-rendering-intent": "template"}}))

# Derive the iOS icon from the same Icon Composer layers as the macOS app.
source = pathlib.Path("resources/AppIcon.icon")
icon = out.parent / source.name
shutil.copytree(source, icon, dirs_exist_ok=True)
document = json.loads((icon / "icon.json").read_text())
document["supported-platforms"]["squares"] = ["iOS"]
(icon / "icon.json").write_text(json.dumps(document))
