import json
import os
import shutil
import sqlite3
import sys

here = os.path.dirname(os.path.abspath(__file__))
out = os.path.join(sys.argv[1], "opencode_asked.db")
shutil.copyfile(os.path.join(here, "opencode.db"), out)
db = sqlite3.connect(out)
for row in ("m6", "m7"):
    (raw,) = db.execute("SELECT data FROM session_message WHERE id = ?", (row,)).fetchone()
    data = json.loads(raw)
    data["content"] = [{"type": "text", "text": "Shall I go on?"}]
    db.execute("UPDATE session_message SET data = ? WHERE id = ?", (json.dumps(data), row))
db.commit()
db.close()
