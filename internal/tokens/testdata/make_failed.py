import json
import os
import shutil
import sqlite3
import sys

here = os.path.dirname(os.path.abspath(__file__))
out = os.path.join(sys.argv[1], "opencode_failed.db")
shutil.copyfile(os.path.join(here, "opencode.db"), out)
db = sqlite3.connect(out)
for row in ("m7", "m9"):
    (raw,) = db.execute("SELECT data FROM session_message WHERE id = ?", (row,)).fetchone()
    data = json.loads(raw)
    data["finish"] = "error"
    data["error"] = {"type": "provider.transport", "message": "Unable to connect."}
    db.execute("UPDATE session_message SET data = ? WHERE id = ?", (json.dumps(data), row))
idle = (
    ("x1", "ses_empty", "user", {"text": "ping"}),
    ("x2", "ses_empty", "idle", {"outcome": "failed", "error": {"type": "provider.model-unavailable", "message": "gone"}}),
    ("x3", "ses_gone", "user", {"text": "ping"}),
    ("x4", "ses_gone", "idle", {"outcome": "interrupted"}),
)
columns = [c[1] for c in db.execute("PRAGMA table_info(session_message)")]
(last,) = db.execute("SELECT max(rowid) FROM session_message").fetchone()
for n, (row, session, kind, data) in enumerate(idle):
    old = dict(zip(columns, db.execute("SELECT * FROM session_message WHERE id = 'm1'").fetchone()))
    old.update(id=row, session_id=session, type=kind, data=json.dumps(data))
    if "seq" in old:
        old["seq"] = last + n + 1
    db.execute("INSERT INTO session_message (%s) VALUES (%s)" % (",".join(columns), ",".join("?" * len(columns))), [old[c] for c in columns])
db.commit()
db.close()
