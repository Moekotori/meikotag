"""Exercise the desktop ECHO pipe with an isolated catalog and synthetic audio."""

import json
import os
from pathlib import Path
import queue
import sqlite3
import subprocess
import sys
import tempfile
import threading
import wave


def read_reply(pipe, replies):
    for line in pipe:
        if line.startswith(b"ECHO-"):
            replies.put(line.strip())
            return
    replies.put(b"EOF")


def check(binary, root):
    data = root / "data & 100%"
    if sys.platform == "darwin":
        data = root / "Library" / "Application Support"
    source = data / "ECHO GPUI" / "library.sqlite"
    source.parent.mkdir(parents=True)
    db = sqlite3.connect(source)
    songs = [root / "夏 & #1.wav", root / "秋 100% #2.wav"]
    try:
        db.executescript("""
            PRAGMA application_id=0x4543484f;
            CREATE TABLE tracks(id INTEGER PRIMARY KEY, path TEXT UNIQUE,
                title TEXT, artist TEXT, album TEXT, duration REAL,
                file_size INTEGER, modified_ms INTEGER);
            CREATE TABLE track_tag_writes(path BLOB);
        """)
        for song in songs:
            with wave.open(str(song), "wb") as audio:
                audio.setparams((1, 2, 8000, 0, "NONE", "NONE"))
                audio.writeframes(bytes(16000))
            st = song.stat()
            db.execute("INSERT INTO tracks(path, file_size, modified_ms) VALUES(?,?,?)",
                       (str(song), st.st_size, (st.st_mtime_ns + 500000) // 1000000))
        db.commit()
    finally:
        db.close()
    env = os.environ.copy()
    env.update(HOME=str(root), APPDATA=str(root), LOCALAPPDATA=str(data),
               XDG_DATA_HOME=str(data), XDG_CONFIG_HOME=str(root),
               MEIKOTAG_ECHO_DATABASE=str(source), MEIKOTAG_ECHO_RECEIPTS="1")
    index = root / "editor.sqlite"
    proc = subprocess.Popen([str(binary), "-library", str(index), "-echo-stdin"],
                            stdin=subprocess.PIPE, stdout=subprocess.PIPE, env=env)
    try:
        replies = queue.Queue()
        threading.Thread(target=read_reply, args=(proc.stdout, replies), daemon=True).start()
        proc.stdin.write(json.dumps(list(map(str, songs)), ensure_ascii=False).encode())
        proc.stdin.close()
        reply = replies.get(timeout=12)
        if reply != b"ECHO-READY 2":
            raise RuntimeError(f"Unexpected reply {reply!r}")
        registration = (data / "MeikoTag" / "echo.path").read_text(encoding="utf-8")
        if not registration.startswith("v1\n") or not Path(registration[3:]).samefile(binary):
            raise RuntimeError("Missing or stale ECHO editor registration")
        db = sqlite3.connect(index.as_uri() + "?mode=ro", uri=True)
        try:
            if {row[0] for row in db.execute("SELECT path FROM tracks")} != set(map(str, songs)):
                raise RuntimeError("Wrong ECHO selection")
        finally:
            db.close()
        if (data / "MeikoTag" / "echo-saves-v1.sqlite").exists():
            raise RuntimeError("Opening a selection must not report a save")
        print("ECHO registered the editor and acknowledged two songs without any save")
    finally:
        if proc.poll() is None:
            proc.terminate()
            try:
                proc.wait(timeout=3)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
        proc.stdout.close()


if __name__ == "__main__":
    # Shared temp roots can contain rhythm-game markers from other apps.
    # Keep fixtures under this build, with the full game-directory guard on.
    with tempfile.TemporaryDirectory(dir=Path(__file__).resolve().parents[1] / "build") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp).resolve())
