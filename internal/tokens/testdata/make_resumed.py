import json
import os
import shutil
import sqlite3
import sys

here = os.path.dirname(os.path.abspath(__file__))
out = os.path.join(sys.argv[1], "opencode_resumed.db")
shutil.copyfile(os.path.join(here, "opencode.db"), out)
db = sqlite3.connect(out)
start = 1800000000000
minute = 60000
sessions = [
    ("A", "Fix the login", "/work/kept", None, -600, -60, None, 1000, True),
    ("B", "Write the docs", "/work/kept", None, -500, -30, None, 2000, False),
    ("C", "Fix the login page", "/work/new", None, -600, -60, None, 3000, True),
    ("D", "Add the missing tests", "/work/new", None, 5, 6, None, 4000, False),
    ("E", "Old work", "/work/older", None, -600, -60, None, 5000, True),
    ("F", "Rework the settings page so that every row can be read", "/work/older", None, -900, 7, None, 6000, False),
    ("G", "Left side", "/work/twins", None, -600, 3, None, 7000, True),
    ("H", "Said twice", "/work/twins", None, -600, 9, None, 8000, False),
    ("I", "Said twice", "/work/twins", None, 5, 6, None, 9000, False),
    ("J", "Archived", "/work/gone", None, -600, -60, -50, 1000, True),
    ("K", "Look around (@explore subagent)", "/work/new", "ses_" + "C" * 26, 5, 6, None, 1100, False),
    ("L", "New session - 2027-01-15T08:05:00.000Z", "/work/plain", None, 5, 6, None, 1200, True),
    ("M", "Someone else's", "/work/plain", None, 5, 9, None, 1300, False),
    ("N", "Only asked", "/work/new", None, 5, 8, None, 0, False),
]
for letter, title, folder, parent, created, updated, archived, tokens, asks in sessions:
    id = "ses_" + letter * 26
    model = json.dumps({"id": "model-" + letter.lower(), "providerID": "opencode"})
    db.execute(
        "INSERT INTO session_v2 (id, project_id, parent_id, slug, directory, title, version, cost, tokens_input, model, time_created, time_updated, time_archived) VALUES (?, 'p', ?, 's', ?, ?, '2.4.6', 0, ?, ?, ?, ?, ?)",
        (id, parent, folder, title, tokens, model, start + created * minute, start + updated * minute, None if archived is None else start + archived * minute),
    )
    at = start + updated * minute
    data = {
        "time": {"created": at, "completed": at},
        "model": {"id": "model-" + letter.lower(), "providerID": "opencode"},
        "tokens": {"input": tokens, "output": 0, "reasoning": 0, "cache": {"read": 0, "write": 0}},
        "content": [{"type": "text", "text": "Shall I go on?" if asks else "Done."}],
    }
    db.execute("INSERT INTO session_message VALUES (?, ?, 'assistant', 1, ?, ?, ?)", ("msg_" + letter, id, at, at, json.dumps(data)))
db.commit()
db.close()
