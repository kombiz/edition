"""Copy Edition's live SQLite database and prove the copy. Standard library only.

Runs as root on the host that runs Edition; `backup_cmd` in .repo-ready.toml
sends it over SSH. Edition keeps running. Prints the path, counts and the last
migration, never content. After a checked copy it keeps the newest KEEP copies and
deletes older ones. It only deletes files with the exact names it writes itself.

    backup-db.py [SOURCE_DB [BACKUP_DIR]]
"""
import json
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import time

CONTAINER = "edition-edition-1"
BACKUP_DIR = "/opt/backups/edition"
KEEP = 7
OWN_NAME = re.compile(r"edition-\d{8}T\d{6}Z\.db")
TABLES = ("articles", "feeds", "story_clusters", "tracked_stories", "social_posts")


def live_database():
    mounts = json.loads(subprocess.check_output(["docker", "inspect", CONTAINER]))[0]["Mounts"]
    return next(m["Source"] for m in mounts if m["Destination"] == "/data") + "/edition.db"


def summary(connection):
    counts = {t: connection.execute(f"SELECT count(*) FROM {t}").fetchone()[0] for t in TABLES}
    return counts, connection.execute("SELECT max(version) FROM schema_migrations").fetchone()[0]


def prune(folder, final, keep=KEEP):
    """Delete all but the newest `keep` own copies. `final` always counts as one of them."""
    others = {name for name in os.listdir(folder) if OWN_NAME.fullmatch(name)} - {os.path.basename(final)}
    old = sorted(others, reverse=True)[max(keep, 1) - 1:]
    for name in old:
        os.remove(os.path.join(folder, name))
    return old


def main():
    source = sys.argv[1] if len(sys.argv) > 1 else live_database()
    folder = sys.argv[2] if len(sys.argv) > 2 else BACKUP_DIR
    os.umask(0o077)
    os.makedirs(folder, exist_ok=True)
    size = os.path.getsize(source)
    if shutil.disk_usage(folder).free < 3 * size:
        sys.exit(f"backup failed: {folder} has less than three times the database size free")

    final = os.path.join(folder, time.strftime("edition-%Y%m%dT%H%M%SZ.db", time.gmtime()))
    partial = final + ".partial"
    try:
        live = sqlite3.connect(f"file:{source}?mode=ro", uri=True, timeout=30)
        copy = sqlite3.connect(partial)
        # One step reads one snapshot, so Edition can keep writing meanwhile.
        live.backup(copy, pages=-1)
        # A single file is easier to restore than a database with a WAL beside it.
        copy.execute("PRAGMA journal_mode=DELETE")
        check = copy.execute("PRAGMA integrity_check").fetchone()[0]
        if check != "ok":
            raise ValueError("integrity check did not pass")
        if copy.execute("PRAGMA foreign_key_check").fetchone():
            raise ValueError("foreign key check did not pass")
        counts, migration = summary(copy)
        if not counts["feeds"] or not migration:
            raise ValueError("the copy has no feeds or no migrations")
        copy.close()
        live.close()
        os.rename(partial, final)
    except (OSError, ValueError, sqlite3.Error) as error:
        sys.exit(f"backup failed: {error}. Do not deploy. Unfinished file: {partial}")

    print("backup ok:", final)
    print("size:", os.path.getsize(final) // 2**20, "MiB; last migration:", migration)
    print("rows:", ", ".join(f"{table} {count}" for table, count in counts.items()))
    try:
        old = prune(folder, final)
        print("deleted old copies:", ", ".join(old) or "none")
    except OSError as error:  # the new copy is good, so a release can go on
        print("warning: could not delete old copies:", error)


if __name__ == "__main__":
    main()
