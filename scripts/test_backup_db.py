"""Tests for backup-db.py and for the order of deploy_cmd. Run: python3 scripts/test_backup_db.py"""
import os
import pathlib
import runpy
import sqlite3
import subprocess
import sys
import tempfile
import tomllib
import unittest

ROOT = pathlib.Path(__file__).resolve().parent.parent
SCRIPT = ROOT / "scripts" / "backup-db.py"
BACKUP = runpy.run_path(str(SCRIPT))


class Case(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.temp = pathlib.Path(temp.name)
        self.folder = self.temp / "backups"
        self.folder.mkdir()

    def add(self, *names):
        for name in names:
            (self.folder / name).touch()

    def names(self):
        return sorted(path.name for path in self.folder.iterdir())


class Retention(Case):
    def test_keeps_the_newest_copies_and_every_other_file(self):
        own = [f"edition-202601{day:02}T000000Z.db" for day in range(1, 10)]
        other = ["edition-20251222-pre-910.db", "edition-20250101T000000Z.db.partial", "notes.txt"]
        self.add(*own, *other)
        BACKUP["prune"](str(self.folder), str(self.folder / own[-1]))
        self.assertEqual(self.names(), sorted(own[2:] + other))

    def test_never_deletes_the_new_copy(self):
        # The host clock went back, so the new copy has the oldest name.
        new, later = "edition-20260101T000000Z.db", "edition-20270101T000000Z.db"
        self.add(new, later)
        BACKUP["prune"](str(self.folder), str(self.folder / new), keep=1)
        self.assertEqual(self.names(), [new])


class Backup(Case):
    old = [f"edition-202001{day:02}T000000Z.db" for day in range(1, 9)]

    def run_script(self, feeds):
        source = self.temp / "live.db"
        db = sqlite3.connect(source)
        for table in BACKUP["TABLES"]:
            db.execute(f"CREATE TABLE {table} (id INTEGER)")
        db.execute("CREATE TABLE schema_migrations (version TEXT)")
        db.execute("INSERT INTO schema_migrations VALUES ('001')")
        db.executemany("INSERT INTO feeds VALUES (?)", [(n,) for n in range(feeds)])
        db.commit()
        db.close()
        self.add(*self.old)
        return subprocess.run([sys.executable, "-", source, self.folder], input=SCRIPT.read_text(),
                              capture_output=True, text=True)

    def test_a_good_copy_replaces_the_oldest(self):
        result = self.run_script(feeds=1)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("backup ok:", result.stdout)
        names = self.names()
        self.assertEqual(len(names), 7)
        self.assertEqual(names[:6], self.old[2:])

    def test_a_bad_copy_deletes_nothing(self):
        result = self.run_script(feeds=0)
        self.assertEqual(result.returncode, 1)
        self.assertLessEqual(set(self.old), set(self.names()))


class DeployOrder(Case):
    def deploy(self, backup_exit):
        """Run the real deploy_cmd with a stand-in for ssh that records each call."""
        log = self.temp / "calls"
        ssh = self.temp / "ssh"
        ssh.write_text(f'#!/bin/sh\nprintf "%s\\n" "$*" >> "{log}"\n'
                       f'case "$*" in *"python3 -"*) cat > "{self.temp}/sent"; exit {backup_exit};; esac\n')
        ssh.chmod(0o755)
        command = tomllib.loads((ROOT / ".repo-ready.toml").read_text())["production"]["deploy_cmd"]
        result = subprocess.run(command, shell=True, cwd=ROOT, stdin=subprocess.DEVNULL, capture_output=True,
                                env={**os.environ, "PATH": f"{self.temp}:{os.environ['PATH']}"})
        self.assertEqual((self.temp / "sent").read_text(), SCRIPT.read_text())
        return result.returncode, log.read_text().splitlines()

    def test_backup_runs_before_the_deploy(self):
        code, calls = self.deploy(backup_exit=0)
        self.assertEqual(code, 0)
        self.assertEqual(len(calls), 2)
        self.assertIn("python3 -", calls[0])
        self.assertIn("up -d --build", calls[1])

    def test_a_failed_backup_deploys_nothing(self):
        code, calls = self.deploy(backup_exit=1)
        self.assertEqual(code, 126)  # the lander holds on 126; other codes start a rollback
        self.assertEqual(len(calls), 1)


if __name__ == "__main__":
    unittest.main()
