import os
import shutil
import sqlite3
import sys

out = sys.argv[1]
os.makedirs(out, exist_ok=True)
for name in ("plain.db", "wal.db", "wal.db-wal", "reset.db"):
    if os.path.exists(os.path.join(out, name)):
        os.remove(os.path.join(out, name))

db = sqlite3.connect(os.path.join(out, "plain.db"))
db.execute("PRAGMA page_size=512")
db.execute("CREATE TABLE `item` (`id` integer, `name` text NOT NULL, `n` integer, `f` real, `b` blob, `big` text, PRIMARY KEY (`id`))")
db.execute("CREATE TABLE `kv` (`key` text PRIMARY KEY, `value` text NOT NULL, CONSTRAINT `kv_value` CHECK (length(`value`) > 0))")
db.execute("CREATE TABLE `wr` (`a` text PRIMARY KEY, `b` integer) WITHOUT ROWID")
db.execute("CREATE INDEX `item_name` ON `item` (`name`)")
values = [0, 1, -1, 127, -128, 32767, -32768, 8388607, -8388608, 2147483647, -2147483648, 140737488355327, -140737488355328, 9223372036854775807, -9223372036854775808]
for i in range(1, 301):
    n = values[i % len(values)]
    big = None
    if i == 7:
        big = "".join(chr(97 + (j % 26)) for j in range(5000))
    db.execute("INSERT INTO item VALUES (?, ?, ?, ?, ?, ?)", (i, "item-%d" % i, n, i / 4.0, bytes([i % 256, 0, 255]), big))
db.execute("INSERT INTO item VALUES (400, 'nulls', NULL, NULL, NULL, NULL)")
db.execute("INSERT INTO item VALUES (401, 'whole', 5, 3.0, x'', '')")
db.execute("INSERT INTO kv VALUES ('alpha', 'one'), ('beta', 'two')")
db.execute("INSERT INTO wr VALUES ('x', 1)")
db.commit()
db.close()

path = os.path.join(out, "wal.db")
db = sqlite3.connect(path, isolation_level=None)
db.execute("PRAGMA page_size=512")
db.execute("PRAGMA journal_mode=DELETE")
db.execute("CREATE TABLE `note` (`id` integer PRIMARY KEY, `text` text)")
db.execute("INSERT INTO note VALUES (1, 'one'), (2, 'two'), (3, 'three')")
db.execute("PRAGMA journal_mode=WAL")
db.execute("PRAGMA wal_autocheckpoint=0")
db.execute("BEGIN")
for i in range(4, 41):
    db.execute("INSERT INTO note VALUES (?, ?)", (i, "note-%d" % i))
db.execute("COMMIT")
db.execute("UPDATE note SET text = 'changed' WHERE id = 2")
tmp = os.path.join(out, "copy")
os.makedirs(tmp, exist_ok=True)
shutil.copyfile(path, os.path.join(tmp, "wal.db"))
shutil.copyfile(path + "-wal", os.path.join(tmp, "wal.db-wal"))
db.close()
os.remove(path)
for f in os.listdir(out):
    if f.startswith("wal.db-"):
        os.remove(os.path.join(out, f))
shutil.move(os.path.join(tmp, "wal.db"), path)
shutil.move(os.path.join(tmp, "wal.db-wal"), path + "-wal")
os.rmdir(tmp)

db = sqlite3.connect(os.path.join(out, "reset.db"))
db.execute("PRAGMA page_size=512")
db.execute("CREATE TABLE `note` (`id` integer PRIMARY KEY, `text` text)")
db.execute("INSERT INTO note VALUES (1, 'one'), (2, 'changed'), (3, 'three')")
for i in range(4, 41):
    db.execute("INSERT INTO note VALUES (?, ?)", (i, "note-%d" % i))
db.execute("INSERT INTO note VALUES (41, 'after-reset')")
db.commit()
db.close()
